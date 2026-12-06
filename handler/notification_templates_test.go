package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func validNotificationDraft() AINotificationDraft {
	return AINotificationDraft{
		Reply: "Created a concise approval message.", Name: "Approval notification", Description: "Professional approval request",
		Channel: "email", Kind: "approval",
		Content: AINotificationContent{
			Subject: "Action required: {{notification_title}}", BodyText: "Hello {{recipient_name}},\n\n{{notification_body}}\n\nApprove securely: {{approval_url}}",
			AccentColor: "#164E63", HeaderLabel: "SA Portal", FooterNote: "This secure link expires.", ButtonLabel: "Review approval",
		},
	}
}

func notificationChatBody(draft AINotificationDraft) string {
	return mustJSON(notificationTemplateChatRequest{Message: "Create a concise approval notification", Current: draft, History: []templateChatMessage{{Role: "user", Content: "Use a professional tone"}, {Role: "assistant", Content: "I will keep it concise."}}})
}

func TestChatNotificationTemplateSuccessAndFencedJSON(t *testing.T) {
	for _, fenced := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "fenced"}[fenced], func(t *testing.T) {
			generated := validNotificationDraft()
			generated.Content.AccentColor = "#125544"
			content := mustJSON(generated)
			if fenced {
				content = "```json\n" + content + "\n```"
			}
			var payload struct {
				Messages []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
			}
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer test-key" {
					t.Error("missing provider authorization")
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": content}}}})
			}))
			defer provider.Close()
			h := &Handler{Model: ModelConfig{BaseURL: provider.URL, APIKey: "test-key", Name: "gemini-test", Timeout: time.Second}}
			current := validNotificationDraft()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/ai/notification-templates/chat", strings.NewReader(notificationChatBody(current)))
			res := httptest.NewRecorder()
			h.ChatNotificationTemplate(res, req)
			if res.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
			}
			if len(payload.Messages) != 5 {
				t.Fatalf("expected system, context, two history and latest messages; got %d", len(payload.Messages))
			}
			var response struct {
				Data AINotificationDraft `json:"data"`
			}
			if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if response.Data.Content.AccentColor != "#125544" || response.Data.Reply == "" {
				t.Fatalf("unexpected draft: %+v", response.Data)
			}
			// Routing belongs to the request context and is intentionally absent
			// from the editable response draft.
			joined := ""
			for _, message := range payload.Messages {
				joined += message.Content
			}
			if !strings.Contains(joined, `"channel":"email"`) || !strings.Contains(joined, `"kind":"approval"`) {
				t.Fatal("current routing was not preserved in provider context")
			}
		})
	}
}

func TestChatNotificationTemplateRejectsUnsafeOrInvalidProviderOutput(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*AINotificationDraft)
	}{
		{"script", func(d *AINotificationDraft) { d.Content.BodyText = "<script>alert(1)</script>" }},
		{"unknown placeholder", func(d *AINotificationDraft) { d.Content.BodyText = "Hello {{customer_password}}" }},
		{"multiline subject", func(d *AINotificationDraft) { d.Content.Subject = "One\nTwo" }},
		{"invalid color", func(d *AINotificationDraft) { d.Content.AccentColor = "javascript:alert(1)" }},
		{"missing body", func(d *AINotificationDraft) { d.Content.BodyText = "" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			draft := validNotificationDraft()
			tt.mutate(&draft)
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": mustJSON(draft)}}}})
			}))
			defer provider.Close()
			h := &Handler{Model: ModelConfig{BaseURL: provider.URL, APIKey: "test-key", Name: "model", Timeout: time.Second}}
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(notificationChatBody(validNotificationDraft())))
			res := httptest.NewRecorder()
			h.ChatNotificationTemplate(res, req)
			if res.Code != http.StatusBadGateway {
				t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
			}
			if strings.Contains(res.Body.String(), "alert(1)") || strings.Contains(res.Body.String(), "customer_password") {
				t.Fatal("unsafe provider output leaked")
			}
		})
	}
}

func TestChatNotificationTemplateFailuresAndHistoryLimits(t *testing.T) {
	h := &Handler{}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(notificationChatBody(validNotificationDraft())))
	res := httptest.NewRecorder()
	h.ChatNotificationTemplate(res, req)
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing configuration status=%d", res.Code)
	}

	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer provider.Close()
	h.Model = ModelConfig{BaseURL: provider.URL, APIKey: "key", Name: "model", Timeout: time.Second}
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(notificationChatBody(validNotificationDraft())))
	res = httptest.NewRecorder()
	h.ChatNotificationTemplate(res, req)
	if res.Code != http.StatusBadGateway || !strings.Contains(res.Body.String(), "current template was not changed") {
		t.Fatalf("provider failure status=%d body=%s", res.Code, res.Body.String())
	}

	request := notificationTemplateChatRequest{Message: "Update", Current: validNotificationDraft(), History: make([]templateChatMessage, 13)}
	for index := range request.History {
		request.History[index] = templateChatMessage{Role: "user", Content: "message"}
	}
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(mustJSON(request)))
	res = httptest.NewRecorder()
	h.ChatNotificationTemplate(res, req)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("history limit status=%d", res.Code)
	}
}

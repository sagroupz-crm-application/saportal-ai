package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGenerateQuotationTemplateProviderResponses(t *testing.T) {
	valid := generatedTemplate{Name: "Industrial proposal", Description: "Clean customer proposal", Config: defaultAITemplateConfig()}
	valid.Config.CompanyName = "Example Engineering"
	valid.Config.AccentColor = "#164E63"
	tests := []struct {
		name           string
		content        string
		providerStatus int
		wantStatus     int
	}{
		{"success", mustJSON(valid), 200, 200},
		{"fenced JSON", "```json\n" + mustJSON(valid) + "\n```", 200, 200},
		{"provider failure", "upstream unavailable", 500, 502},
		{"malformed output", "not-json", 200, 502},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var received map[string]any
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/chat/completions" {
					t.Errorf("unexpected path %s", r.URL.Path)
				}
				if r.Header.Get("Authorization") != "Bearer test-key" {
					t.Error("missing provider authorization")
				}
				if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
					t.Error(err)
				}
				w.WriteHeader(tt.providerStatus)
				if tt.providerStatus == 200 {
					_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": tt.content}}}})
				}
			}))
			defer provider.Close()
			h := &Handler{Model: ModelConfig{BaseURL: provider.URL, APIKey: "test-key", Name: "test-model", Timeout: 2 * time.Second}}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/ai/quotation-templates/generate", strings.NewReader(`{"prompt":"Create a restrained industrial quotation"}`))
			res := httptest.NewRecorder()
			h.GenerateQuotationTemplate(res, req)
			if res.Code != tt.wantStatus {
				t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
			}
			if received["model"] != "test-model" {
				t.Fatalf("model not forwarded")
			}
			messages, ok := received["messages"].([]any)
			if !ok || len(messages) != 2 || !strings.Contains(fmt.Sprint(messages[1]), "Current configuration") {
				t.Fatal("current config not supplied")
			}
			if tt.wantStatus == 200 {
				var body struct {
					Data generatedTemplate `json:"data"`
				}
				if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if body.Data.Config.AccentColor != "#164E63" || body.Data.Name != valid.Name {
					t.Fatalf("unexpected draft %+v", body.Data)
				}
			}
		})
	}
}

func TestGenerateQuotationTemplateMissingConfiguration(t *testing.T) {
	h := &Handler{}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"prompt":"test"}`))
	res := httptest.NewRecorder()
	h.GenerateQuotationTemplate(res, req)
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
}

func TestGenerateQuotationTemplateRejectsInvalidGeneratedConfig(t *testing.T) {
	draft := generatedTemplate{Name: "Invalid color", Config: defaultAITemplateConfig()}
	draft.Config.AccentColor = "javascript:alert(1)"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": mustJSON(draft)}}}})
	}))
	defer provider.Close()
	h := &Handler{Model: ModelConfig{BaseURL: provider.URL, APIKey: "key", Name: "model", Timeout: time.Second}}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"prompt":"test"}`))
	res := httptest.NewRecorder()
	h.GenerateQuotationTemplate(res, req)
	if res.Code != 502 {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if strings.Contains(res.Body.String(), "javascript") {
		t.Fatal("unsafe provider output leaked")
	}
}

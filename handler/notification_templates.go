package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"ai/services"
)

type AINotificationContent struct {
	Subject     string `json:"subject"`
	BodyText    string `json:"body_text"`
	AccentColor string `json:"accent_color"`
	HeaderLabel string `json:"header_label"`
	FooterNote  string `json:"footer_note"`
	ButtonLabel string `json:"button_label"`
}

type AINotificationDraft struct {
	Reply       string                `json:"reply,omitempty"`
	Name        string                `json:"name"`
	Description string                `json:"description"`
	Channel     string                `json:"channel,omitempty"`
	Kind        string                `json:"kind,omitempty"`
	Content     AINotificationContent `json:"content"`
}

type notificationTemplateChatRequest struct {
	Message string                `json:"message"`
	Current AINotificationDraft   `json:"current"`
	History []templateChatMessage `json:"history"`
}

var aiNotificationKinds = map[string]bool{
	"all": true, "visit_decision": true, "claim_status": true, "follow_up": true,
	"mention": true, "reminder": true, "approval": true, "attendance_approval": true,
	"leave_status": true, "automation": true, "task": true,
}
var aiNotificationPlaceholders = map[string]bool{
	"recipient_name": true, "recipient_email": true, "notification_title": true,
	"notification_body": true, "notification_kind": true, "portal_url": true,
	"approval_url": true, "channel": true,
}
var aiNotificationPlaceholder = regexp.MustCompile(`\{\{([^{}]{0,80})\}\}`)
var aiNotificationColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
var aiNotificationMarkup = regexp.MustCompile(`(?i)<\/?[a-z][^>]*>|javascript:|on[a-z]+\s*=`)

func normalizeAINotificationDraft(draft *AINotificationDraft, generated bool) error {
	draft.Reply = strings.TrimSpace(draft.Reply)
	draft.Name = strings.TrimSpace(draft.Name)
	draft.Description = strings.TrimSpace(draft.Description)
	draft.Channel = strings.ToLower(strings.TrimSpace(draft.Channel))
	draft.Kind = strings.TrimSpace(draft.Kind)
	content := &draft.Content
	content.Subject = strings.TrimSpace(content.Subject)
	content.BodyText = strings.TrimSpace(content.BodyText)
	content.AccentColor = strings.ToUpper(strings.TrimSpace(content.AccentColor))
	content.HeaderLabel = strings.TrimSpace(content.HeaderLabel)
	content.FooterNote = strings.TrimSpace(content.FooterNote)
	content.ButtonLabel = strings.TrimSpace(content.ButtonLabel)
	if content.AccentColor == "" {
		content.AccentColor = "#17212B"
	}
	if content.HeaderLabel == "" {
		content.HeaderLabel = "SA Portal"
	}
	if content.ButtonLabel == "" {
		content.ButtonLabel = "Review notification"
	}
	nameLength := utf8.RuneCountInString(draft.Name)
	if (generated || draft.Name != "") && (nameLength < 2 || nameLength > 120) {
		return fmt.Errorf("name must contain 2–120 characters")
	}
	if utf8.RuneCountInString(draft.Description) > 500 || utf8.RuneCountInString(draft.Reply) > 1200 {
		return fmt.Errorf("description or reply exceeds its allowed length")
	}
	if draft.Channel != "email" && draft.Channel != "whatsapp" {
		return fmt.Errorf("channel must be email or whatsapp")
	}
	if !aiNotificationKinds[draft.Kind] {
		return fmt.Errorf("select a supported notification kind")
	}
	if generated && content.BodyText == "" {
		return fmt.Errorf("message body is required")
	}
	if utf8.RuneCountInString(content.Subject) > 200 || utf8.RuneCountInString(content.BodyText) > 10000 ||
		utf8.RuneCountInString(content.HeaderLabel) > 120 || utf8.RuneCountInString(content.FooterNote) > 500 ||
		utf8.RuneCountInString(content.ButtonLabel) > 80 {
		return fmt.Errorf("one or more template fields exceed their allowed length")
	}
	if strings.ContainsAny(content.Subject, "\r\n") {
		return fmt.Errorf("subject must be a single line")
	}
	if !aiNotificationColor.MatchString(content.AccentColor) {
		return fmt.Errorf("accent_color must be a six-digit hex color")
	}
	for _, value := range []string{content.Subject, content.BodyText, content.FooterNote} {
		for _, match := range aiNotificationPlaceholder.FindAllStringSubmatch(value, -1) {
			key := strings.TrimSpace(match[1])
			if len(match) == 2 && !aiNotificationPlaceholders[key] {
				return fmt.Errorf("unsupported placeholder: {{%s}}", key)
			}
		}
	}
	for _, value := range []string{draft.Reply, draft.Name, draft.Description, content.Subject, content.BodyText, content.HeaderLabel, content.FooterNote, content.ButtonLabel} {
		if aiNotificationMarkup.MatchString(value) {
			return fmt.Errorf("HTML, scripts and event handlers are not allowed")
		}
	}
	return nil
}

// ChatNotificationTemplate updates only an unsaved presentation draft. Routing,
// activation and persistence remain explicit actions in the notification service.
func (h *Handler) ChatNotificationTemplate(w http.ResponseWriter, r *http.Request) {
	model, err := h.modelForRequest(r)
	if err != nil {
		services.Error(w, r, err)
		return
	}
	if strings.TrimSpace(model.APIKey) == "" {
		services.Error(w, r, providerError(http.StatusServiceUnavailable, "ai_not_configured", "AI drafting is not configured for this workspace. Add a Gemini key in Settings, or edit the template manually."))
		return
	}
	var req notificationTemplateChatRequest
	if err := services.Decode(r, &req); err != nil {
		services.Error(w, r, err)
		return
	}
	req.Message = strings.TrimSpace(req.Message)
	if req.Message == "" || utf8.RuneCountInString(req.Message) > 2000 {
		services.Error(w, r, services.BadRequest("message is required and must contain at most 2000 characters"))
		return
	}
	if len(req.History) > 12 {
		services.Error(w, r, services.BadRequest("conversation history is limited to 12 messages per request"))
		return
	}
	for index := range req.History {
		message := &req.History[index]
		message.Role = strings.TrimSpace(message.Role)
		message.Content = strings.TrimSpace(message.Content)
		if (message.Role != "user" && message.Role != "assistant") || message.Content == "" || utf8.RuneCountInString(message.Content) > 2000 {
			services.Error(w, r, services.BadRequest("conversation history contains an invalid message"))
			return
		}
	}
	if err := normalizeAINotificationDraft(&req.Current, false); err != nil {
		services.Error(w, r, services.BadRequest("current template: "+err.Error()))
		return
	}

	system := `You are an AI copilot for reusable SA Portal notification templates. Return JSON only in exactly this shape: {"reply":string,"name":string,"description":string,"content":{"subject":string,"body_text":string,"accent_color":string,"header_label":string,"footer_note":string,"button_label":string}}. Reply in one or two concise plain-text sentences describing the changes. Keep the supplied channel and kind unchanged; they are routing controls, not AI output. Preserve the current name, description and every content setting unless the user requests a change. Use only these placeholders when useful: {{recipient_name}}, {{recipient_email}}, {{notification_title}}, {{notification_body}}, {{notification_kind}}, {{portal_url}}, {{approval_url}}, {{channel}}. Never invent other merge fields. For approval messages, include {{approval_url}} or explain that the secure action button is added at delivery. Plain text only: no HTML, Markdown, scripts or executable template expressions. Subject is optional for email, single-line and at most 200 characters; WhatsApp subject must remain empty. Body is required, concise and at most 10000 characters. Accent color is #RRGGBB. Header label is at most 120 characters, footer at most 500, button label at most 80. Never include real customer data, secrets or fabricated policy commitments. Apply only the latest requested correction using the conversation context.`
	context := "Current notification template and routing:\n" + mustJSON(req.Current)
	messages := []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": context}}
	for _, message := range req.History {
		messages = append(messages, map[string]string{"role": message.Role, "content": message.Content})
	}
	messages = append(messages, map[string]string{"role": "user", "content": "Latest requested change:\n" + req.Message})
	content, err := requestModelJSON(r.Context(), model, messages, 2600)
	if err != nil {
		services.Error(w, r, err)
		return
	}
	decoder := json.NewDecoder(strings.NewReader(stripJSONFence(content)))
	decoder.DisallowUnknownFields()
	var draft AINotificationDraft
	if err := decoder.Decode(&draft); err != nil {
		services.Error(w, r, providerError(http.StatusBadGateway, "ai_invalid_response", "The AI draft did not match the notification template format. Your current draft was not changed."))
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		services.Error(w, r, providerError(http.StatusBadGateway, "ai_invalid_response", "The AI draft contained extra content. Your current draft was not changed."))
		return
	}
	// AI cannot change routing, even if a provider adds unexpected fields.
	draft.Channel, draft.Kind = req.Current.Channel, req.Current.Kind
	if err := normalizeAINotificationDraft(&draft, true); err != nil {
		services.Error(w, r, providerError(http.StatusBadGateway, "ai_invalid_response", "The AI returned unsafe or invalid notification content. Your current draft was not changed."))
		return
	}
	if draft.Reply == "" {
		draft.Reply = "Draft updated. Review the fields and sample preview, then save when you are satisfied."
	}
	services.JSON(w, http.StatusOK, map[string]any{"data": map[string]any{
		"reply": draft.Reply, "name": draft.Name, "description": draft.Description, "content": draft.Content,
		"provider": "openai-compatible", "model": model.Name,
	}})
}

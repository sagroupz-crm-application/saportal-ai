package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"ai/services"
	"github.com/jackc/pgx/v5"
)

const GeminiModelBaseURL = "https://generativelanguage.googleapis.com/v1beta/openai"

// modelForRequest resolves a workspace snapshot without mutating shared handler
// state. Concurrent workspaces therefore cannot overwrite each other's key/model.
func (h *Handler) modelForRequest(r *http.Request) (ModelConfig, error) {
	if h.Models == nil {
		return h.Model, nil
	}
	p, ok := services.FromContext(r.Context())
	if !ok {
		return ModelConfig{}, services.Unauthorized("unauthenticated")
	}
	config, err := h.Models.Get(r.Context(), p.OrgID, p.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return h.Model, nil
	}
	if err != nil {
		return ModelConfig{}, err
	}
	if !config.Enabled {
		return ModelConfig{Name: config.Model}, nil
	}
	return ModelConfig{BaseURL: GeminiModelBaseURL, APIKey: config.APIKey, Name: config.Model, Timeout: h.Model.Timeout}, nil
}

// requestModelJSON performs one bounded OpenAI-compatible chat completion. The
// provider response is treated as untrusted input; callers validate its schema.
func requestModelJSON(ctx context.Context, model ModelConfig, messages []map[string]string, maxTokens int) (string, error) {
	contentMessages := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		contentMessages = append(contentMessages, map[string]any{"role": message["role"], "content": message["content"]})
	}
	return requestModelContentJSON(ctx, model, contentMessages, maxTokens)
}

// requestModelContentJSON also supports multimodal content parts for receipts.
func requestModelContentJSON(ctx context.Context, model ModelConfig, messages []map[string]any, maxTokens int) (string, error) {
	modelName := strings.TrimSpace(model.Name)
	if modelName == "" {
		modelName = "gpt-4o-mini"
	}
	payload := map[string]any{
		"model": modelName, "messages": messages,
		"response_format": map[string]string{"type": "json_object"},
		"temperature":     0.1, "max_tokens": maxTokens,
	}
	body, _ := json.Marshal(payload)
	base := strings.TrimRight(model.BaseURL, "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", providerError(http.StatusBadGateway, "ai_provider_error", "The AI provider could not be reached. Review the expense manually or try again.")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+model.APIKey)
	timeout := model.Timeout
	if timeout <= 0 {
		timeout = 18 * time.Second
	}
	res, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return "", providerError(http.StatusBadGateway, "ai_provider_unavailable", "The AI provider did not respond. Your current draft was not changed.")
	}
	defer res.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil || res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", providerError(http.StatusBadGateway, "ai_provider_error", "The AI provider returned an error. Your current template was not changed.")
	}
	var envelope struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(responseBody, &envelope); err != nil || len(envelope.Choices) == 0 {
		return "", providerError(http.StatusBadGateway, "ai_invalid_response", "The AI provider returned an unreadable draft. Your current template was not changed.")
	}
	content := strings.TrimSpace(envelope.Choices[0].Message.Content)
	if content == "" {
		return "", providerError(http.StatusBadGateway, "ai_invalid_response", "The AI provider returned an empty draft. Your current template was not changed.")
	}
	return content, nil
}

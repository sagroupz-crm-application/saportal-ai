package handler

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"ai/services"
	"github.com/jackc/pgx/v5"
)

var geminiModelName = regexp.MustCompile(`^gemini-[a-z0-9.-]+$`)

type aiProviderView struct {
	Provider   string     `json:"provider"`
	Model      string     `json:"model"`
	Enabled    bool       `json:"enabled"`
	Configured bool       `json:"configured"`
	Source     string     `json:"source"`
	UpdatedAt  *time.Time `json:"updated_at,omitempty"`
}

// GetAIProvider returns display-safe configuration only. API keys and encrypted
// database values are deliberately excluded from every response.
func (h *Handler) GetAIProvider(w http.ResponseWriter, r *http.Request) {
	view := aiProviderView{Provider: "google_gemini", Model: "gemini-2.5-flash", Source: "none"}
	staticConfigured := strings.TrimSpace(h.Model.APIKey) != ""
	if h.Models == nil {
		view.Enabled = staticConfigured
		view.Configured = staticConfigured
		if staticConfigured {
			view.Model = h.Model.Name
			view.Source = "environment"
		}
		services.JSON(w, http.StatusOK, map[string]any{"data": view})
		return
	}
	p, _ := services.FromContext(r.Context())
	config, err := h.Models.Get(r.Context(), p.OrgID, p.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		view.Configured = staticConfigured
		view.Enabled = staticConfigured
		if staticConfigured {
			view.Model = h.Model.Name
			view.Source = "environment"
		}
		services.JSON(w, http.StatusOK, map[string]any{"data": view})
		return
	}
	if err != nil {
		services.Error(w, r, err)
		return
	}
	view.Model = config.Model
	view.Enabled = config.Enabled
	view.Configured = config.Configured
	view.Source = "workspace"
	view.UpdatedAt = &config.UpdatedAt
	services.JSON(w, http.StatusOK, map[string]any{"data": view})
}

// SaveAIProvider fixes the provider URL server-side to Google's documented
// OpenAI-compatible Gemini endpoint; user-controlled URLs are never accepted.
func (h *Handler) SaveAIProvider(w http.ResponseWriter, r *http.Request) {
	if h.Models == nil {
		services.Error(w, r, providerError(http.StatusServiceUnavailable, "ai_store_unavailable", "Workspace AI configuration is unavailable."))
		return
	}
	var req struct {
		Model   string `json:"model"`
		Enabled bool   `json:"enabled"`
		APIKey  string `json:"api_key"`
	}
	if err := services.Decode(r, &req); err != nil {
		services.Error(w, r, err)
		return
	}
	req.Model = strings.ToLower(strings.TrimSpace(req.Model))
	req.APIKey = strings.TrimSpace(req.APIKey)
	if req.Model == "" {
		req.Model = "gemini-2.5-flash"
	}
	if utf8.RuneCountInString(req.Model) > 100 || !geminiModelName.MatchString(req.Model) {
		services.Error(w, r, services.BadRequest("Enter a valid Gemini model name, such as gemini-2.5-flash"))
		return
	}
	if length := utf8.RuneCountInString(req.APIKey); req.APIKey != "" && (length < 8 || length > 512 || strings.ContainsAny(req.APIKey, " \t\r\n")) {
		services.Error(w, r, services.BadRequest("Enter a valid Gemini API key without spaces"))
		return
	}
	p, _ := services.FromContext(r.Context())
	existing, err := h.Models.Get(r.Context(), p.OrgID, p.UserID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		services.Error(w, r, err)
		return
	}
	if req.Enabled && req.APIKey == "" && !existing.Configured {
		services.Error(w, r, services.BadRequest("Add a Gemini API key before enabling AI drafting"))
		return
	}
	if err := h.Models.Save(r.Context(), p.OrgID, p.UserID, req.Model, req.Enabled, req.APIKey); err != nil {
		services.Error(w, r, err)
		return
	}
	h.GetAIProvider(w, r)
}

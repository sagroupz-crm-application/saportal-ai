package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"ai/services"
)

type announcementDraft struct {
	Type    string `json:"type"`
	Title   string `json:"title"`
	Message string `json:"message"`
	Reply   string `json:"reply"`
}

var (
	greetingRe         = regexp.MustCompile(`^(?i)(hi|hello|hey|good morning|good afternoon|good evening|hii+|yo)[!.,\s]*$`)
	thanksRe           = regexp.MustCompile(`^(?i)(thanks|thank you|thx|ok great|awesome|cool|nice)[!.,\s]*$`)
	announcePrefixRe   = regexp.MustCompile(`(?i)^\s*(?:please\s+)?(?:add|create|post|publish|share|send|make|write|draft)?\s*(?:an?\s+)?(?:announcement|announce|broadcast|circular|post|company\s+post|welcome\s+post|notice)\s*[:\-–—]?\s*`)
	trailingEditHintRe = regexp.MustCompile(`(?i)\b(?:correct(?:\s+the)?\s+spellings?|fix\s+(?:the\s+)?spellings?|add\s+(?:some\s+)?desis?gns?|make\s+it\s+(?:as\s+|even\s+)?(?:more\s+)?(?:greetabl+e|welcoming|friendly|warm|formal|shorter|better)|with\s+good\s+design|please\s+polish).*$`)
)

func isGreetingMessage(q string) bool {
	return greetingRe.MatchString(strings.TrimSpace(q))
}

func isThanksMessage(q string) bool {
	return thanksRe.MatchString(strings.TrimSpace(q))
}

func isAnnouncementDraftIntent(q string, actx actionContext) bool {
	s := strings.ToLower(strings.TrimSpace(q))
	if containsAny(s, "announcement", "announce", "broadcast", "circular") &&
		(containsAny(s, "add", "create", "post", "publish", "share", "send", "put up", "make", "draft", "write") || strings.Contains(s, ":")) {
		return true
	}
	if containsAny(s, "create post", "create a post", "add post", "add a post", "new post", "publish post", "share post", "post:") {
		return true
	}
	// Conversational refinement of an active announcement draft from chat session history.
	if actx.lastIntent == "create_announcement" || actx.lastDraftEndpoint == "/api/v1/announcements" {
		if containsAny(s, "greetab", "greeting", "spelling", "grammar", "design", "format", "polish", "rewrite", "shorter", "longer", "formal", "warm", "friendly", "make it", "edit it", "improve", "emoji", "as it is") {
			return true
		}
	}
	return false
}

func cleanAnnouncementBodyFallback(raw string) (title, body string, kind string) {
	text := strings.TrimSpace(raw)
	text = announcePrefixRe.ReplaceAllString(text, "")
	text = strings.TrimSpace(strings.Trim(text, `"'`))
	text = trailingEditHintRe.ReplaceAllString(text, "")
	text = strings.TrimSpace(text)

	replacements := strings.NewReplacer(
		"welocome", "welcome",
		"wlecome", "welcome",
		"Welocome", "Welcome",
		"Wlecome", "Welcome",
		"saportal", "SA Portal",
		"Saportal", "SA Portal",
		"greetablle", "welcoming",
		"desisign", "formatting",
	)
	text = replacements.Replace(text)
	text = strings.TrimSpace(text)
	if text == "" {
		return "", "", "general"
	}

	kind = "general"
	low := strings.ToLower(text)
	switch {
	case containsAny(low, "kudos", "appreciate", "thank you", "great job"):
		kind = "appreciation"
	case containsAny(low, "congrat", "milestone", "won ", "achieved", "award"):
		kind = "achievement"
	}

	wantsWarmDesign := containsAny(strings.ToLower(raw), "greetab", "welcome", "design", "hi all", "welcome all")
	if wantsWarmDesign {
		if strings.HasPrefix(low, "hi all") || strings.HasPrefix(low, "welcome") {
			title = "✨ Welcome to SA Portal!"
			body = fmt.Sprintf("🎉 **Warm Welcome to Everyone!**\n\n%s — we’re thrilled to have you here on **SA Portal**. Wishing everyone a productive, collaborative, and successful journey ahead! 🚀", upperFirst(text))
			return title, body, kind
		}
		title = announcementTitle(upperFirst(text))
		body = fmt.Sprintf("✨ Team Update\n\n%s", upperFirst(text))
		return title, body, kind
	}

	title = announcementTitle(upperFirst(text))
	return title, upperFirst(text), kind
}

func upperFirst(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	r := []rune(s)
	if r[0] >= 'a' && r[0] <= 'z' {
		r[0] = r[0] - ('a' - 'A')
	}
	return string(r)
}

// buildAnnouncementDraft uses the workspace's configured LLM when available to
// fix typos, design greeting/notice copy, and honor follow-up refinements across
// the session; falls back cleanly to deterministic formatting if unconfigured.
func (h *Handler) buildAnnouncementDraft(r *http.Request, actx actionContext) announcementDraft {
	q := strings.TrimSpace(actx.question)
	keepAsIs := containsAny(strings.ToLower(q), "as it is", "verbatim", "exact text", "do not change")

	// Start from previous draft if the user is giving a refinement instruction.
	sourceText := q
	if (actx.lastDraftTitle != "" || actx.lastDraftMessage != "") &&
		(actx.lastIntent == "create_announcement" || actx.lastDraftEndpoint == "/api/v1/announcements") &&
		!strings.Contains(strings.ToLower(q), "announcement") && !strings.Contains(strings.ToLower(q), "create post") {
		sourceText = fmt.Sprintf("Previous Title: %s\nPrevious Message: %s\nUser refinement instruction: %s",
			actx.lastDraftTitle, actx.lastDraftMessage, q)
	}

	if !keepAsIs {
		model, err := h.modelForRequest(r)
		if err == nil && strings.TrimSpace(model.APIKey) != "" {
			system := `You are SA Portal's AI writing & design assistant preparing a company feed announcement.
Return ONLY valid JSON: {"type":"general|appreciation|achievement","title":"short catchy headline (<=65 chars)","message":"cleanly formatted post body","reply":"1 short conversational sentence confirming what you prepared"}.
Rules:
- Fix all spelling & grammar mistakes cleanly.
- Do NOT include instruction phrases like "add announcement", "create post", "correct spelling", "add design", or "make it more greetable" inside title or message.
- Format greetings/announcements with tasteful warm wording, clean spacing, and 1-3 fitting emojis when the user asks to make it greetable, welcoming, or designed.
- Keep it concise, professional, and ready to publish on the company feed.`
			raw, llmErr := requestModelJSON(r.Context(), model, []map[string]string{
				{"role": "system", "content": system},
				{"role": "user", "content": sourceText},
			}, 500)
			if llmErr == nil {
				var parsed announcementDraft
				if uErr := json.Unmarshal([]byte(extractJSON(raw)), &parsed); uErr == nil && strings.TrimSpace(parsed.Message) != "" {
					if parsed.Type != "appreciation" && parsed.Type != "achievement" {
						parsed.Type = "general"
					}
					if strings.TrimSpace(parsed.Title) == "" {
						parsed.Title = announcementTitle(parsed.Message)
					}
					if strings.TrimSpace(parsed.Reply) == "" {
						parsed.Reply = "I polished the spelling and designed your announcement preview below — review or click Post announcement."
					}
					return parsed
				}
			}
		}
	}

	baseInput := q
	isFollowUpRefinement := actx.lastDraftMessage != "" && !strings.Contains(strings.ToLower(q), "announcement") && !strings.Contains(strings.ToLower(q), "create post")
	if isFollowUpRefinement {
		cleanedPrev := trailingEditHintRe.ReplaceAllString(actx.lastDraftMessage, "")
		cleanedPrev = strings.ReplaceAll(strings.TrimSpace(cleanedPrev), "**", "")
		baseInput = strings.TrimSpace(cleanedPrev)
	}
	title, body, kind := cleanAnnouncementBodyFallback(baseInput)
	if isFollowUpRefinement && containsAny(strings.ToLower(q), "greetab", "warm", "welcome", "design", "polish", "friendly") && body != "" {
		title = "✨ " + strings.TrimPrefix(strings.TrimSpace(actx.lastDraftTitle), "📢 ")
		if !strings.Contains(body, "🎉") {
			body = fmt.Sprintf("🎉 Warm Greetings to Everyone!\n\n%s\n\nWishing everyone a wonderful time ahead on SA Portal! ✨", body)
		}
	}
	if keepAsIs {
		rawBody := strings.TrimSpace(announcePrefixRe.ReplaceAllString(q, ""))
		rawBody = trailingEditHintRe.ReplaceAllString(rawBody, "")
		rawBody = strings.TrimSpace(rawBody)
		if rawBody != "" {
			body = rawBody
			title = announcementTitle(rawBody)
		}
	}
	if body == "" {
		return announcementDraft{}
	}
	return announcementDraft{
		Type:    kind,
		Title:   title,
		Message: body,
		Reply:   "Here is your announcement preview. Review/edit it below or click **Post announcement** to publish.",
	}
}

// answerConversational responds naturally to greetings or contextual browser session
// questions using the configured LLM (strictly bounded to authorized catalog screens)
// with deterministic screen-aware fallback.
func (h *Handler) answerConversational(r *http.Request, p services.Principal, access workspaceAccess, actx actionContext) (string, map[string]any, string) {
	q := strings.TrimSpace(actx.question)
	if isGreetingMessage(q) {
		name := strings.TrimSpace(p.Email)
		if at := strings.Index(name, "@"); at > 0 {
			name = upperFirst(strings.ReplaceAll(name[:at], ".", " "))
		}
		return fmt.Sprintf("Hi %s! 👋 How can I help you in SA Portal today? You can ask me to explain any screen, post an announcement, create a CRM/HRA record, pull a report, or validate a spreadsheet.", name), nil, ""
	}
	if isThanksMessage(q) {
		return "You're welcome! Let me know if you'd like to run another action, pull a report, or explore any module.", nil, ""
	}

	// Resolve "this page / this menu / this screen" from current browser URL path.
	if actx.currentPath != "" && containsAny(strings.ToLower(q), "this screen", "this page", "this menu", "where am i", "explain this") {
		for _, doc := range portalCatalog {
			if doc.Href == actx.currentPath && h.canSeeCatalogItem(r, p, access, doc) {
				return fmt.Sprintf("**%s** (%s — Operations Manual)\n\n%s", doc.Label, doc.Group, doc.Manual), map[string]any{"type": "open", "label": "Open " + doc.Label, "href": doc.Href}, doc.Key
			}
		}
	}

	model, err := h.modelForRequest(r)
	if err == nil && strings.TrimSpace(model.APIKey) != "" {
		allowedLabels := []string{}
		for _, doc := range portalCatalog {
			if h.canSeeCatalogItem(r, p, access, doc) {
				allowedLabels = append(allowedLabels, fmt.Sprintf("%s (%s)", doc.Label, doc.Href))
			}
		}
		msgs := []map[string]string{
			{
				"role": "system",
				"content": fmt.Sprintf(`You are the helpful, conversational AI Assistant inside SA Portal (CRM + HRA business workspace).
Signed-in user role: %s | Current screen: %s | Accessible screens: %s.
Rules:
- Reply naturally and concisely in 2-5 lines using the conversation history.
- Return ONLY JSON: {"reply":"your helpful response","topic_key":"optional matching module key or empty"}.
- Strictly enforce RBAC: never mention or reveal screens/data outside the user's accessible screens list, and never invent live KPI numbers you didn't query.`, p.Role, actx.currentPath, strings.Join(allowedLabels, ", ")),
			},
		}
		for _, turn := range actx.history {
			role := "user"
			if turn.Role == "ai" {
				role = "assistant"
			}
			if strings.TrimSpace(turn.Text) != "" {
				msgs = append(msgs, map[string]string{"role": role, "content": turn.Text})
			}
		}
		msgs = append(msgs, map[string]string{"role": "user", "content": q})

		if raw, llmErr := requestModelJSON(r.Context(), model, msgs, 450); llmErr == nil {
			var parsed struct {
				Reply    string `json:"reply"`
				TopicKey string `json:"topic_key"`
			}
			if uErr := json.Unmarshal([]byte(extractJSON(raw)), &parsed); uErr == nil && strings.TrimSpace(parsed.Reply) != "" {
				var action map[string]any
				if doc, ok := findDocByKey(strings.TrimSpace(parsed.TopicKey)); ok && h.canSeeCatalogItem(r, p, access, doc) {
					action = map[string]any{"type": "open", "label": "Open " + doc.Label, "href": doc.Href}
				}
				return strings.TrimSpace(parsed.Reply), action, strings.TrimSpace(parsed.TopicKey)
			}
		}
	}

	return h.generalCapabilitiesAnswer(r, p, access), nil, ""
}

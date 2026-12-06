package handler

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestExtractMasterImportMapsRowsWithoutPersistence(t *testing.T) {
	var prompt string
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		prompt = payload.Messages[len(payload.Messages)-1].Content
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"rows":[{"name":"Asha Rao","email":"asha@example.com"}],"warnings":["Check the role"]}`}}}})
	}))
	defer provider.Close()
	h := &Handler{Model: ModelConfig{BaseURL: provider.URL, APIKey: "configured", Name: "test-model", Timeout: time.Second}}
	body := mustJSON(masterImportAIRequest{
		Entity: "clients", SourceName: "legacy.csv",
		Fields: []masterImportField{{Key: "name", Label: "Client name", Required: true}, {Key: "email", Label: "Email"}},
		Rows:   []map[string]interface{}{{"Company": "Asha Rao", "Work email": "asha@example.com"}},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ai/master-imports/extract", strings.NewReader(body))
	res := httptest.NewRecorder()
	h.ExtractMasterImport(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if !strings.Contains(prompt, "legacy.csv") || !strings.Contains(prompt, "Work email") || !strings.Contains(prompt, "client") {
		t.Fatalf("provider prompt is missing source or field context: %s", prompt)
	}
	var response struct {
		Data masterImportAIResponse `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Data.Rows) != 1 || response.Data.Rows[0]["email"] != "asha@example.com" || len(response.Data.Warnings) != 1 {
		t.Fatalf("unexpected extraction response %+v", response.Data)
	}
}

func TestExtractMasterImportDocumentAndDisabledProvider(t *testing.T) {
	h := &Handler{}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"entity":"clients","fields":[{"key":"name","label":"Name"}],"rows":[{"Company":"Acme"}]}`))
	res := httptest.NewRecorder()
	h.ExtractMasterImport(res, req)
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("disabled provider status=%d body=%s", res.Code, res.Body.String())
	}

	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"rows":[{"name":"Acme","email":"hello@acme.example"}]}`}}}})
	}))
	defer provider.Close()
	h.Model = ModelConfig{BaseURL: provider.URL, APIKey: "configured", Name: "test", Timeout: time.Second}
	var upload bytes.Buffer
	writer := multipart.NewWriter(&upload)
	_ = writer.WriteField("entity", "clients")
	_ = writer.WriteField("fields", `[{"key":"name","label":"Client name","required":true},{"key":"email","label":"Email"}]`)
	part, err := writer.CreateFormFile("file", "clients.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("Acme can be contacted at hello@acme.example"))
	_ = writer.Close()
	req = httptest.NewRequest(http.MethodPost, "/", &upload)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	res = httptest.NewRecorder()
	h.ExtractMasterImport(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("document status=%d body=%s", res.Code, res.Body.String())
	}
}

func TestExtractMasterImportRejectsUnknownAIFields(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"rows":[{"name":"Acme","is_admin":true}]}`}}}})
	}))
	defer provider.Close()
	h := &Handler{Model: ModelConfig{BaseURL: provider.URL, APIKey: "configured", Name: "test", Timeout: time.Second}}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(mustJSON(masterImportAIRequest{
		Entity: "clients", Fields: []masterImportField{{Key: "name", Label: "Client name"}}, Rows: []map[string]interface{}{{"Company": "Acme"}},
	})))
	res := httptest.NewRecorder()
	h.ExtractMasterImport(res, req)
	if res.Code != http.StatusBadGateway {
		t.Fatalf("unknown AI field status=%d body=%s", res.Code, res.Body.String())
	}
}

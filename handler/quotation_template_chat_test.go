package handler

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestChatQuotationTemplateUsesHistoryAndDocuments(t *testing.T) {
	var payload struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	draft := generatedTemplate{Reply: "Updated the accent and retained the existing terms.", Name: "Industrial proposal", Description: "Customer-ready proposal", Config: defaultAITemplateConfig()}
	draft.Config.AccentColor = "#125544"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": mustJSON(draft)}}}})
	}))
	defer provider.Close()
	h := &Handler{Model: ModelConfig{BaseURL: provider.URL, APIKey: "key", Name: "model", Timeout: time.Second}}
	current := generatedTemplate{Name: "Industrial proposal", Description: "Customer-ready proposal", Config: defaultAITemplateConfig()}
	body := mustJSON(templateChatRequest{
		Message:   "Change only the accent to deep green",
		Current:   current,
		History:   []templateChatMessage{{Role: "user", Content: "Create an industrial template"}, {Role: "assistant", Content: "Created the initial draft."}},
		Documents: []templateDocument{{Name: "brand.pdf", Text: "SA Engineering\nDeep green brand\n45-day payment terms"}},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ai/quotation-templates/chat", strings.NewReader(body))
	res := httptest.NewRecorder()
	h.ChatQuotationTemplate(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	if len(payload.Messages) != 5 {
		t.Fatalf("expected system, context, two history messages and latest request; got %d", len(payload.Messages))
	}
	joined := ""
	for _, message := range payload.Messages {
		joined += message.Content + "\n"
	}
	for _, expected := range []string{"SA Engineering", "Create an industrial template", "Change only the accent", "Current configuration"} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("provider conversation is missing %q", expected)
		}
	}
	var response struct {
		Data generatedTemplate `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Data.Config.AccentColor != "#125544" || response.Data.Reply == "" {
		t.Fatalf("unexpected chat response %+v", response.Data)
	}
}

func TestChatQuotationTemplateValidationAndMissingConfiguration(t *testing.T) {
	h := &Handler{}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"message":"test"}`))
	res := httptest.NewRecorder()
	h.ChatQuotationTemplate(res, req)
	if res.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing configuration status=%d", res.Code)
	}

	h.Model.APIKey = "configured"
	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(mustJSON(templateChatRequest{
		Message: "Update", Current: generatedTemplate{Config: defaultAITemplateConfig()},
		Documents: []templateDocument{{Name: "large.txt", Text: strings.Repeat("x", maxTemplateTextRunes+1)}},
	})))
	res = httptest.NewRecorder()
	h.ChatQuotationTemplate(res, req)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("oversized reference status=%d body=%s", res.Code, res.Body.String())
	}
}

func TestExtractQuotationTemplateDocuments(t *testing.T) {
	var upload bytes.Buffer
	writer := multipart.NewWriter(&upload)
	plain, err := writer.CreateFormFile("documents", "terms.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = plain.Write([]byte("Payment due within 45 days."))
	word, err := writer.CreateFormFile("documents", "letterhead.docx")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = word.Write(testDOCX(t, "SA Engineering\nIndustrial quotation"))
	_ = writer.Close()

	h := &Handler{}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ai/quotation-templates/documents/extract", &upload)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	res := httptest.NewRecorder()
	h.ExtractQuotationTemplateDocuments(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	var response struct {
		Data []templateDocument `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Data) != 2 || !strings.Contains(response.Data[0].Text, "45 days") || !strings.Contains(response.Data[1].Text, "SA Engineering") {
		t.Fatalf("unexpected extraction response %+v", response.Data)
	}
}

func TestPDFExtractionAndTextLimit(t *testing.T) {
	text, truncated, err := extractTemplateDocument("reference.pdf", testPDF(t, "SA Portal quotation reference"))
	if err != nil || truncated || !strings.Contains(text, "SA Portal quotation reference") {
		t.Fatalf("PDF extraction text=%q truncated=%v err=%v", text, truncated, err)
	}
	text, truncated, err = extractTemplateDocument("long.txt", []byte(strings.Repeat("a", maxTemplateTextRunes+100)))
	if err != nil || !truncated || len([]rune(text)) != maxTemplateTextRunes {
		t.Fatalf("text limit was not applied: runes=%d truncated=%v err=%v", len([]rune(text)), truncated, err)
	}
	if _, _, err = extractTemplateDocument("macro.exe", []byte("not a document")); err == nil {
		t.Fatal("unsupported file type was accepted")
	}
}

func testDOCX(t *testing.T, text string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	file, err := archive.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(text, "\n")
	_, _ = file.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`))
	for _, part := range parts {
		_, _ = fmt.Fprintf(file, "<w:p><w:r><w:t>%s</w:t></w:r></w:p>", part)
	}
	_, _ = file.Write([]byte(`</w:body></w:document>`))
	if err = archive.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func testPDF(t *testing.T, text string) []byte {
	t.Helper()
	stream := fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET", text)
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream),
	}
	var output bytes.Buffer
	output.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects)+1)
	for index, object := range objects {
		offsets[index+1] = output.Len()
		_, _ = fmt.Fprintf(&output, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	xref := output.Len()
	_, _ = fmt.Fprintf(&output, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for index := 1; index <= len(objects); index++ {
		_, _ = fmt.Fprintf(&output, "%010d 00000 n \n", offsets[index])
	}
	_, _ = fmt.Fprintf(&output, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return output.Bytes()
}

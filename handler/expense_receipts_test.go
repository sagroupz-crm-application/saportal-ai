package handler

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func stringPointer(value string) *string { return &value }

func TestValidateReceiptSuggestionNormalizesUntrustedValues(t *testing.T) {
	amount := 125.50
	confidence := receiptSuggestion{Type: stringPointer("FOOD"), SpentOn: stringPointer("2026-12-03"), Currency: stringPointer("inr"), Amount: &amount, Merchant: stringPointer(" Cafe "), Confidence: 0.8}
	if err := validateReceiptSuggestion(&confidence); err != nil {
		t.Fatal(err)
	}
	if *confidence.Type != "food" || *confidence.Currency != "INR" || *confidence.Merchant != "Cafe" {
		t.Fatalf("unexpected normalization: %+v", confidence)
	}
}

func TestValidateReceiptSuggestionDropsUnsupportedFinancialFields(t *testing.T) {
	amount := -10.0
	result := receiptSuggestion{Type: stringPointer("gift"), SpentOn: stringPointer("tomorrow"), Merchant: stringPointer("Vendor"), Amount: &amount, Confidence: 5}
	if err := validateReceiptSuggestion(&result); err != nil {
		t.Fatal(err)
	}
	if result.Type != nil || result.SpentOn != nil || result.Amount != nil || result.Confidence != 0 {
		t.Fatalf("unsafe fields retained: %+v", result)
	}
}

func TestValidateReceiptSuggestionRequiresUsefulData(t *testing.T) {
	if err := validateReceiptSuggestion(&receiptSuggestion{}); err == nil {
		t.Fatal("empty suggestion should require manual entry")
	}
}

func TestExtractExpenseReceiptImageReturnsReviewOnlySuggestion(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		messages := payload["messages"].([]any)
		user := messages[1].(map[string]any)
		parts := user["content"].([]any)
		image := parts[1].(map[string]any)["image_url"].(map[string]any)["url"].(string)
		if !bytes.HasPrefix([]byte(image), []byte("data:image/png;base64,")) {
			t.Error("receipt image was not sent as a bounded data URL")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"type":"meal","spent_on":"2026-12-03","merchant":"Regression Cafe","amount":245.75,"currency":"INR","purpose":"Client refreshments","confidence":0.94,"warnings":[]}`}}}})
	}))
	defer provider.Close()
	h := &Handler{Model: ModelConfig{BaseURL: provider.URL, APIKey: "configured", Name: "test-model", Timeout: time.Second}}
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	var upload bytes.Buffer
	writer := multipart.NewWriter(&upload)
	part, err := writer.CreateFormFile("file", "receipt.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(png)
	_ = writer.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ai/expenses/receipt-extract", &upload)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	res := httptest.NewRecorder()
	h.ExtractExpenseReceipt(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	var response struct {
		Data  receiptSuggestion `json:"data"`
		Saved bool              `json:"saved"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Saved || response.Data.Amount == nil || *response.Data.Amount != 245.75 || *response.Data.Merchant != "Regression Cafe" {
		t.Fatalf("unexpected review-only response: %+v", response)
	}
}

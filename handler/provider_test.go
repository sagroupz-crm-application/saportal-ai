package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetAIProviderUsesGeminiDefaultWithoutStaticCredential(t *testing.T) {
	h := &Handler{Model: ModelConfig{Name: "gpt-4o-mini"}}
	res := httptest.NewRecorder()
	h.GetAIProvider(res, httptest.NewRequest(http.MethodGet, "/api/v1/ai/provider", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", res.Code, res.Body.String())
	}
	var response struct {
		Data aiProviderView `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Data.Model != "gemini-2.5-flash" || response.Data.Source != "none" || response.Data.Enabled || response.Data.Configured {
		t.Fatalf("unexpected unconfigured provider: %+v", response.Data)
	}
}

func TestGetAIProviderUsesStaticModelOnlyWithCredential(t *testing.T) {
	h := &Handler{Model: ModelConfig{Name: "gemini-test", APIKey: "test-key"}}
	res := httptest.NewRecorder()
	h.GetAIProvider(res, httptest.NewRequest(http.MethodGet, "/api/v1/ai/provider", nil))
	var response struct {
		Data aiProviderView `json:"data"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Data.Model != "gemini-test" || response.Data.Source != "environment" || !response.Data.Enabled || !response.Data.Configured {
		t.Fatalf("unexpected environment provider: %+v", response.Data)
	}
}

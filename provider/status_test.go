package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStatusErrorText(t *testing.T) {
	tests := []struct {
		name string
		code int
		body string
		want []string
	}{
		{"gemini quota", 429, `{"error":{"code":429,"message":"You exceeded your current quota, please check your plan\nand billing details."}}`,
			[]string{"Kontingent", "(429)", "You exceeded your current quota, please check your plan and billing details."}},
		{"list", 429, `[{"error":{"message":"Quota exceeded"}}]`, []string{"Kontingent", "Quota exceeded"}},
		{"rate", 429, `{"error":"slow down"}`, []string{"zu viele Anfragen", "slow down"}},
		{"payment", 402, ``, []string{"Kontingent", "(402)"}},
		{"key", 401, `{"message":"bad key"}`, []string{"ungültig (401)", "bad key"}},
		{"forbidden", 403, `{"detail":"no"}`, []string{"(403)", "no"}},
		{"model", 404, `page not found`, []string{"(404)", "page not found"}},
		{"server", 503, `<html>`, []string{"überlastet (503)"}},
		{"other", 400, `{"error":{"message":"bad"}}`, []string{"abgelehnt (400)", "bad"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := newStatusError(test.code, []byte(test.body)).Error()
			for _, want := range test.want {
				if !strings.Contains(got, want) {
					t.Errorf("%q lacks %q", got, want)
				}
			}
			if strings.Contains(got, `{"`) {
				t.Errorf("raw JSON in %q", got)
			}
		})
	}
	if got := newStatusError(500, []byte(strings.Repeat("ä", 400))).Text; got != strings.Repeat("ä", 300)+"…" {
		t.Errorf("shortened wrongly: %d bytes", len(got))
	}
}

func TestEditImageQuotaMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"You exceeded your current quota"}}`))
	}))
	defer server.Close()
	cfg := Config{Name: "img", Kind: "openai", BaseURL: server.URL, APIKey: "g", Model: "m", Extra: map[string]string{ExtraImageAPI: "gemini"}}
	_, err := NewHTTPClient(0).EditImage(context.Background(), cfg, ImageEdit{Prompt: "x", Image: tinyPNG})
	if err == nil || !strings.Contains(err.Error(), "Kontingent des API-Keys") {
		t.Fatalf("got %v", err)
	}
}

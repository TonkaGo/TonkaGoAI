package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStatusErrorText(t *testing.T) {
	tests := []struct {
		name string
		code int
		body string
		want []string
	}{
		{"gemini quota", 429, `{"error":{"code":429,"message":"You exceeded your current quota, please check your plan\nand billing details."}}`,
			[]string{"quota", "(429)", "You exceeded your current quota, please check your plan and billing details."}},
		{"list", 429, `[{"error":{"message":"Quota exceeded"}}]`, []string{"quota", "Quota exceeded"}},
		{"rate", 429, `{"error":"slow down"}`, []string{"too many requests", "slow down"}},
		{"payment", 402, ``, []string{"quota", "(402)"}},
		{"key", 401, `{"message":"bad key"}`, []string{"invalid (401)", "bad key"}},
		{"forbidden", 403, `{"detail":"no"}`, []string{"(403)", "no"}},
		{"model", 404, `page not found`, []string{"(404)", "page not found"}},
		{"server", 503, `<html>`, []string{"overloaded (503)"}},
		{"other", 400, `{"error":{"message":"bad"}}`, []string{"rejected (400)", "bad"}},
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
	if err == nil || !strings.Contains(err.Error(), "API key quota used up") {
		t.Fatalf("got %v", err)
	}
}

func TestReasonOf(t *testing.T) {
	for _, test := range []struct {
		code int
		body string
		want Reason
	}{
		{400, `{"type":"error","error":{"type":"invalid_request_error","message":"Your credit balance is too low to access the Anthropic API."}}`, ReasonCredit},
		{402, ``, ReasonCredit},
		{429, `{"error":{"message":"You exceeded your current quota"}}`, ReasonCredit},
		{429, `{"error":"slow down"}`, ReasonRate},
		{401, ``, ReasonKey},
		{400, `{"error":{"message":"API key not valid. Please pass a valid API key."}}`, ReasonKey},
		{403, ``, ReasonDenied},
		{404, ``, ReasonModel},
		{529, ``, ReasonOverloaded},
		{400, `{"error":{"message":"bad"}}`, ReasonUnknown},
	} {
		if got := ReasonOf(fmt.Errorf("provider: %w", newStatusError(test.code, []byte(test.body)))); got != test.want {
			t.Errorf("%d %s = %q, want %q", test.code, test.body, got, test.want)
		}
	}
	if got := ReasonOf(errors.New("other")); got != ReasonUnknown {
		t.Errorf("other error = %q", got)
	}
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	config := Config{Name: "a", Kind: "openai", BaseURL: server.URL, Model: "m"}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := NewHTTPClient(0).Complete(ctx, config, Complete{Prompt: "x"}); ReasonOf(err) != ReasonTimeout {
		t.Errorf("timeout = %q (%v)", ReasonOf(err), err)
	}
	close(release)
	server.Close()
	if _, err := NewHTTPClient(0).Complete(context.Background(), config, Complete{Prompt: "x"}); ReasonOf(err) != ReasonUnreachable {
		t.Errorf("closed server = %q (%v)", ReasonOf(err), err)
	}
}

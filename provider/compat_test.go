package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEndpointBuilding(t *testing.T) {
	cases := []struct {
		base, path, want string
		extra            map[string]string
	}{
		{"", "", "https://api.openai.com/v1/chat/completions", nil},
		{"http://127.0.0.1:8000", "", "http://127.0.0.1:8000/v1/chat/completions", nil},
		{"https://api.mistral.ai/v1/", "", "https://api.mistral.ai/v1/chat/completions", nil},
		{"https://api.groq.com/openai/v1", "", "https://api.groq.com/openai/v1/chat/completions", nil},
		{"https://generativelanguage.googleapis.com/v1beta/openai", "", "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions", nil},
		{"https://api.perplexity.ai", "/chat/completions", "https://api.perplexity.ai/chat/completions", nil},
		{"https://x.example/full/chat/completions", "", "https://x.example/full/chat/completions", nil},
		{"https://res.openai.azure.com/openai/v1", "", "https://res.openai.azure.com/openai/v1/chat/completions?api-version=preview", map[string]string{ExtraQuery: "api-version=preview"}},
	}
	for _, c := range cases {
		cfg := Config{Kind: "openai", BaseURL: c.base, Extra: c.extra}
		if got := endpoint(cfg, c.path, "/chat/completions"); got != c.want {
			t.Errorf("%q + %q = %q, want %q", c.base, c.path, got, c.want)
		}
	}
	if got := endpoint(Config{Kind: "ollama"}, "", "/chat/completions"); got != "http://127.0.0.1:11434/v1/chat/completions" {
		t.Errorf("ollama default = %q", got)
	}
}

// Custom auth header, extra headers, max_completion_tokens and an
// omitted temperature reach the server; <think> blocks are stripped.
func TestOpenAICompatibleOptions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("api-key") != "azure-key" || r.Header.Get("Authorization") != "" {
			t.Errorf("auth headers: api-key=%q authorization=%q", r.Header.Get("api-key"), r.Header.Get("Authorization"))
		}
		if r.Header.Get("X-Title") != "TonkaGo" {
			t.Errorf("extra header missing")
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if _, ok := body["temperature"]; ok {
			t.Errorf("temperature not omitted: %v", body)
		}
		if body["max_completion_tokens"] != float64(50) || body["max_tokens"] != nil {
			t.Errorf("token field: %v", body)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"<think>hmm</think>\nAntwort"}}]}`))
	}))
	defer server.Close()
	cfg := Config{Name: "azure", Kind: "openai", BaseURL: server.URL + "/openai/v1", APIKey: "azure-key", Model: "dep",
		Extra: map[string]string{ExtraAuthHeader: "api-key", ExtraHeaders: "X-Title: TonkaGo", ExtraMaxTokensField: "max_completion_tokens", ExtraTemperature: "omit"}}
	got, err := NewHTTPClient(0).Complete(context.Background(), cfg, Complete{Prompt: "x", Temperature: 0.4, MaxTokens: 50})
	if err != nil || got != "Antwort" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestListModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"b-model"},{"id":"a-model"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	models, err := NewHTTPClient(0).ListModels(context.Background(), Config{Name: "x", Kind: "openai", BaseURL: server.URL})
	if err != nil || len(models) != 2 || models[0] != "a-model" {
		t.Fatalf("models = %v, %v", models, err)
	}
}

func TestKeyRulesAndCandidates(t *testing.T) {
	if !NeedsAPIKey(Config{Kind: "openai"}) || NeedsAPIKey(Config{Kind: "openai", BaseURL: "http://127.0.0.1:1234/v1"}) ||
		NeedsAPIKey(Config{Kind: "ollama"}) || !NeedsAPIKey(Config{Kind: "anthropic", BaseURL: "https://proxy.example"}) {
		t.Fatal("key rules wrong")
	}
	if err := Validate(Config{Name: "local", Kind: "openai", BaseURL: "http://127.0.0.1:1234/v1"}); err != nil {
		t.Fatalf("local server without key refused: %v", err)
	}
	if err := Validate(Config{Name: "bad", Kind: "openai", BaseURL: "ftp://x", APIKey: "k"}); err == nil {
		t.Fatal("ftp base URL accepted")
	}
	if err := Validate(Config{Name: "bad", Kind: "ollama", Extra: map[string]string{"nonsense": "1"}}); err == nil {
		t.Fatal("unknown extra accepted")
	}
	registry, err := NewRegistry([]Config{
		{Name: "catchall", Kind: "ollama", Priority: 1},
		{Name: "translator-b", Kind: "ollama", Tasks: []string{TaskTranslate}, Priority: 5},
		{Name: "translator-a", Kind: "ollama", Tasks: []string{TaskTranslate}, Priority: 9},
		{Name: "off", Kind: "ollama", Tasks: []string{TaskTranslate}, Priority: 99, Disabled: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range registry.Candidates(TaskTranslate) {
		names = append(names, c.Name)
	}
	if len(names) != 3 || names[0] != "translator-a" || names[1] != "translator-b" || names[2] != "catchall" {
		t.Fatalf("candidates = %v", names)
	}
}

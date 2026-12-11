package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPClientOpenAICompatible(t *testing.T) {
	var gotPath, gotAuth, gotModel string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		var payload openAIRequest
		_ = json.NewDecoder(r.Body).Decode(&payload)
		gotModel = payload.Model
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"  Hallo Welt  "}}]}`))
	}))
	defer server.Close()

	config := Config{Name: "colibri", Kind: "ollama", BaseURL: server.URL, Model: "qwen4-35b-a3b-colibri"}
	client := NewHTTPClient(0)
	result, err := client.Complete(context.Background(), config, Complete{
		System: "du bist hilfreich", Prompt: "sag hallo",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result != "Hallo Welt" {
		t.Fatalf("result = %q", result)
	}
	if gotPath != "/v1/chat/completions" || gotModel != "qwen4-35b-a3b-colibri" {
		t.Fatalf("path=%q model=%q", gotPath, gotModel)
	}
	// Local engines without a key send no Authorization header.
	if gotAuth != "" {
		t.Fatalf("auth = %q", gotAuth)
	}
}

func TestHTTPClientOpenAIWithKey(t *testing.T) {
	var gotAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer server.Close()

	client := NewHTTPClient(0)
	result, err := client.Complete(context.Background(),
		Config{Name: "gpt", Kind: "openai", BaseURL: server.URL, APIKey: "sk-test", Model: "gpt-4o"},
		Complete{Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if result != "ok" || gotAuth != "Bearer sk-test" {
		t.Fatalf("result=%q auth=%q", result, gotAuth)
	}
}

func TestHTTPClientAnthropic(t *testing.T) {
	var gotKey, gotVersion string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-api-key")
		gotVersion = r.Header.Get("anthropic-version")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"Bonjour"}]}`))
	}))
	defer server.Close()

	client := NewHTTPClient(0)
	result, err := client.Complete(context.Background(),
		Config{Name: "claude", Kind: "anthropic", BaseURL: server.URL, APIKey: "sk-ant", Model: "claude-sonnet"},
		Complete{System: "sys", Prompt: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if result != "Bonjour" || gotKey != "sk-ant" || gotVersion == "" {
		t.Fatalf("result=%q key=%q version=%q", result, gotKey, gotVersion)
	}
}

func TestHTTPClientErrorHandling(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	defer server.Close()

	client := NewHTTPClient(0)
	if _, err := client.Complete(context.Background(),
		Config{Name: "x", Kind: "ollama", BaseURL: server.URL, Model: "m"},
		Complete{Prompt: "hi"}); err == nil {
		t.Fatal("expected error for 500")
	}
	// Missing model is rejected before the request.
	if _, err := client.Complete(context.Background(),
		Config{Name: "x", Kind: "ollama", BaseURL: server.URL},
		Complete{Prompt: "hi"}); err == nil {
		t.Fatal("expected error for missing model")
	}
}

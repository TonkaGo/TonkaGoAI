package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPClientCompleteOpenAI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}
		var req openAIRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if req.Model != "gpt-4" {
			t.Errorf("unexpected model: %s", req.Model)
		}
		resp := openAIResponse{
			Choices: []openAIChoice{
				{Message: openAIMsg{Role: "assistant", Content: "Hello!"}},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	client := NewHTTPClient(0)
	cfg := Config{
		Name:    "test",
		Kind:    "openai",
		BaseURL: server.URL,
		APIKey:  "test-key",
		Model:   "gpt-4",
	}
	result, err := client.Complete(context.Background(), cfg, Complete{
		System: "You are helpful.",
		Prompt: "Say hello.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result != "Hello!" {
		t.Fatalf("expected 'Hello!', got %q", result)
	}
}

func TestHTTPClientCompleteAnthropic(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("x-api-key") != "test-key" {
			t.Errorf("unexpected api key header: %s", r.Header.Get("x-api-key"))
		}
		if r.Header.Get("anthropic-version") != "2023-06-01" {
			t.Errorf("unexpected anthropic version: %s", r.Header.Get("anthropic-version"))
		}
		resp := anthropicResponse{
			Content: []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}{
				{Type: "text", Text: "Bonjour!"},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	client := NewHTTPClient(0)
	cfg := Config{
		Name:    "test",
		Kind:    "anthropic",
		BaseURL: server.URL,
		APIKey:  "test-key",
		Model:   "claude-sonnet-4-20250514",
	}
	result, err := client.Complete(context.Background(), cfg, Complete{
		System: "You are helpful.",
		Prompt: "Say bonjour.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result != "Bonjour!" {
		t.Fatalf("expected 'Bonjour!', got %q", result)
	}
}

func TestHTTPClientCompleteError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		if _, err := w.Write([]byte("internal error")); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	client := NewHTTPClient(0)
	cfg := Config{
		Name:    "test",
		Kind:    "openai",
		BaseURL: server.URL,
		APIKey:  "k",
		Model:   "gpt-4",
	}
	_, err := client.Complete(context.Background(), cfg, Complete{Prompt: "hi"})
	if err == nil {
		t.Fatal("expected error for 500 response")
	}
}

func TestHTTPClientCompleteUnsupportedKind(t *testing.T) {
	client := NewHTTPClient(0)
	cfg := Config{Name: "test", Kind: "bogus"}
	_, err := client.Complete(context.Background(), cfg, Complete{Prompt: "hi"})
	if err == nil {
		t.Fatal("expected error for unsupported kind")
	}
}

func TestHTTPClientCompleteNoModel(t *testing.T) {
	client := NewHTTPClient(0)
	cfg := Config{Name: "test", Kind: "openai", APIKey: "k"}
	_, err := client.Complete(context.Background(), cfg, Complete{Prompt: "hi"})
	if err == nil {
		t.Fatal("expected error for missing model")
	}
}

func TestHTTPClientCompleteEmptyResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := openAIResponse{Choices: []openAIChoice{}}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	client := NewHTTPClient(0)
	cfg := Config{
		Name:    "test",
		Kind:    "openai",
		BaseURL: server.URL,
		APIKey:  "k",
		Model:   "gpt-4",
	}
	_, err := client.Complete(context.Background(), cfg, Complete{Prompt: "hi"})
	if err == nil {
		t.Fatal("expected error for empty choices")
	}
}

func TestHTTPClientCompleteAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := openAIResponse{
			Error: &struct {
				Message string `json:"message"`
			}{Message: "rate limited"},
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	client := NewHTTPClient(0)
	cfg := Config{
		Name:    "test",
		Kind:    "openai",
		BaseURL: server.URL,
		APIKey:  "k",
		Model:   "gpt-4",
	}
	_, err := client.Complete(context.Background(), cfg, Complete{Prompt: "hi"})
	if err == nil {
		t.Fatal("expected error for API error response")
	}
}

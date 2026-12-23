package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// A single client serves many independent editors. Echo only the submitted
// user message, so a response matched to the wrong request fails the test.
func TestConcurrentEditorsKeepTheirOwnAnswers(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req openAIRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			http.Error(w, "missing prompt", http.StatusBadRequest)
			return
		}
		message := req.Messages[len(req.Messages)-1]
		if message.Role != "user" {
			http.Error(w, "expected user", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(openAIResponse{Choices: []openAIChoice{{Message: openAIMsg{Role: "assistant", Content: message.Content}}}}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	client := NewHTTPClient(0)
	cfg := Config{Name: server.URL, Kind: "openai", BaseURL: server.URL, Model: "echo", APIKey: "fixture"}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			prompt := fmt.Sprintf("editor %d", i)
			got, err := client.Complete(ctx, cfg, Complete{System: "Echo", Prompt: prompt})
			if err != nil || got != prompt {
				t.Errorf("%s received %q, err %v", prompt, got, err)
			}
		}()
	}
	close(start)
	wg.Wait()
}

package provider

import (
	"context"
	"os"
	"strings"
	"testing"
)

// TestColibriLiveTranslation exercises the OpenAI-compatible client
// against the locally running colibri engine (coli serve on port
// 8000). It is skipped unless COLIBRI_LIVE=1, so the regular test
// run stays offline.
func TestColibriLiveTranslation(t *testing.T) {
	if os.Getenv("COLIBRI_LIVE") != "1" {
		t.Skip("set COLIBRI_LIVE=1 to run against the local colibri engine")
	}
	baseURL := os.Getenv("COLIBRI_BASE_URL")
	if baseURL == "" {
		baseURL = "http://127.0.0.1:8000"
	}
	model := os.Getenv("COLIBRI_MODEL")
	if model == "" {
		model = "qwen4-35b-a3b-colibri"
	}
	registry, err := NewRegistry([]Config{{
		Name: "colibri", Kind: "ollama", BaseURL: baseURL, Model: model,
		Tasks: []string{TaskTranslate}, Priority: 10,
	}})
	if err != nil {
		t.Fatal(err)
	}
	config, ok := registry.ForTask(TaskTranslate)
	if !ok {
		t.Fatal("colibri not resolved for translate")
	}
	client := NewHTTPClient(0)
	result, err := client.Complete(context.Background(), config, Complete{
		System: "Uebersetze den Text in das gewuenschte Ziel. Antworte nur mit der Uebersetzung.",
		Prompt: "Zielsprache: Deutsch\nText: Good morning",
	})
	if err != nil {
		t.Fatalf("colibri completion: %v", err)
	}
	if !strings.Contains(strings.ToLower(result), "morgen") {
		t.Fatalf("unexpected translation: %q", result)
	}
	t.Logf("colibri translation: %q", result)
}

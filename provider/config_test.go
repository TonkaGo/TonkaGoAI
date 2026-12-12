package provider

import (
	"encoding/json"
	"testing"
)

func TestLoadStoreConfigEmpty(t *testing.T) {
	cfg, err := LoadStoreConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Providers) != 0 {
		t.Fatalf("expected empty providers, got %d", len(cfg.Providers))
	}
}

func TestLoadStoreConfigInvalidJSON(t *testing.T) {
	_, err := LoadStoreConfig([]byte("not json"))
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestLoadStoreConfigValid(t *testing.T) {
	raw := `{"providers":[{"name":"test","kind":"openai","api_key":"sk-123","model":"gpt-4","tasks":["translate"],"priority":5}]}`
	cfg, err := LoadStoreConfig([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Providers) != 1 {
		t.Fatalf("expected 1 provider, got %d", len(cfg.Providers))
	}
	if cfg.Providers[0].Name != "test" {
		t.Fatalf("expected name 'test', got %q", cfg.Providers[0].Name)
	}
}

func TestSaveStoreConfigRoundTrip(t *testing.T) {
	original := &StoreConfig{
		Providers: []Config{
			{Name: "a", Kind: "openai", APIKey: "sk-123", Model: "gpt-4", Tasks: []string{"translate"}, Priority: 5},
			{Name: "b", Kind: "ollama", Model: "colibri"},
		},
	}
	raw, err := SaveStoreConfig(original)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadStoreConfig(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Providers) != 2 {
		t.Fatalf("expected 2 providers, got %d", len(loaded.Providers))
	}
	if loaded.Providers[0].Name != "a" {
		t.Fatalf("expected first provider 'a', got %q", loaded.Providers[0].Name)
	}
	if loaded.Providers[1].Name != "b" {
		t.Fatalf("expected second provider 'b', got %q", loaded.Providers[1].Name)
	}
}

func TestSaveStoreConfigIncludesAPIKey(t *testing.T) {
	cfg := &StoreConfig{
		Providers: []Config{
			{Name: "a", Kind: "openai", APIKey: "sk-secret"},
		},
	}
	raw, err := SaveStoreConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	// API key should be in the raw JSON (stored server-side only)
	var parsed map[string]any
	json.Unmarshal(raw, &parsed)
	providers := parsed["providers"].([]any)
	first := providers[0].(map[string]any)
	if first["api_key"] != "sk-secret" {
		t.Fatalf("expected api_key in stored JSON, got %v", first["api_key"])
	}
}

func TestStoreKey(t *testing.T) {
	if StoreKey != "ai_providers" {
		t.Fatalf("expected StoreKey 'ai_providers', got %q", StoreKey)
	}
}
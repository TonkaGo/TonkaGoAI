package provider

import (
	"testing"
)

func TestNewRegistryRejectsDuplicateNames(t *testing.T) {
	_, err := NewRegistry([]Config{
		{Name: "a", Kind: "openai", APIKey: "k"},
		{Name: "a", Kind: "openai", APIKey: "k"},
	})
	if err == nil {
		t.Fatal("expected error for duplicate names")
	}
}

func TestNewRegistryRejectsUnknownKind(t *testing.T) {
	_, err := NewRegistry([]Config{
		{Name: "a", Kind: "unknown"},
	})
	if err == nil {
		t.Fatal("expected error for unknown kind")
	}
}

func TestNewRegistryRejectsMissingAPIKey(t *testing.T) {
	_, err := NewRegistry([]Config{
		{Name: "a", Kind: "openai"},
	})
	if err == nil {
		t.Fatal("expected error for missing API key")
	}
}

func TestNewRegistryAllowsOllamaWithoutKey(t *testing.T) {
	_, err := NewRegistry([]Config{
		{Name: "local", Kind: "ollama"},
	})
	if err != nil {
		t.Fatalf("ollama without key should be valid: %v", err)
	}
}

func TestNewRegistryRejectsUnknownTask(t *testing.T) {
	_, err := NewRegistry([]Config{
		{Name: "a", Kind: "openai", APIKey: "k", Tasks: []string{"unknown"}},
	})
	if err == nil {
		t.Fatal("expected error for unknown task")
	}
}

func TestRegistryForTaskPriority(t *testing.T) {
	registry, err := NewRegistry([]Config{
		{Name: "low", Kind: "openai", APIKey: "k", Tasks: []string{"translate"}, Priority: 1},
		{Name: "high", Kind: "openai", APIKey: "k", Tasks: []string{"translate"}, Priority: 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, ok := registry.ForTask(TaskTranslate)
	if !ok {
		t.Fatal("expected provider for translate task")
	}
	if cfg.Name != "high" {
		t.Fatalf("expected high priority provider, got %q", cfg.Name)
	}
}

func TestRegistryForTaskFallback(t *testing.T) {
	registry, err := NewRegistry([]Config{
		{Name: "any", Kind: "openai", APIKey: "k"}, // no tasks = accepts all
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, ok := registry.ForTask(TaskGenerate)
	if !ok {
		t.Fatal("expected fallback provider")
	}
	if cfg.Name != "any" {
		t.Fatalf("expected 'any', got %q", cfg.Name)
	}
}

func TestRegistryForTaskSkipsDisabled(t *testing.T) {
	registry, err := NewRegistry([]Config{
		{Name: "off", Kind: "openai", APIKey: "k", Tasks: []string{"translate"}, Disabled: true},
		{Name: "on", Kind: "openai", APIKey: "k", Tasks: []string{"translate"}, Priority: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, ok := registry.ForTask(TaskTranslate)
	if !ok {
		t.Fatal("expected enabled provider")
	}
	if cfg.Name != "on" {
		t.Fatalf("expected 'on', got %q", cfg.Name)
	}
}

func TestRegistryForTaskNoProvider(t *testing.T) {
	registry, err := NewRegistry([]Config{
		{Name: "gen", Kind: "openai", APIKey: "k", Tasks: []string{"generate"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, ok := registry.ForTask(TaskTranslate)
	if ok {
		t.Fatal("expected no provider for translate task")
	}
}

func TestRegistryForTaskInvalidTask(t *testing.T) {
	registry, _ := NewRegistry([]Config{
		{Name: "any", Kind: "openai", APIKey: "k"},
	})
	_, ok := registry.ForTask("bogus")
	if ok {
		t.Fatal("expected false for invalid task")
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		cfg     Config
		wantErr bool
	}{
		{"valid openai", Config{Name: "a", Kind: "openai", APIKey: "k"}, false},
		{"valid ollama", Config{Name: "a", Kind: "ollama"}, false},
		{"valid anthropic", Config{Name: "a", Kind: "anthropic", APIKey: "k"}, false},
		{"missing name", Config{Kind: "openai", APIKey: "k"}, true},
		{"unknown kind", Config{Name: "a", Kind: "bogus"}, true},
		{"missing key", Config{Name: "a", Kind: "openai"}, true},
		{"unknown task", Config{Name: "a", Kind: "openai", APIKey: "k", Tasks: []string{"bogus"}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Validate(tt.cfg)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestTasks(t *testing.T) {
	tasks := Tasks()
	if len(tasks) != 7 { // incl. image
		t.Fatalf("expected 7 tasks, got %d", len(tasks))
	}
}

func TestKinds(t *testing.T) {
	kinds := Kinds()
	if len(kinds) != 3 {
		t.Fatalf("expected 3 kinds, got %d", len(kinds))
	}
}
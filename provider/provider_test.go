package provider

import "testing"

func TestRegistryRejectsInvalidConfigs(t *testing.T) {
	if _, err := NewRegistry([]Config{{Name: "", Kind: "openai", APIKey: "k"}}); err == nil {
		t.Fatal("missing name accepted")
	}
	if _, err := NewRegistry([]Config{{Name: "a", Kind: "mystery", APIKey: "k"}}); err == nil {
		t.Fatal("unknown kind accepted")
	}
	if _, err := NewRegistry([]Config{{Name: "a", Kind: "openai"}}); err == nil {
		t.Fatal("missing api key accepted")
	}
	if _, err := NewRegistry([]Config{
		{Name: "a", Kind: "ollama"},
		{Name: "a", Kind: "ollama"},
	}); err == nil {
		t.Fatal("duplicate name accepted")
	}
	if _, err := NewRegistry([]Config{{Name: "a", Kind: "ollama", Tasks: []string{"nope"}}}); err == nil {
		t.Fatal("unknown task accepted")
	}
	// Ollama needs no API key.
	if _, err := NewRegistry([]Config{{Name: "local", Kind: "ollama"}}); err != nil {
		t.Fatalf("ollama without key: %v", err)
	}
}

func TestForTaskRouting(t *testing.T) {
	registry, err := NewRegistry([]Config{
		{Name: "gpt", Kind: "openai", APIKey: "k", Tasks: []string{TaskTranslate}, Priority: 10},
		{Name: "claude", Kind: "anthropic", APIKey: "k", Tasks: []string{TaskGenerate}, Priority: 5},
		{Name: "local", Kind: "ollama", Priority: 1}, // no tasks: accepts everything
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := registry.ForTask(TaskTranslate); !ok || got.Name != "gpt" {
		t.Fatalf("translate = %+v ok=%v", got, ok)
	}
	if got, ok := registry.ForTask(TaskGenerate); !ok || got.Name != "claude" {
		t.Fatalf("generate = %+v ok=%v", got, ok)
	}
	// No provider assigned to check: the general fallback wins.
	if got, ok := registry.ForTask(TaskCheck); !ok || got.Name != "local" {
		t.Fatalf("check fallback = %+v ok=%v", got, ok)
	}
	if _, ok := registry.ForTask("bogus"); ok {
		t.Fatal("unknown task resolved")
	}
}

func TestForTaskSkipsDisabled(t *testing.T) {
	registry, err := NewRegistry([]Config{
		{Name: "gpt", Kind: "openai", APIKey: "k", Tasks: []string{TaskTranslate}, Disabled: true, Priority: 10},
		{Name: "claude", Kind: "anthropic", APIKey: "k", Tasks: []string{TaskTranslate}, Priority: 5},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := registry.ForTask(TaskTranslate); !ok || got.Name != "claude" {
		t.Fatalf("disabled provider used: %+v ok=%v", got, ok)
	}
	empty, err := NewRegistry(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := empty.ForTask(TaskTranslate); ok {
		t.Fatal("empty registry resolved a provider")
	}
}

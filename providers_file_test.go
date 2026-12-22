package tonkagoai

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TonkaGo/TonkaGoAI/provider"
)

func writeProvidersFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ai-providers.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestProvidersFile(t *testing.T) {
	t.Setenv("TEST_MISTRAL_KEY", " secret ")
	path := writeProvidersFile(t, `{"providers": [
		{"name": "Mistral", "preset": "mistral", "api_key_env": "TEST_MISTRAL_KEY", "model": "mistral-small-latest", "priority": 5},
		{"name": "Lokal", "kind": "openai", "base_url": "http://llm:8000/v1", "model": "m", "tasks": ["translate"]},
		{"name": "Ohne Variable", "preset": "openai", "api_key_env": "TEST_MISSING_KEY"},
		{"name": "Klartext", "kind": "anthropic", "api_key": "sk-plain"},
		{"name": "Vorlage", "preset": "nope"},
		{"name": "Lokal", "kind": "ollama"},
		{"kind": "ollama"}
	]}`)
	list, err := loadProvidersFile(path)
	if err != nil || len(list) != 7 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if m := list[0]; m.Problem != "" || m.APIKey != "secret" || m.BaseURL != "https://api.mistral.ai/v1" || m.Model != "mistral-small-latest" || m.Kind != "openai" {
		t.Errorf("preset = %+v", m)
	}
	if list[1].Problem != "" {
		t.Errorf("local provider: %s", list[1].Problem)
	}
	for i, want := range map[int]string{2: "TEST_MISSING_KEY", 3: "api_key_env", 4: "nope", 5: "twice", 6: "name is missing"} {
		if !strings.Contains(list[i].Problem, want) {
			t.Errorf("entry %d: problem = %q, want %q", i, list[i].Problem, want)
		}
	}

	// File entries win over stored ones with the same name; broken ones
	// are left out.
	merged := mergeProviders(list[:3], []provider.Config{{Name: "Mistral", Kind: "ollama"}, {Name: "Studio", Kind: "ollama"}})
	if len(merged) != 3 || merged[0].Kind != "openai" || merged[2].Name != "Studio" {
		t.Errorf("merged = %+v", merged)
	}
	if _, err := provider.NewRegistry(merged); err != nil {
		t.Error(err)
	}

	// The browser sees the source and the problem, never a key.
	shown := providerList([]provider.Config{{Name: "Mistral", Kind: "ollama"}}, list[:3])
	if shown[0].Problem == "" || shown[0].Source != "" || shown[1].Source != "file" || !shown[1].HasAPIKey || shown[3].Problem == "" {
		t.Errorf("shown = %+v", shown)
	}
}

func TestProvidersFilePath(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("config/ai", 0o700); err != nil {
		t.Fatal(err)
	}
	want := func(path string) {
		t.Helper()
		if got := providersFilePath(); got != path {
			t.Errorf("path = %s, want %s", got, path)
		}
	}
	want(defaultProvidersFile)
	for _, path := range []string{formerProvidersFile, defaultProvidersFile} {
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		want(path)
	}
	t.Setenv(providersFileEnv, "other.json")
	want("other.json")
}

func TestProvidersFileErrors(t *testing.T) {
	if list, err := loadProvidersFile(filepath.Join(t.TempDir(), "missing.json")); err != nil || list != nil {
		t.Errorf("missing file = %v, %v", list, err)
	}
	for _, content := range []string{`{`, `[]`, `{"providers": [{"name": "x", "modell": "typo"}]}`} {
		if _, err := loadProvidersFile(writeProvidersFile(t, content)); err == nil {
			t.Errorf("%s: no error", content)
		}
	}
	// The shipped example must stay valid.
	list, err := loadProvidersFile("docs/ai-providers.example.json")
	if err != nil || len(list) == 0 {
		t.Fatalf("example = %v, %v", list, err)
	}
	for _, item := range list {
		if item.Problem != "" && !strings.HasPrefix(item.Problem, "environment variable") {
			t.Errorf("example %s: %s", item.Name, item.Problem)
		}
	}
}

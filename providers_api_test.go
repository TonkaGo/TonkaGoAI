package tonkagoai

import (
	"testing"

	"github.com/TonkaGo/TonkaGoAI/provider"
)

// The dialog never receives keys; saving a provider without typing the
// key again must keep the stored one (also after a rename), and only an
// explicit clear removes it.
func TestProviderInputKeepsStoredKey(t *testing.T) {
	stored := []provider.Config{{Name: "OpenAI", Kind: "openai", APIKey: "sk-stored"}}
	kept, _ := resolveInput(stored, providerInput{Config: provider.Config{Name: "OpenAI", Kind: "openai"}})
	if kept.APIKey != "sk-stored" {
		t.Fatalf("key lost: %q", kept.APIKey)
	}
	renamed, _ := resolveInput(stored, providerInput{Config: provider.Config{Name: "OpenAI prod", Kind: "openai"}, PreviousName: "OpenAI"})
	if renamed.APIKey != "sk-stored" {
		t.Fatalf("key lost on rename: %q", renamed.APIKey)
	}
	replaced, _ := resolveInput(stored, providerInput{Config: provider.Config{Name: "OpenAI", Kind: "openai", APIKey: " sk-new "}})
	if replaced.APIKey != "sk-new" {
		t.Fatalf("new key not used: %q", replaced.APIKey)
	}
	cleared, _ := resolveInput(stored, providerInput{Config: provider.Config{Name: "OpenAI", Kind: "openai"}, ClearAPIKey: true})
	if cleared.APIKey != "" {
		t.Fatal("key not cleared")
	}
	other, _ := resolveInput(stored, providerInput{Config: provider.Config{Name: "Other", Kind: "openai"}})
	if other.APIKey != "" {
		t.Fatal("key of another provider copied")
	}
}

func TestProviderPresetsAreValidShapes(t *testing.T) {
	for _, p := range providerPresets {
		cfg := provider.Config{Name: p.Label, Kind: p.Kind, BaseURL: p.BaseURL, Model: p.Model, Extra: p.Extra, APIKey: "k"}
		if p.Key == "custom" {
			continue // placeholder URL, user completes it
		}
		if err := provider.Validate(cfg); err != nil {
			t.Errorf("preset %s: %v", p.Key, err)
		}
	}
}

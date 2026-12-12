package provider

import (
	"encoding/json"
	"fmt"
	"strings"
)

// StoreKey persists provider configurations as JSON in the settings table.
// The bundle owns its own settings key; the core settings catalog is a
// hard whitelist and cannot be extended from a bundle, so the bundle
// writes directly via the store layer.
const StoreKey = "ai_providers"

// StoreConfig is the persisted form of the provider list.
// API keys are stored server-side only; they are never sent to the client.
type StoreConfig struct {
	Providers []Config `json:"providers"`
}

// LoadStoreConfig parses the raw JSON value from the settings table.
// Returns an empty config when raw is nil or empty.
func LoadStoreConfig(raw []byte) (*StoreConfig, error) {
	if len(raw) == 0 {
		return &StoreConfig{}, nil
	}
	var cfg StoreConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("provider config: invalid JSON: %w", err)
	}
	return &cfg, nil
}

// SaveStoreConfig serialises the provider list for storage.
// API keys are included (stored server-side only).
func SaveStoreConfig(cfg *StoreConfig) ([]byte, error) {
	return json.Marshal(cfg)
}

// Validate checks a single Config for common mistakes and returns a
// human-readable error or nil. It is used by the admin API before
// persisting a change.
func Validate(c Config) error {
	if strings.TrimSpace(c.Name) == "" {
		return fmt.Errorf("name is required")
	}
	switch c.Kind {
	case "openai", "anthropic", "ollama":
	default:
		return fmt.Errorf("unknown kind %q (want openai, anthropic or ollama)", c.Kind)
	}
	if c.Kind != "ollama" && strings.TrimSpace(c.APIKey) == "" {
		return fmt.Errorf("api key is required for kind %q", c.Kind)
	}
	for _, task := range c.Tasks {
		if !validTask(task) {
			return fmt.Errorf("unknown task %q", task)
		}
	}
	return nil
}

// Tasks returns the list of valid task names for the UI.
func Tasks() []string {
	return []string{
		TaskTranslate,
		TaskGenerate,
		TaskCheck,
		TaskAutomate,
		TaskRewrite,
		TaskDefault,
	}
}

// Kinds returns the list of valid provider kinds for the UI.
func Kinds() []string {
	return []string{"openai", "anthropic", "ollama"}
}
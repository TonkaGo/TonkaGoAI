// Package provider defines the AI provider abstraction of the bundle:
// multiple providers (OpenAI-compatible, Anthropic, local/Ollama, ...)
// can be configured side by side and assigned to tasks, because no
// single model is best at every job.
package provider

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Task names a capability that can be routed to a provider.
const (
	TaskTranslate = "translate"
	TaskGenerate  = "generate"
	TaskCheck     = "check"
	TaskAutomate  = "automate"
	TaskRewrite   = "rewrite"
	// TaskDescribe reads an image and answers with text. Like TaskImage it
	// needs an explicit assignment: not every model can read images.
	TaskDescribe = "describe"
	TaskDefault  = "default"
)

// Config is one configured provider (secrets stay server-side).
type Config struct {
	Name    string            `json:"name"`
	Kind    string            `json:"kind"` // openai | anthropic | ollama
	BaseURL string            `json:"base_url,omitempty"`
	APIKey  string            `json:"api_key,omitempty"`
	Model   string            `json:"model,omitempty"`
	Tasks   []string          `json:"tasks,omitempty"`
	Extra   map[string]string `json:"extra,omitempty"`
	// Disabled marks the provider as inactive; the zero value keeps
	// it enabled, so listing a provider in a config is enough to
	// activate it (an explicit Enabled=false would be ambiguous
	// with the unset zero value).
	Disabled bool `json:"disabled,omitempty"`
	Priority int  `json:"priority"`
}

// Registry holds the configured providers in a deterministic order.
type Registry struct {
	providers []Config
}

// NewRegistry builds a registry from configs; invalid entries are
// rejected with an error naming the provider.
func NewRegistry(configs []Config) (*Registry, error) {
	registry := &Registry{}
	seen := map[string]bool{}
	for _, config := range configs {
		if strings.TrimSpace(config.Name) == "" {
			return nil, fmt.Errorf("provider: name is required")
		}
		if seen[config.Name] {
			return nil, fmt.Errorf("provider %q: duplicate name", config.Name)
		}
		seen[config.Name] = true
		switch config.Kind {
		case "openai", "anthropic", "ollama":
		default:
			return nil, fmt.Errorf("provider %q: unknown kind %q", config.Name, config.Kind)
		}
		if NeedsAPIKey(config) && strings.TrimSpace(config.APIKey) == "" {
			return nil, fmt.Errorf("provider %q: api key is required", config.Name)
		}
		for _, task := range config.Tasks {
			if !validTask(task) {
				return nil, fmt.Errorf("provider %q: unknown task %q", config.Name, task)
			}
		}
		if AwaitingOpenAIKey(config) {
			continue
		}
		registry.providers = append(registry.providers, config)
	}
	sort.SliceStable(registry.providers, func(i, j int) bool {
		return registry.providers[i].Priority > registry.providers[j].Priority
	})
	return registry, nil
}

func validTask(task string) bool {
	switch task {
	case TaskTranslate, TaskGenerate, TaskCheck, TaskAutomate, TaskRewrite, TaskDefault, TaskImage, TaskDescribe:
		return true
	}
	return false
}

// Providers lists all configured providers (without secrets).
func (r *Registry) Providers() []Config {
	result := make([]Config, len(r.providers))
	copy(result, r.providers)
	return result
}

// NeedsAPIKey reports whether a provider cannot work without a key:
// Anthropic and the OpenAI cloud do; local or self-hosted
// OpenAI-compatible servers (own base URL) and Ollama may run open.
func NeedsAPIKey(config Config) bool {
	switch config.Kind {
	case "ollama":
		return false
	case "openai":
		return strings.TrimSpace(config.BaseURL) == ""
	default:
		return true
	}
}

// Candidates lists the enabled providers for a task in the order they
// are tried: providers assigned to the task by priority, then the
// catch-all providers (no task list). A caller falls back to the next
// candidate when one fails, so a second provider keeps the studio
// working while the first one is down.
func (r *Registry) Candidates(task string) []Config {
	if !validTask(task) {
		return nil
	}
	var assigned, fallback []Config
	for _, provider := range r.providers {
		if provider.Disabled {
			continue
		}
		if len(provider.Tasks) == 0 {
			fallback = append(fallback, provider)
			continue
		}
		for _, t := range provider.Tasks {
			if t == task {
				assigned = append(assigned, provider)
				break
			}
		}
	}
	return append(assigned, fallback...)
}

// ForTask resolves the provider for a task: the highest-priority
// enabled provider assigned to the task; when no provider is assigned
// to the task, the highest-priority enabled provider overall is used
// (a provider without task assignments accepts every task).
func (r *Registry) ForTask(task string) (Config, bool) {
	if !validTask(task) {
		return Config{}, false
	}
	var fallback *Config
	for i := range r.providers {
		provider := r.providers[i]
		if provider.Disabled {
			continue
		}
		if len(provider.Tasks) == 0 {
			if fallback == nil {
				fallback = &provider
			}
			continue
		}
		for _, assigned := range provider.Tasks {
			if assigned == task {
				return provider, true
			}
		}
	}
	if fallback != nil {
		return *fallback, true
	}
	return Config{}, false
}

// Complete is the request shape handed to a provider client.
type Complete struct {
	System string
	Prompt string
	// Image is an optional JPEG that the model reads with the prompt.
	Image       []byte
	Model       string
	Temperature float64
	MaxTokens   int
	// Timeout replaces PerCallTimeout for long generations (e.g. whole
	// templates on a local model); 0 keeps the default.
	Timeout time.Duration
}

// Client performs one completion for a provider config.
type Client interface {
	Complete(ctx context.Context, config Config, request Complete) (string, error)
}

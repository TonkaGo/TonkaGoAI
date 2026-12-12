package tonkagoai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/TonkaGo/TonkaGoAI/provider"
)

// providersAPI handles CRUD for the AI provider configuration.
// It is mounted under /admin/plugins/ai/providers and requires the
// ai.manage permission (enforced by the plugin router middleware).
type providersAPI struct {
	store providerStore
}

// providerStore abstracts reading and writing the provider config
// from the settings table. The bundle implements this via the core
// store layer (see bundle.go BindHost).
type providerStore interface {
	Load(ctx context.Context) (*provider.StoreConfig, error)
	Save(ctx context.Context, cfg *provider.StoreConfig) error
}

// ServeHTTP dispatches to the individual handlers.
func (a *providersAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/":
		a.list(w, r)
	case r.Method == http.MethodPut && r.URL.Path == "/":
		a.replace(w, r)
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}

// providerResponse is the JSON shape sent to the client. API keys are
// never included; instead a boolean flag indicates whether a key is set.
type providerResponse struct {
	Name      string            `json:"name"`
	Kind      string            `json:"kind"`
	BaseURL   string            `json:"base_url,omitempty"`
	Model     string            `json:"model,omitempty"`
	Tasks     []string          `json:"tasks,omitempty"`
	Extra     map[string]string `json:"extra,omitempty"`
	Disabled  bool              `json:"disabled,omitempty"`
	Priority  int               `json:"priority"`
	HasAPIKey bool              `json:"has_api_key"`
}

func toResponse(c provider.Config) providerResponse {
	return providerResponse{
		Name:      c.Name,
		Kind:      c.Kind,
		BaseURL:   c.BaseURL,
		Model:     c.Model,
		Tasks:     c.Tasks,
		Extra:     c.Extra,
		Disabled:  c.Disabled,
		Priority:  c.Priority,
		HasAPIKey: strings.TrimSpace(c.APIKey) != "",
	}
}

func (a *providersAPI) list(w http.ResponseWriter, r *http.Request) {
	cfg, err := a.store.Load(r.Context())
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	resp := make([]providerResponse, len(cfg.Providers))
	for i, p := range cfg.Providers {
		resp[i] = toResponse(p)
	}
	writeJSON(w, http.StatusOK, resp)
}

// replaceRequest is the PUT body: the full provider list.
type replaceRequest struct {
	Providers []provider.Config `json:"providers"`
}

func (a *providersAPI) replace(w http.ResponseWriter, r *http.Request) {
	var req replaceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}
	// Validate every entry before persisting.
	for _, p := range req.Providers {
		if err := provider.Validate(p); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	cfg := &provider.StoreConfig{Providers: req.Providers}
	if err := a.store.Save(r.Context(), cfg); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// Return the saved list (without keys) so the UI can refresh.
	resp := make([]providerResponse, len(cfg.Providers))
	for i, p := range cfg.Providers {
		resp[i] = toResponse(p)
	}
	writeJSON(w, http.StatusOK, resp)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// noopProviderStore is a placeholder until the core exposes settings access.
type noopProviderStore struct{}

func (s *noopProviderStore) Load(ctx context.Context) (*provider.StoreConfig, error) {
	return &provider.StoreConfig{}, nil
}

func (s *noopProviderStore) Save(ctx context.Context, cfg *provider.StoreConfig) error {
	return nil
}

// settingsStore is the subset of the core store that the bundle needs
// for reading and writing its own settings key. The core store is
// injected via BindHost; see bundle.go.
type settingsStore interface {
	// GetSettingValue returns the raw JSON value for a key, or nil if not set.
	GetSettingValue(ctx context.Context, key string) (json.RawMessage, error)
	// UpsertSetting writes a raw JSON value for a key.
	UpsertSetting(ctx context.Context, key string, value json.RawMessage) error
}

// coreProviderStore implements providerStore using the core settings table.
type coreProviderStore struct {
	store settingsStore
}

func (s *coreProviderStore) Load(ctx context.Context) (*provider.StoreConfig, error) {
	raw, err := s.store.GetSettingValue(ctx, provider.StoreKey)
	if err != nil {
		return nil, fmt.Errorf("provider store: load: %w", err)
	}
	return provider.LoadStoreConfig(raw)
}

func (s *coreProviderStore) Save(ctx context.Context, cfg *provider.StoreConfig) error {
	raw, err := provider.SaveStoreConfig(cfg)
	if err != nil {
		return fmt.Errorf("provider store: save: %w", err)
	}
	if err := s.store.UpsertSetting(ctx, provider.StoreKey, raw); err != nil {
		return fmt.Errorf("provider store: upsert: %w", err)
	}
	return nil
}
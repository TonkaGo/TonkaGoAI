package tonkagoai

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/TonkaGo/TonkaGoAI/provider"
)

// providersAPI handles CRUD for the AI provider configuration.
// It is mounted under /admin/plugins/ai/providers and requires the
// ai.manage permission (enforced by the plugin router middleware).
type providersAPI struct {
	bundle *aiBundle
}

// providerStore abstracts reading and writing the provider config
// from the settings table. The bundle implements this via the core
// store layer (see bundle.go BindHost).
type providerStore interface {
	Load(ctx context.Context) (*provider.StoreConfig, error)
	Save(ctx context.Context, cfg *provider.StoreConfig) error
}

// ServeHTTP dispatches to the individual handlers (full paths):
// GET/PUT …/providers/api, POST …/providers/test.
func (a *providersAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/providers/api"):
		a.list(w, r)
	case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/providers/api"):
		a.replace(w, r)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/providers/test"):
		a.test(w, r)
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
	store, err := a.bundle.Store()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	cfg, err := store.Load(r.Context())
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
	store, err := a.bundle.Store()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if err := store.Save(r.Context(), cfg); err != nil {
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

// testRequest is the POST body for connection testing.
type testRequest struct {
	Name string `json:"name"`
}

// testResponse is the JSON response for connection testing.
type testResponse struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

// test verifies that a provider can be reached and responds.
func (a *providersAPI) test(w http.ResponseWriter, r *http.Request) {
	var req testRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}

	store, err := a.bundle.Store()
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	cfg, err := store.Load(r.Context())
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// Find the provider by name.
	var target *provider.Config
	for i := range cfg.Providers {
		if cfg.Providers[i].Name == req.Name {
			target = &cfg.Providers[i]
			break
		}
	}
	if target == nil {
		writeJSON(w, http.StatusNotFound, testResponse{OK: false, Message: "provider not found"})
		return
	}

	// Try to complete a minimal request.
	client := provider.NewHTTPClient(0)
	_, err = client.Complete(r.Context(), *target, provider.Complete{
		System:    "You are a test assistant.",
		Prompt:    "Reply with exactly: OK",
		Temperature: 0,
		MaxTokens:  10,
	})
	if err != nil {
		writeJSON(w, http.StatusOK, testResponse{OK: false, Message: err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, testResponse{OK: true, Message: "Connection successful"})
}
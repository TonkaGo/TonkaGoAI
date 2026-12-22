package tonkagoai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/TonkaGo/TonkaGoAI/internal/textutil"
	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/bundle/secret"
	"github.com/TonkaGo/TonkaGoCore/i18n"
)

// providersAPI handles the AI provider configuration. It is mounted
// under /admin/plugins/ai/providers and requires the ai.manage
// permission (enforced by the plugin router middleware). API keys are
// write-only: they are stored encrypted (TONKAGO_AI_SECRET_KEY) and
// never sent back to the browser.
type providersAPI struct {
	bundle *aiBundle
}

// providerStore abstracts reading and writing the provider config.
type providerStore interface {
	Load(ctx context.Context) (*provider.StoreConfig, error)
	Save(ctx context.Context, cfg *provider.StoreConfig) error
}

// ServeHTTP dispatches (full paths):
//
//	GET  …/providers/api      list (without keys)
//	PUT  …/providers/api      replace the list (empty key = keep stored key)
//	GET  …/providers/presets  vendor presets for the dialog
//	POST …/providers/test     test one provider (saved or unsaved)
//	POST …/providers/models   list the models of one provider
func (a *providersAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	switch {
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/providers/api"):
		a.list(w, r)
	case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/providers/api"):
		a.replace(w, r)
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/providers/presets"):
		writeJSON(w, http.StatusOK, map[string]any{"presets": localPresets(bundle.Translator(r)), "extra_keys": provider.ExtraKeys(), "tasks": provider.Tasks(), "file": fileState(r)})
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/providers/test"):
		a.test(w, r)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/providers/models"):
		a.models(w, r)
	default:
		http.Error(w, bundle.Translator(r)("Not found."), http.StatusNotFound)
	}
}

// providerResponse is the JSON shape sent to the client: never the key,
// only whether one is set.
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
	// Source is "file" for read-only providers of the project file.
	Source string `json:"source,omitempty"`
	// Problem tells why a provider is not used.
	Problem string `json:"problem,omitempty"`
}

// fileState describes the providers file for the hint on the page.
func fileState(r *http.Request) map[string]any {
	path := providersFilePath()
	state := map[string]any{"path": defaultProvidersFile, "found": providersFileVersion(path) != ""}
	if _, err := loadProvidersFile(path); err != nil {
		state["error"] = bundle.Translator(r)(failureLabel(r.Context(), err, providerFailed))
	}
	return state
}

// providerList is the stored providers (they keep their order) followed
// by those of the project file.
func providerList(stored []provider.Config, fromFile []fileProvider) []providerResponse {
	names := map[string]bool{}
	for _, item := range fromFile {
		names[item.Name] = true
	}
	list := make([]providerResponse, 0, len(stored)+len(fromFile))
	for _, item := range stored {
		entry := toResponse(item)
		if provider.AwaitingOpenAIKey(item) {
			entry.Problem = "OpenAI API key is missing"
		}
		if names[item.Name] {
			entry.Problem = "replaced by the provider of the same name in the project file"
		}
		list = append(list, entry)
	}
	for _, item := range fromFile {
		entry := toResponse(item.Config)
		entry.Source, entry.Problem = "file", item.Problem
		list = append(list, entry)
	}
	return list
}

// localizeProblems translates why providers are not used. Problems of
// the project file may quote its content, so they stay general.
func localizeProblems(translate func(string) string, entries []providerResponse) {
	for i := range entries {
		switch {
		case entries[i].Problem == "":
		case entries[i].Source == "file":
			entries[i].Problem = translate(providerFailed)
		default:
			entries[i].Problem = translate(entries[i].Problem)
		}
	}
}

// localPresets returns the presets in the language of the reader.
func localPresets(translate func(string) string) []providerPreset {
	out := slices.Clone(providerPresets)
	for i := range out {
		out[i].Label = translate(out[i].Label)
		if out[i].Note != "" {
			out[i].Note = translate(out[i].Note)
		}
	}
	return out
}

func toResponse(c provider.Config) providerResponse {
	return providerResponse{
		Name: c.Name, Kind: c.Kind, BaseURL: c.BaseURL, Model: c.Model, Tasks: c.Tasks, Extra: c.Extra,
		Disabled: c.Disabled, Priority: c.Priority, HasAPIKey: strings.TrimSpace(c.APIKey) != "",
	}
}

func (a *providersAPI) load(ctx context.Context) (*provider.StoreConfig, providerStore, error) {
	store, err := a.bundle.Store()
	if err != nil {
		return nil, nil, err
	}
	cfg, err := store.Load(ctx)
	if err != nil {
		return nil, nil, err
	}
	return cfg, store, nil
}

func providerStorageError(w http.ResponseWriter, r *http.Request, err error) {
	t := bundle.Translator(r)
	switch {
	case errors.Is(err, secret.ErrKey):
		http.Error(w, t("Set TONKAGO_AI_SECRET_KEY on the server before storing API keys."), http.StatusServiceUnavailable)
	case errors.Is(err, secret.ErrOpen):
		http.Error(w, t("Cannot unlock provider credentials. Check the original server key."), http.StatusServiceUnavailable)
	default:
		http.Error(w, t("Internal error."), http.StatusInternalServerError)
	}
}

func (a *providersAPI) list(w http.ResponseWriter, r *http.Request) {
	cfg, _, err := a.load(r.Context())
	if err != nil {
		providerStorageError(w, r, err)
		return
	}
	fromFile, _ := loadProvidersFile(providersFilePath()) // error: fileState
	entries := providerList(cfg.Providers, fromFile)
	localizeProblems(bundle.Translator(r), entries)
	writeJSON(w, http.StatusOK, entries)
}

// providerInput is one provider as the dialog sends it. An empty
// api_key keeps the stored key of the provider named previous_name (or
// name); clear_api_key removes it.
type providerInput struct {
	provider.Config
	PreviousName string `json:"previous_name,omitempty"`
	ClearAPIKey  bool   `json:"clear_api_key,omitempty"`
}

var errKeyForNewEndpoint = errors.New("address or login changed; please enter the API key again")

// sameEndpoint reports whether two configurations send the key to the
// same place in the same way. Other settings (model, limits) may differ.
func sameEndpoint(a, b provider.Config) bool {
	if a.Kind != b.Kind || strings.TrimRight(strings.TrimSpace(a.BaseURL), "/") != strings.TrimRight(strings.TrimSpace(b.BaseURL), "/") {
		return false
	}
	for _, key := range []string{provider.ExtraAuthHeader, provider.ExtraAuthPrefix, provider.ExtraHeaders, provider.ExtraQuery,
		provider.ExtraChatPath, provider.ExtraModelsPath} {
		if strings.TrimSpace(a.Extra[key]) != strings.TrimSpace(b.Extra[key]) {
			return false
		}
	}
	return true
}

// resolveInput fills the stored key into an input that left it empty.
// The key only goes to the address it was entered for: nobody can read
// it by pointing the provider at another server.
func resolveInput(stored []provider.Config, in providerInput) (provider.Config, error) {
	cfg := in.Config
	cfg.Name = strings.TrimSpace(cfg.Name)
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	if in.ClearAPIKey {
		cfg.APIKey = ""
		return cfg, nil
	}
	if cfg.APIKey == "" {
		lookup := textutil.FirstNonEmpty(in.PreviousName, cfg.Name)
		for _, s := range stored {
			if s.Name == lookup {
				if s.APIKey != "" && !sameEndpoint(cfg, s) {
					return cfg, errKeyForNewEndpoint
				}
				cfg.APIKey = s.APIKey
				break
			}
		}
	}
	for key, value := range cfg.Extra {
		if strings.TrimSpace(value) == "" {
			delete(cfg.Extra, key)
		}
	}
	return cfg, nil
}

func (a *providersAPI) replace(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Providers []providerInput `json:"providers"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, bundle.Translator(r)("Invalid JSON."), http.StatusBadRequest)
		return
	}
	current, store, err := a.load(r.Context())
	if err != nil {
		providerStorageError(w, r, err)
		return
	}
	fromFile, _ := loadProvidersFile(providersFilePath())
	providers := make([]provider.Config, 0, len(req.Providers))
	for _, in := range req.Providers {
		cfg, err := resolveInput(current.Providers, in)
		if err != nil {
			http.Error(w, bundle.Translator(r)(failureLabel(r.Context(), err, providerFailed)), http.StatusBadRequest)
			return
		}
		inFile := slices.ContainsFunc(fromFile, func(p fileProvider) bool { return p.Name == cfg.Name })
		known := slices.ContainsFunc(current.Providers, func(p provider.Config) bool { return p.Name == cfg.Name })
		if inFile && !known {
			http.Error(w, i18n.Format(bundle.Translator(r)("{name}: Name already used in the project file."), map[string]any{"name": cfg.Name}), http.StatusBadRequest)
			return
		}
		if err := provider.Validate(cfg); err != nil {
			http.Error(w, bundle.Translator(r)(failureLabel(r.Context(), err, providerFailed)), http.StatusBadRequest)
			return
		}
		providers = append(providers, cfg)
	}
	if _, err := provider.NewRegistry(providers); err != nil {
		http.Error(w, bundle.Translator(r)(failureLabel(r.Context(), err, providerFailed)), http.StatusBadRequest)
		return
	}
	cfg := &provider.StoreConfig{Providers: providers}
	if err := store.Save(r.Context(), cfg); err != nil {
		providerStorageError(w, r, err)
		return
	}
	// The next AI call reads the new configuration.
	a.bundle.resetRegistry()
	entries := providerList(cfg.Providers, fromFile)
	localizeProblems(bundle.Translator(r), entries)
	writeJSON(w, http.StatusOK, entries)
}

type testResponse struct {
	OK      bool     `json:"ok"`
	Message string   `json:"message,omitempty"`
	Models  []string `json:"models,omitempty"`
}

// targetConfig reads the provider of a test/models request: either a
// saved one by name or an unsaved dialog state (key from the store when
// left empty).
func (a *providersAPI) targetConfig(w http.ResponseWriter, r *http.Request) (provider.Config, bool) {
	var req struct {
		Name     string         `json:"name"`
		Provider *providerInput `json:"provider"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, bundle.Translator(r)("Invalid JSON."), http.StatusBadRequest)
		return provider.Config{}, false
	}
	cfg, _, err := a.load(r.Context())
	if err != nil {
		providerStorageError(w, r, err)
		return provider.Config{}, false
	}
	if req.Provider != nil {
		target, err := resolveInput(cfg.Providers, *req.Provider)
		if err != nil {
			writeJSON(w, http.StatusOK, testResponse{OK: false, Message: bundle.Translator(r)(failureLabel(r.Context(), err, providerFailed))})
			return provider.Config{}, false
		}
		if target.Name == "" {
			target.Name = "test"
		}
		if err := provider.Validate(target); err != nil {
			writeJSON(w, http.StatusOK, testResponse{OK: false, Message: bundle.Translator(r)(failureLabel(r.Context(), err, providerFailed))})
			return provider.Config{}, false
		}
		return target, true
	}
	fromFile, _ := loadProvidersFile(providersFilePath())
	for _, p := range fromFile {
		if p.Name == req.Name && p.Problem != "" {
			writeJSON(w, http.StatusOK, testResponse{OK: false, Message: bundle.Translator(r)(providerFailed)})
			return provider.Config{}, false
		}
	}
	for _, p := range mergeProviders(fromFile, cfg.Providers) {
		if p.Name == req.Name {
			return p, true
		}
	}
	writeJSON(w, http.StatusNotFound, testResponse{OK: false, Message: bundle.Translator(r)("Provider not found.")})
	return provider.Config{}, false
}

// test sends a minimal prompt to the provider.
func (a *providersAPI) test(w http.ResponseWriter, r *http.Request) {
	target, ok := a.targetConfig(w, r)
	if !ok {
		return
	}
	_, err := provider.NewHTTPClient(0).Complete(r.Context(), target, provider.Complete{
		System: "You are a connection test.", Prompt: "Reply with exactly: OK", MaxTokens: 300,
	})
	if err != nil {
		writeJSON(w, http.StatusOK, testResponse{OK: false, Message: bundle.Translator(r)(failureLabel(r.Context(), err, providerFailed))})
		return
	}
	writeJSON(w, http.StatusOK, testResponse{OK: true, Message: bundle.Translator(r)("Connection successful.")})
}

// models lists the models the provider offers (for the model picker).
func (a *providersAPI) models(w http.ResponseWriter, r *http.Request) {
	target, ok := a.targetConfig(w, r)
	if !ok {
		return
	}
	models, err := provider.NewHTTPClient(0).ListModels(r.Context(), target)
	if err != nil {
		writeJSON(w, http.StatusOK, testResponse{OK: false, Message: bundle.Translator(r)(failureLabel(r.Context(), err, providerFailed))})
		return
	}
	if target.APIKey != "" {
		models = slices.DeleteFunc(models, func(model string) bool { return strings.Contains(model, target.APIKey) })
	}
	writeJSON(w, http.StatusOK, testResponse{OK: true, Models: models, Message: ""})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// providerPreset fills the provider dialog for a known vendor. Every
// OpenAI-compatible service works with kind "openai" and the right
// base URL; the model is only an example (use "Load models").
type providerPreset struct {
	Key     string            `json:"key"`
	Label   string            `json:"label"`
	Kind    string            `json:"kind"`
	BaseURL string            `json:"base_url,omitempty"`
	Model   string            `json:"model,omitempty"`
	Extra   map[string]string `json:"extra,omitempty"`
	KeyHint string            `json:"key_hint,omitempty"`
	Local   bool              `json:"local,omitempty"`
	Note    string            `json:"note,omitempty"`
	Tasks   []string          `json:"tasks,omitempty"`
}

var providerPresets = []providerPreset{
	{Key: "openai", Label: "OpenAI", Kind: "openai", Model: "gpt-4o-mini", KeyHint: "sk-…"},
	{Key: "anthropic", Label: "Anthropic (Claude)", Kind: "anthropic", Model: "claude-sonnet-4-5", KeyHint: "sk-ant-…"},
	{Key: "gemini", Label: "Google Gemini", Kind: "openai", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", Model: "gemini-2.5-flash", KeyHint: "AIza…"},
	{Key: "azure", Label: "Azure OpenAI", Kind: "openai", BaseURL: "https://RESOURCE.openai.azure.com/openai/v1", Model: "deployment-name",
		Extra: map[string]string{provider.ExtraAuthHeader: "api-key"}, Note: "Replace RESOURCE with the name of the Azure resource; enter the deployment name as the model."},
	{Key: "mistral", Label: "Mistral AI", Kind: "openai", BaseURL: "https://api.mistral.ai/v1", Model: "mistral-large-latest"},
	{Key: "groq", Label: "Groq", Kind: "openai", BaseURL: "https://api.groq.com/openai/v1", Model: "llama-3.3-70b-versatile", KeyHint: "gsk_…"},
	{Key: "openrouter", Label: "OpenRouter (many models)", Kind: "openai", BaseURL: "https://openrouter.ai/api/v1", Model: "openai/gpt-4o-mini", KeyHint: "sk-or-…"},
	{Key: "deepseek", Label: "DeepSeek", Kind: "openai", BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat"},
	{Key: "xai", Label: "xAI (Grok)", Kind: "openai", BaseURL: "https://api.x.ai/v1", Model: "grok-3-mini"},
	{Key: "together", Label: "Together AI", Kind: "openai", BaseURL: "https://api.together.xyz/v1", Model: "meta-llama/Llama-3.3-70B-Instruct-Turbo"},
	{Key: "fireworks", Label: "Fireworks AI", Kind: "openai", BaseURL: "https://api.fireworks.ai/inference/v1", Model: "accounts/fireworks/models/llama-v3p3-70b-instruct"},
	{Key: "perplexity", Label: "Perplexity", Kind: "openai", BaseURL: "https://api.perplexity.ai", Model: "sonar",
		Extra: map[string]string{provider.ExtraChatPath: "/chat/completions", provider.ExtraModelsPath: "/models"}},
	{Key: "cohere", Label: "Cohere", Kind: "openai", BaseURL: "https://api.cohere.ai/compatibility/v1", Model: "command-r-plus"},
	{Key: "huggingface", Label: "Hugging Face Inference", Kind: "openai", BaseURL: "https://router.huggingface.co/v1", Model: "meta-llama/Llama-3.3-70B-Instruct", KeyHint: "hf_…"},
	{Key: "ollama", Label: "Ollama (local)", Kind: "ollama", BaseURL: "http://127.0.0.1:11434", Model: "llama3.2", Local: true,
		Note: "If TonkaGo runs in Docker, the host is usually reachable at http://host.docker.internal:11434."},
	{Key: "lmstudio", Label: "LM Studio (local)", Kind: "openai", BaseURL: "http://127.0.0.1:1234/v1", Model: "local-model", Local: true},
	{Key: "vllm", Label: "vLLM / LocalAI / colibri (local)", Kind: "openai", BaseURL: "http://127.0.0.1:8000/v1", Model: "", Local: true},
	{Key: "custom", Label: "Own OpenAI-compatible server", Kind: "openai", BaseURL: "https://", Model: "",
		Note: "Adjust path, auth header, query and additional headers under “Advanced”."},
	// Image editing (task "image", used by the studio image editor).
	{Key: "openai-image", Label: "Images: OpenAI (gpt-image-1)", Kind: "openai", Model: "gpt-image-1", KeyHint: "sk-…",
		Tasks: []string{provider.TaskImage}, Extra: map[string]string{provider.ExtraImageAPI: "openai"},
		Note: "Edits images from text, with a mask for marked areas."},
	{Key: "gemini-image", Label: "Images: Google Gemini Image", Kind: "openai", BaseURL: "https://generativelanguage.googleapis.com/v1beta",
		Model: "gemini-2.5-flash-image", KeyHint: "AIza…", Tasks: []string{provider.TaskImage},
		Extra: map[string]string{provider.ExtraImageAPI: "gemini"},
		Note:  "Native Gemini API; the marked area is shown to the model in color. Google offers image models only with billing enabled (no free quota)."},
	{Key: "openrouter-image", Label: "Images: OpenRouter (image models)", Kind: "openai", BaseURL: "https://openrouter.ai/api/v1",
		Model: "google/gemini-2.5-flash-image", KeyHint: "sk-or-…", Tasks: []string{provider.TaskImage},
		Extra: map[string]string{provider.ExtraImageAPI: "chat"}},
	{Key: "local-image", Label: "Images: own server (LocalAI and others)", Kind: "openai", BaseURL: "http://127.0.0.1:8080/v1",
		Tasks: []string{provider.TaskImage}, Extra: map[string]string{provider.ExtraImageAPI: "openai"}, Local: true,
		Note: "Server with OpenAI-compatible /images/edits."},
}

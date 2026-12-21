package tonkagoai

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"regexp"
	"strings"

	"github.com/TonkaGo/TonkaGoAI/internal/textutil"
	"github.com/TonkaGo/TonkaGoAI/provider"
)

// Providers can also come from a file of the project, so developers can
// ship them with the code. They are read-only in the studio. Keys never
// belong into the file: api_key_env names an environment variable.
const (
	providersFileEnv     = "TONKAGO_AI_PROVIDERS_FILE"
	defaultProvidersFile = "config/ai/providers.json"
	// formerProvidersFile is read when the default one does not exist.
	formerProvidersFile = "config/ai-providers.json"
	maxProvidersFile    = 1 << 20
)

func providersFilePath() string {
	if path := strings.TrimSpace(os.Getenv(providersFileEnv)); path != "" {
		return path
	}
	if _, err := os.Stat(defaultProvidersFile); errors.Is(err, fs.ErrNotExist) {
		if _, err := os.Stat(formerProvidersFile); err == nil {
			return formerProvidersFile
		}
	}
	return defaultProvidersFile
}

// fileEntry is one provider as written in the file.
type fileEntry struct {
	Name      string            `json:"name"`
	Preset    string            `json:"preset"`
	Kind      string            `json:"kind"`
	BaseURL   string            `json:"base_url"`
	APIKeyEnv string            `json:"api_key_env"`
	Model     string            `json:"model"`
	Tasks     []string          `json:"tasks"`
	Extra     map[string]string `json:"extra"`
	Disabled  bool              `json:"disabled"`
	Priority  int               `json:"priority"`
	// APIKey only exists to reject it with a clear message.
	APIKey string `json:"api_key"`
}

// fileProvider is a provider of the file; with a Problem it is listed in
// the studio but not used.
type fileProvider struct {
	provider.Config
	Problem string
}

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// loadProvidersFile reads the project file. A missing file means no
// providers; a broken entry only disables itself.
func loadProvidersFile(path string) ([]fileProvider, error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	defer func() { _ = file.Close() }()
	raw, err := io.ReadAll(io.LimitReader(file, maxProvidersFile+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(raw) > maxProvidersFile {
		return nil, fmt.Errorf("%s: Datei ist zu gross", path)
	}
	var content struct {
		Providers []fileEntry `json:"providers"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&content); err != nil {
		return nil, fmt.Errorf("%s: ungültiges JSON: %w", path, err)
	}
	seen := map[string]bool{}
	providers := make([]fileProvider, 0, len(content.Providers))
	for i, entry := range content.Providers {
		item := fileProvider{}
		var problem error
		item.Config, problem = entry.config()
		if item.Name == "" {
			item.Name = fmt.Sprintf("Eintrag %d", i+1)
			problem = errors.New("name fehlt")
		}
		if seen[item.Name] {
			problem = errors.New("Name kommt in der Datei doppelt vor")
		}
		seen[item.Name] = true
		if problem != nil {
			item.Problem = problem.Error()
		}
		providers = append(providers, item)
	}
	return providers, nil
}

// config resolves preset and key of an entry. The result is filled as
// far as possible even with an error, for the list in the studio.
func (e fileEntry) config() (provider.Config, error) {
	cfg := provider.Config{
		Name: strings.TrimSpace(e.Name), Kind: e.Kind, BaseURL: strings.TrimSpace(e.BaseURL), Model: e.Model,
		Tasks: e.Tasks, Extra: maps.Clone(e.Extra), Disabled: e.Disabled, Priority: e.Priority,
	}
	if e.Preset != "" {
		found := false
		for _, preset := range providerPresets {
			if preset.Key != e.Preset {
				continue
			}
			found = true
			cfg.Kind = textutil.FirstNonEmpty(cfg.Kind, preset.Kind)
			cfg.BaseURL = textutil.FirstNonEmpty(cfg.BaseURL, preset.BaseURL)
			cfg.Model = textutil.FirstNonEmpty(cfg.Model, preset.Model)
			if cfg.Tasks == nil {
				cfg.Tasks = preset.Tasks
			}
			extra := maps.Clone(preset.Extra)
			if extra == nil {
				extra = map[string]string{}
			}
			maps.Copy(extra, cfg.Extra)
			cfg.Extra = extra
		}
		if !found {
			return cfg, fmt.Errorf("Vorlage %q unbekannt", e.Preset)
		}
	}
	if e.APIKey != "" {
		return cfg, errors.New("api_key gehört nicht in die Datei; api_key_env mit dem Namen einer Umgebungsvariable verwenden")
	}
	if e.APIKeyEnv != "" {
		if !envName.MatchString(e.APIKeyEnv) {
			return cfg, errors.New("api_key_env ist kein gültiger Variablenname")
		}
		if cfg.APIKey = strings.TrimSpace(os.Getenv(e.APIKeyEnv)); cfg.APIKey == "" {
			return cfg, fmt.Errorf("Umgebungsvariable %s ist nicht gesetzt", e.APIKeyEnv)
		}
	}
	return cfg, provider.Validate(cfg)
}

// mergeProviders puts the usable file providers before the stored ones;
// a stored provider with the same name is ignored.
func mergeProviders(file []fileProvider, stored []provider.Config) []provider.Config {
	names := map[string]bool{}
	merged := make([]provider.Config, 0, len(file)+len(stored))
	for _, item := range file {
		names[item.Name] = true
		if item.Problem != "" {
			slog.Warn("ai bundle: provider from file ignored", "provider", item.Name, "problem", item.Problem)
			continue
		}
		merged = append(merged, item.Config)
	}
	for _, item := range stored {
		if !names[item.Name] {
			merged = append(merged, item)
		}
	}
	return merged
}

// providersFileVersion changes when the file changes, so an edit works
// without a restart.
func providersFileVersion(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprint(info.ModTime().UnixNano(), info.Size())
}

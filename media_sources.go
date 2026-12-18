package tonkagoai

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"slices"
	"strings"
)

// The image and video libraries the page builder may search come from a
// file of the project, like the providers (providers_file.go). Keys never
// belong into the file: api_key_env names an environment variable.
const (
	mediaFileEnv     = "TONKAGO_AI_MEDIA_FILE"
	defaultMediaFile = "config/ai/media-sources.json"

	mediaImage = "image"
	mediaVideo = "video"
)

// mediaSource is one library of the list, in the order it is asked.
type mediaSource struct {
	Name  string
	Kind  string
	Types []string
	key   string
	// Problem tells why the source is not used.
	Problem string
}

func (s mediaSource) offers(media string) bool {
	return s.Problem == "" && slices.Contains(s.Types, media)
}

// defaultMediaSources work without a key.
func defaultMediaSources() []mediaSource {
	return []mediaSource{
		{Name: "Openverse", Kind: "openverse", Types: []string{mediaImage}},
		{Name: "Wikimedia Commons", Kind: "commons", Types: []string{mediaImage}},
	}
}

func mediaFilePath() string {
	return firstNonEmpty(strings.TrimSpace(os.Getenv(mediaFileEnv)), defaultMediaFile)
}

// mediaSources are the sources of the project file. Without a file, or
// with an unreadable one, the sources that need no key are used.
func mediaSources() []mediaSource {
	sources, err := loadMediaSources(mediaFilePath())
	if err != nil {
		slog.Error("ai bundle: media sources file ignored", "error", err)
		return defaultMediaSources()
	}
	if sources == nil {
		return defaultMediaSources()
	}
	for _, source := range sources {
		if source.Problem != "" {
			slog.Warn("ai bundle: media source ignored", "source", source.Name, "problem", source.Problem)
		}
	}
	return sources
}

// loadMediaSources reads the file; nil means there is none. A broken entry
// only disables itself.
func loadMediaSources(path string) ([]mediaSource, error) {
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
		Sources []mediaEntry `json:"sources"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&content); err != nil {
		return nil, fmt.Errorf("%s: ungültiges JSON: %w", path, err)
	}
	seen := map[string]bool{}
	sources := make([]mediaSource, 0, len(content.Sources))
	for i, entry := range content.Sources {
		if entry.Disabled {
			continue
		}
		source, problem := entry.source()
		if source.Name == "" {
			source.Name = fmt.Sprintf("Eintrag %d", i+1)
			problem = errors.New("name fehlt")
		}
		if seen[source.Name] {
			problem = errors.New("Name kommt in der Datei doppelt vor")
		}
		seen[source.Name] = true
		if problem != nil {
			source.Problem = problem.Error()
		}
		sources = append(sources, source)
	}
	return sources, nil
}

// mediaEntry is one source as written in the file.
type mediaEntry struct {
	Name      string   `json:"name"`
	Kind      string   `json:"kind"`
	APIKeyEnv string   `json:"api_key_env"`
	Types     []string `json:"types"`
	Disabled  bool     `json:"disabled"`
	// APIKey only exists to reject it with a clear message.
	APIKey string `json:"api_key"`
}

func (e mediaEntry) source() (mediaSource, error) {
	source := mediaSource{Name: strings.TrimSpace(e.Name), Kind: e.Kind, Types: e.Types}
	if e.APIKey != "" {
		return source, errors.New("api_key gehört nicht in die Datei; api_key_env mit dem Namen einer Umgebungsvariable verwenden")
	}
	if e.Kind == "unsplash" {
		return source, errors.New("Unsplash erlaubt über die API nur verlinkte Bilder, keine gespeicherten Assets")
	}
	library, ok := mediaLibraries[e.Kind]
	if !ok {
		return source, fmt.Errorf("kind %q unbekannt", e.Kind)
	}
	if len(source.Types) == 0 {
		source.Types = library.types
	}
	for _, media := range source.Types {
		if !slices.Contains(library.types, media) {
			return source, fmt.Errorf("types: %q bietet diese Quelle nicht", media)
		}
	}
	if !library.needsKey {
		return source, nil
	}
	if !envName.MatchString(e.APIKeyEnv) {
		return source, errors.New("api_key_env fehlt oder ist kein gültiger Variablenname")
	}
	if source.key = strings.TrimSpace(os.Getenv(e.APIKeyEnv)); source.key == "" {
		return source, fmt.Errorf("Umgebungsvariable %s ist nicht gesetzt", e.APIKeyEnv)
	}
	return source, nil
}

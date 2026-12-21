package tonkagoai

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/TonkaGo/TonkaGoAI/internal/textutil"
)

// The image and video libraries the page builder may search come from a
// file of the project, like the providers (providers_file.go). Their
// addresses are only there, not in this code. Keys never belong into the
// file: api_key_env names an environment variable.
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
	URL   string
	Types []string
	key   string
	// The rest describes a library of the kind "json".
	AuthHeader string
	AuthPrefix string
	License    string
	Results    string
	Fields     mediaFields
	// Problem tells why the source is not used.
	Problem string
}

func (s mediaSource) offers(media string) bool {
	return s.Problem == "" && slices.Contains(s.Types, media)
}

func mediaFilePath() string {
	return textutil.FirstNonEmpty(strings.TrimSpace(os.Getenv(mediaFileEnv)), defaultMediaFile)
}

// mediaSources are the sources of the project file. A file that cannot be
// read shows up as a source with a problem.
func mediaSources() []mediaSource {
	path := mediaFilePath()
	sources, err := loadMediaSources(path)
	if err != nil {
		slog.Error("ai bundle: media sources file ignored", "error", err)
		return []mediaSource{{Name: "Quellen", Problem: providerFailed}}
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
	Name       string      `json:"name"`
	Kind       string      `json:"kind"`
	URL        string      `json:"url"`
	APIKeyEnv  string      `json:"api_key_env"`
	Types      []string    `json:"types"`
	Disabled   bool        `json:"disabled"`
	AuthHeader string      `json:"auth_header"`
	AuthPrefix string      `json:"auth_prefix"`
	License    string      `json:"license"`
	Results    string      `json:"results"`
	Fields     mediaFields `json:"fields"`
	// APIKey only exists to reject it with a clear message.
	APIKey string `json:"api_key"`
}

// mediaFields are the paths in a hit of a "json" library, e.g. "user.name"
// or "files.0.link".
type mediaFields struct {
	URL      string `json:"url"`
	Title    string `json:"title"`
	Creator  string `json:"creator"`
	Page     string `json:"page"`
	Width    string `json:"width"`
	Height   string `json:"height"`
	Duration string `json:"duration"`
}

var headerName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*$`)

func (e mediaEntry) source() (mediaSource, error) {
	source := mediaSource{
		Name: strings.TrimSpace(e.Name), Kind: e.Kind, URL: strings.TrimSpace(e.URL), Types: e.Types,
		AuthHeader: orDefault(e.AuthHeader, "Authorization"), AuthPrefix: e.AuthPrefix,
		License: strings.TrimSpace(e.License), Results: e.Results, Fields: e.Fields,
	}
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
	if err := checkMediaURL(source.URL); err != nil {
		return source, err
	}
	if len(source.Types) == 0 {
		source.Types = library.types
		if e.Kind == "json" {
			source.Types = []string{mediaImage}
		}
	}
	for _, media := range source.Types {
		if !slices.Contains(library.types, media) {
			return source, fmt.Errorf("types: %q bietet diese Quelle nicht", media)
		}
	}
	if e.Kind == "json" {
		switch {
		case !strings.Contains(source.URL, "{query}"):
			return source, errors.New("url braucht den Platzhalter {query}")
		case source.Fields.URL == "":
			return source, errors.New("fields.url fehlt (Pfad zur Datei in einem Treffer)")
		case source.License == "":
			return source, errors.New("license fehlt (Name der Lizenz, unter der alle Treffer stehen)")
		case len(source.Types) != 1:
			return source, errors.New("types: nur ein Wert pro Eintrag; für Bilder und Videos zwei Einträge anlegen")
		case !headerName.MatchString(source.AuthHeader):
			return source, errors.New("auth_header ist kein gültiger Name")
		}
	}
	if !library.needsKey && e.APIKeyEnv == "" {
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

// checkMediaURL wants https, so that a key is never readable on the way.
// http is only for this machine, which the import itself refuses anyway.
func checkMediaURL(address string) error {
	if address == "" {
		return errors.New("url fehlt")
	}
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || parsed.User != nil || strings.ContainsAny(parsed.Host, "{}") {
		return errors.New("url ist ungültig")
	}
	if ip := net.ParseIP(parsed.Hostname()); parsed.Scheme != "https" && (parsed.Scheme != "http" || ip == nil || !ip.IsLoopback()) {
		return errors.New("url muss mit https:// beginnen")
	}
	return nil
}

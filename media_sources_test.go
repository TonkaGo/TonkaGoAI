package tonkagoai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tonkago/tonkago/bundle"
	"github.com/tonkago/tonkago/bundle/bundletest"
)

func writeMediaFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "media-sources.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(mediaFileEnv, path)
	return path
}

func TestMediaSourcesFile(t *testing.T) {
	t.Setenv("TEST_PEXELS_KEY", " secret ")
	path := writeMediaFile(t, `{"sources": [
		{"name": "Pexels", "kind": "pexels", "api_key_env": "TEST_PEXELS_KEY"},
		{"name": "Aus", "kind": "openverse", "disabled": true},
		{"name": "Openverse", "kind": "openverse"},
		{"name": "Ohne Variable", "kind": "pixabay", "api_key_env": "TEST_MISSING_KEY"},
		{"name": "Klartext", "kind": "pexels", "api_key": "plain"},
		{"name": "Unsplash", "kind": "unsplash", "api_key_env": "TEST_PEXELS_KEY"},
		{"name": "Splitshire", "kind": "splitshire"},
		{"name": "Filme", "kind": "openverse", "types": ["video"]},
		{"name": "Openverse", "kind": "openverse"},
		{"kind": "openverse"}
	]}`)
	sources, err := loadMediaSources(path)
	if err != nil || len(sources) != 9 {
		t.Fatalf("sources = %+v, %v", sources, err)
	}
	if !sources[0].offers(mediaVideo) || sources[0].key != "secret" || !sources[1].offers(mediaImage) || sources[1].offers(mediaVideo) {
		t.Errorf("sources = %+v", sources[:2])
	}
	for i, want := range map[int]string{2: "TEST_MISSING_KEY", 3: "api_key_env", 4: "nur verlinkte", 5: "unbekannt", 6: "video", 7: "doppelt", 8: "name fehlt"} {
		if !strings.Contains(sources[i].Problem, want) || sources[i].offers(mediaImage) {
			t.Errorf("entry %d: problem = %q, want %q", i, sources[i].Problem, want)
		}
	}
	for _, content := range []string{`{`, `{"sources": [{"name": "x", "kid": "typo"}]}`} {
		path := writeMediaFile(t, content)
		if _, err := loadMediaSources(path); err == nil || len(mediaSources()) != 2 {
			t.Errorf("%s: %v", content, err)
		}
	}
	t.Setenv(mediaFileEnv, filepath.Join(t.TempDir(), "missing.json"))
	if len(mediaSources()) != 2 {
		t.Error("no default sources")
	}
	// The shipped example must stay valid.
	sources, err = loadMediaSources("docs/media-sources.example.json")
	if err != nil || len(sources) == 0 {
		t.Fatalf("example = %v, %v", sources, err)
	}
	for _, source := range sources {
		if source.Problem != "" && !strings.HasPrefix(source.Problem, "Umgebungsvariable") {
			t.Errorf("example %s: %s", source.Name, source.Problem)
		}
	}
}

// videoHost also takes videos.
type videoHost struct {
	importHost
	videos []bundle.VideoImport
	sizes  []int
}

func (h *videoHost) ImportVideo(_ context.Context, _ bundle.Access, video bundle.VideoImport) (*bundle.Asset, error) {
	data, err := io.ReadAll(video.Content)
	if err != nil {
		return nil, err
	}
	h.videos, h.sizes = append(h.videos, video), append(h.sizes, len(data))
	return &bundle.Asset{ID: int64(200 + len(h.videos)), Path: video.Folder + "/" + video.Filename + ".mp4"}, nil
}

const testMP4 = "\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom video"

// mediaServer plays all libraries; calls counts the requests per path.
func mediaServer(t *testing.T, calls map[string]int, limited *bool) *httptest.Server {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls[r.URL.Path]++
		send := func(value any) { _ = json.NewEncoder(w).Encode(value) }
		if strings.HasPrefix(r.URL.Path, "/pexels") && r.Header.Get("Authorization") != "pexels-key" ||
			strings.HasPrefix(r.URL.Path, "/pixabay") && r.URL.Query().Get("key") != "pixabay-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/pexels/search":
			if *limited {
				w.Header().Set("Retry-After", "7200")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			send(map[string]any{"photos": []any{map[string]any{"width": 9000, "height": 6000, "url": "https://pexels.example/1", "photographer": "Ada", "alt": "Coffee",
				"src": map[string]any{"large2x": server.URL + "/photo"}}}})
		case "/pexels/videos/search":
			file := func(name string, width, height int, kind string) map[string]any {
				return map[string]any{"link": server.URL + "/" + name, "file_type": kind, "width": width, "height": height}
			}
			send(map[string]any{"videos": []any{
				map[string]any{"url": "https://pexels.example/long", "duration": 600, "video_files": []any{file("long", 1920, 1080, "video/mp4")}},
				map[string]any{"url": "https://pexels.example/html", "duration": 10, "video_files": []any{file("html", 1920, 1080, "video/mp4")}},
				map[string]any{"url": "https://pexels.example/v", "duration": 10, "user": map[string]any{"name": "Bea"}, "video_files": []any{
					file("sd", 640, 360, "video/mp4"), file("hd", 1920, 1080, "video/mp4"), file("uhd", 3840, 2160, "video/mp4"), file("hls", 0, 0, "video/hls")}},
			}})
		case "/pixabay/":
			send(map[string]any{"hits": []any{map[string]any{"pageURL": "https://pixabay.example/1", "tags": "coffee, cup", "user": "Cem",
				"largeImageURL": server.URL + "/photo2", "imageWidth": 4000, "imageHeight": 3000}}})
		case "/pixabay/videos/":
			send(map[string]any{"hits": []any{map[string]any{"pageURL": "https://pixabay.example/v", "tags": "coffee", "user": "Cem", "duration": 12, "videos": map[string]any{
				"large":  map[string]any{"url": "", "width": 0, "height": 0, "size": 0},
				"medium": map[string]any{"url": server.URL + "/big", "width": 1920, "height": 1080, "size": 200 << 20},
				"small":  map[string]any{"url": server.URL + "/small", "width": 1280, "height": 720, "size": 1000}}}}})
		case "/commons":
			info := func(index int, license string) map[string]any {
				name := fmt.Sprint("c", index)
				return map[string]any{"index": index, "imageinfo": []any{map[string]any{"url": server.URL + "/" + name + "-original", "thumburl": server.URL + "/" + name, "width": 3000, "height": 2000,
					"descriptionurl": "https://commons.example/" + name, "extmetadata": map[string]any{"LicenseShortName": map[string]any{"value": license}, "Artist": map[string]any{"value": "<a>Dora</a>"}}}}}
			}
			send(map[string]any{"query": map[string]any{"pages": map[string]any{"9": info(1, "GFDL"), "5": info(3, "CC0"), "7": info(2, "CC BY-SA 4.0")}}})
		case "/search":
			w.WriteHeader(http.StatusInternalServerError)
		case "/html":
			_, _ = w.Write([]byte("<html>login</html>"))
		case "/hd", "/sd", "/uhd", "/long", "/big", "/small":
			_, _ = w.Write([]byte(testMP4))
		default:
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n" + r.URL.Path))
		}
	}))
	t.Cleanup(server.Close)
	useServer(t, server)
	t.Setenv("TEST_PEXELS_KEY", "pexels-key")
	t.Setenv("TEST_PIXABAY_KEY", "pixabay-key")
	return server
}

const allSources = `{"sources": [
	{"name": "Pexels", "kind": "pexels", "api_key_env": "TEST_PEXELS_KEY"},
	{"name": "Pixabay", "kind": "pixabay", "api_key_env": "TEST_PIXABAY_KEY"}
]}`

// A library at its limit is skipped and left alone, equal searches are
// answered from the cache.
func TestMediaSearchLimitAndCache(t *testing.T) {
	calls, limited := map[string]int{}, true
	mediaServer(t, calls, &limited)
	writeMediaFile(t, allSources)
	host := &videoHost{}
	b := &aiBundle{host: host}
	load := func(query string) (importedImage, error) {
		return b.newImageImporter(bundletest.UserAccess(t, 1, true), pageBuilderRequest{}, "de").load(t.Context(), mediaImage, imageWish{Search: query})
	}
	for range 2 {
		image, err := load("Coffee")
		if err != nil || image.Credit != "Cem, Pixabay" {
			t.Fatalf("image = %+v, %v", image, err)
		}
	}
	if calls["/pexels/search"] != 1 || calls["/pixabay/"] != 1 {
		t.Errorf("calls = %v", calls)
	}
	if got := host.images[0]; got.Copyright != "Cem, Pixabay – https://pixabay.example/1" || got.SourceURL != "https://pixabay.example/1" {
		t.Errorf("import = %+v", got)
	}
	writeMediaFile(t, `{"sources": [{"name": "Pexels", "kind": "pexels", "api_key_env": "TEST_PEXELS_KEY"},
		{"name": "Pixabay", "kind": "pixabay", "api_key_env": "TEST_MISSING_KEY"}]}`)
	if _, err := load("tea"); err == nil || !strings.Contains(err.Error(), "Suchlimit von Pexels erreicht, wieder möglich in etwa 2 Stunden") || !strings.Contains(err.Error(), "TEST_MISSING_KEY") {
		t.Errorf("limit: %v", err)
	}
	// After the pause the library is asked again.
	for account := range b.media.paused {
		b.media.paused[account] = time.Now().Add(-time.Second)
	}
	limited = false
	if image, err := load("tea"); err != nil || image.Credit != "Ada, Pexels" {
		t.Errorf("after the pause: %+v, %v", image, err)
	}
	t.Setenv("TEST_PEXELS_KEY", "wrong")
	if _, err := load("milk"); err == nil || !strings.Contains(err.Error(), "Pexels lehnt den API-Key ab") || strings.Contains(err.Error(), "wrong") {
		t.Errorf("wrong key: %v", err)
	}
}

// Without a file: Openverse fails, Wikimedia Commons answers.
func TestMediaSearchCommons(t *testing.T) {
	limited := false
	server := mediaServer(t, map[string]int{}, &limited)
	t.Setenv(mediaFileEnv, filepath.Join(t.TempDir(), "missing.json"))
	hits, err := searchCommons(t.Context(), "", "coffee")
	if err != nil || len(hits) != 2 || hits[0].URL != server.URL+"/c2" || hits[0].credit() != "Dora, CC BY-SA 4.0" || !hits[1].Free {
		t.Fatalf("hits = %+v, %v", hits, err)
	}
	host := &videoHost{}
	importer := (&aiBundle{host: host}).newImageImporter(bundletest.UserAccess(t, 1, true), pageBuilderRequest{}, "de")
	if importer.offers(mediaVideo) || !importer.offers(mediaImage) {
		t.Error("videos offered without a source")
	}
	if image, err := importer.load(t.Context(), mediaImage, imageWish{Search: "coffee"}); err != nil || image.Credit != "Dora, CC BY-SA 4.0" {
		t.Fatalf("image = %+v, %v", image, err)
	}
}

// A key never follows a redirect.
func TestMediaKeyStaysWithTheLibrary(t *testing.T) {
	leaked := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked = true }))
	defer other.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusFound)
	}))
	defer server.Close()
	useServer(t, server)
	for kind, search := range map[string]mediaSearchFunc{"pexels": searchPexels, "pixabay": searchPixabay, "pixabay videos": searchPixabayVideos} {
		if _, err := search(t.Context(), "secret", "coffee"); err == nil || strings.Contains(err.Error(), "secret") || leaked {
			t.Errorf("%s: %v, leaked %v", kind, err, leaked)
		}
	}
}

func TestVideoSearchCreatesAsset(t *testing.T) {
	limited := false
	mediaServer(t, map[string]int{}, &limited)
	writeMediaFile(t, allSources)
	bricks := []pageBuilderBrick{
		{Key: "video", Fields: []pageBuilderField{{Name: "asset_id", Type: "asset"}, {Name: "poster_id", Type: "asset"}, {Name: "caption", Type: "input"}}},
		{Key: "hero", Fields: []pageBuilderField{{Name: "background", Type: "asset", AssetTypes: []string{"video"}}, {Name: "file", Type: "asset"}}},
	}
	catalog := pageBuilderCatalog(bricks, nil, true, true)
	if len(catalog["video"].Fields) != 2 || len(catalog["hero"].Fields) != 1 {
		t.Fatalf("catalog = %+v", catalog)
	}
	if prompt := pageBuilderPrompt(pageBuilderRequest{Prompt: "x"}, &aiDocument{}, catalog, nil, nil, 0); !strings.Contains(prompt, "Feld asset_id [video]") ||
		!strings.Contains(prompt, "VIDEOS: Felder") || strings.Contains(prompt, "BILDER:") {
		t.Errorf("prompt = %s", prompt)
	}
	answer, err := parsePageBuilderAnswer(`{"bricks":[
		{"type":"video","fields":{"asset_id":{"search":"coffee","alt":"Kaffee"},"caption":"Rösterei"}},
		{"type":"hero","fields":{"background":{"search":"coffee"}}},
		{"type":"hero","fields":{"background":{"search":"tea"}}},
		{"type":"video","fields":{"asset_id":"77"}}]}`)
	if err != nil {
		t.Fatal(err)
	}
	host := &videoHost{}
	importer := (&aiBundle{host: host}).newImageImporter(bundletest.UserAccess(t, 1, true), pageBuilderRequest{Prompt: "x"}, "de")
	importer.resolve(t.Context(), &answer, catalog, nil)
	built, _ := pageBuilderBuild(answer, catalog, nil, 0)
	notes := strings.Join(importer.notes, "\n")
	if len(built) != 2 || len(host.videos) != 2 || built[0].Data["asset_id"] != "201" || built[0].Data["caption"] != "Rösterei – Video: Bea, Pexels" || built[1].Data["background"] != "202" {
		t.Fatalf("built = %+v\n%s", built, notes)
	}
	// Full HD of the first usable hit; the next one comes from Pixabay, in
	// the size that fits the limit.
	first, second := host.videos[0], host.videos[1]
	if first.SourceURL != "https://pexels.example/v" || first.Folder != videoImportFolder || first.Title != "Kaffee" || host.sizes[0] != len(testMP4) ||
		second.SourceURL != "https://pixabay.example/v" {
		t.Errorf("videos = %+v", host.videos)
	}
	if !strings.Contains(notes, "höchstens 2 Videos") {
		t.Errorf("notes = %s", notes)
	}
}

// Against the real Wikimedia Commons: TONKAGO_AI_LIVE_IMAGES=1; with
// PEXELS_API_KEY or PIXABAY_API_KEY also there.
func TestMediaSearchLive(t *testing.T) {
	if os.Getenv("TONKAGO_AI_LIVE_IMAGES") == "" {
		t.Skip("TONKAGO_AI_LIVE_IMAGES not set")
	}
	sources, err := loadMediaSources("docs/media-sources.example.json")
	if err != nil {
		t.Fatal(err)
	}
	search := &mediaSearch{}
	for _, source := range sources {
		for _, media := range []string{mediaImage, mediaVideo} {
			if !source.offers(media) {
				continue
			}
			hits, err := search.find(t.Context(), source, media, "coffee roasting")
			t.Logf("%s %s: %d hits, %v", source.Name, media, len(hits), err)
			for _, hit := range hits[:min(3, len(hits))] {
				if media == mediaVideo {
					t.Logf("  %s | %dx%d", hit.copyright(), hit.Width, hit.Height)
					continue
				}
				data, err := downloadImage(t.Context(), hit.URL)
				t.Logf("  %s | %d bytes, %v", hit.copyright(), len(data), err)
			}
		}
	}
}

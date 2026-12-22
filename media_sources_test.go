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

	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/bundle/bundletest"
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
		{"name": "Pexels", "kind": "pexels", "url": "https://p.example/v1", "api_key_env": "TEST_PEXELS_KEY"},
		{"name": "Aus", "kind": "openverse", "disabled": true},
		{"name": "Openverse", "kind": "openverse", "url": "https://o.example/images/"},
		{"name": "Ohne Variable", "kind": "pixabay", "url": "https://p.example", "api_key_env": "TEST_MISSING_KEY"},
		{"name": "Klartext", "kind": "pexels", "url": "https://p.example", "api_key": "plain"},
		{"name": "Unsplash", "kind": "unsplash", "api_key_env": "TEST_PEXELS_KEY"},
		{"name": "Splitshire", "kind": "splitshire"},
		{"name": "Filme", "kind": "openverse", "url": "https://o.example", "types": ["video"]},
		{"name": "Openverse", "kind": "openverse", "url": "https://o.example"},
		{"kind": "openverse", "url": "https://o.example"},
		{"name": "Ohne URL", "kind": "commons"},
		{"name": "Unsicher", "kind": "pexels", "url": "http://p.example", "api_key_env": "TEST_PEXELS_KEY"},
		{"name": "J1", "kind": "json", "url": "https://j.example/s"},
		{"name": "J2", "kind": "json", "url": "https://{query}.example/s"},
		{"name": "J3", "kind": "json", "url": "https://j.example/s?q={query}", "license": "X"},
		{"name": "J4", "kind": "json", "url": "https://j.example/s?q={query}", "fields": {"url": "u"}},
		{"name": "J5", "kind": "json", "url": "https://j.example/s?q={query}", "fields": {"url": "u"}, "license": "X", "types": ["image", "video"]}
	]}`)
	sources, err := loadMediaSources(path)
	if err != nil || len(sources) != 16 {
		t.Fatalf("sources = %+v, %v", sources, err)
	}
	if !sources[0].offers(mediaVideo) || sources[0].key != "secret" || !sources[1].offers(mediaImage) || sources[1].offers(mediaVideo) {
		t.Errorf("sources = %+v", sources[:2])
	}
	for i, want := range map[int]string{
		2: "TEST_MISSING_KEY", 3: "api_key_env", 4: "only allows linked", 5: "unknown", 6: "video", 7: "twice", 8: "name is missing",
		9: "url is missing", 10: "https://", 11: "{query}", 12: "invalid", 13: "fields.url", 14: "license is missing", 15: "two entries",
	} {
		if !strings.Contains(sources[i].Problem, want) || sources[i].offers(mediaImage) {
			t.Errorf("entry %d: problem = %q, want %q", i, sources[i].Problem, want)
		}
	}
	for _, content := range []string{`{`, `{"sources": [{"name": "x", "kid": "typo"}]}`} {
		path := writeMediaFile(t, content)
		if sources := mediaSources(); len(sources) != 1 || sources[0].Problem == "" {
			t.Errorf("%s in %s: %+v", content, path, sources)
		}
	}
	t.Setenv(mediaFileEnv, filepath.Join(t.TempDir(), "missing.json"))
	if len(mediaSources()) != 0 {
		t.Error("sources without a file")
	}
	if _, err := (&imageImporter{search: &mediaSearch{}}).find(t.Context(), mediaImage, imageWish{Search: "x"}); err == nil || !strings.Contains(err.Error(), "no source for images configured") {
		t.Errorf("without sources: %v", err)
	}
	// The shipped example must stay valid.
	sources, err = loadMediaSources("docs/media-sources.example.json")
	if err != nil || len(sources) == 0 {
		t.Fatalf("example = %v, %v", sources, err)
	}
	for _, source := range sources {
		if source.Problem != "" && !strings.HasPrefix(source.Problem, "environment variable") {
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

// useSources writes a media file; $ stands for the test server.
func useSources(t *testing.T, server *httptest.Server, sources string) {
	t.Helper()
	writeMediaFile(t, `{"sources": [`+strings.ReplaceAll(sources, "$", server.URL)+`]}`)
}

const (
	pexelsSource  = `{"name": "Pexels", "kind": "pexels", "url": "$/pexels", "api_key_env": "TEST_PEXELS_KEY"}`
	pixabaySource = `{"name": "Pixabay", "kind": "pixabay", "url": "$/pixabay/", "api_key_env": "TEST_PIXABAY_KEY"}`
)

// A library at its limit is skipped and left alone, equal searches are
// answered from the cache.
func TestMediaSearchLimitAndCache(t *testing.T) {
	calls, limited := map[string]int{}, true
	server := mediaServer(t, calls, &limited)
	useSources(t, server, pexelsSource+","+pixabaySource)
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
	useSources(t, server, pexelsSource+","+strings.Replace(pixabaySource, "PIXABAY", "MISSING", 1))
	if _, err := load("tea"); err == nil || !strings.Contains(err.Error(), "search limit of Pexels reached, available again in about 2 hours") || !strings.Contains(err.Error(), "TEST_MISSING_KEY") {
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
	if _, err := load("milk"); err == nil || !strings.Contains(err.Error(), "Pexels rejects the API key") || strings.Contains(err.Error(), "wrong") {
		t.Errorf("wrong key: %v", err)
	}
}

// Openverse fails, Wikimedia Commons answers.
func TestMediaSearchCommons(t *testing.T) {
	limited := false
	server := mediaServer(t, map[string]int{}, &limited)
	commons := `{"name": "Commons", "kind": "commons", "url": "$/commons"}`
	useSources(t, server, `{"name": "Openverse", "kind": "openverse", "url": "$/search"},`+commons)
	hits, err := searchCommons(t.Context(), mediaSources()[1], "coffee")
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
	for kind, search := range map[string]mediaSearchFunc{"pexels": searchPexels, "pixabay": searchPixabay, "pixabay videos": searchPixabayVideos, "json": searchJSON} {
		if _, err := search(t.Context(), mediaSource{URL: server.URL + "?k={key}", AuthHeader: "X-Key", key: "secret"}, "coffee"); err == nil || strings.Contains(err.Error(), "secret") || leaked {
			t.Errorf("%s: %v, leaked %v", kind, err, leaked)
		}
	}
}

func TestVideoSearchCreatesAsset(t *testing.T) {
	limited := false
	server := mediaServer(t, map[string]int{}, &limited)
	useSources(t, server, pexelsSource+","+pixabaySource)
	bricks := []pageBuilderBrick{
		{Key: "video", Fields: []pageBuilderField{{Name: "asset_id", Type: "asset"}, {Name: "poster_id", Type: "asset"}, {Name: "caption", Type: "input"}}},
		{Key: "hero", Fields: []pageBuilderField{{Name: "background", Type: "asset", AssetTypes: []string{"video"}}, {Name: "file", Type: "asset"}}},
	}
	catalog := pageBuilderCatalog(bricks, nil, true, true)
	if len(catalog["video"].Fields) != 2 || len(catalog["hero"].Fields) != 1 {
		t.Fatalf("catalog = %+v", catalog)
	}
	if prompt := pageBuilderPrompt(pageBuilderRequest{Prompt: "x"}, &aiDocument{}, catalog, nil, nil, 0); !strings.Contains(prompt, "Field asset_id [video]") ||
		!strings.Contains(prompt, "VIDEOS: fields") || strings.Contains(prompt, "IMAGES:") {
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
	if !strings.Contains(notes, "at most 2 videos") {
		t.Errorf("notes = %s", notes)
	}
}

// A library this code does not know is described in the file.
func TestMediaSourceJSON(t *testing.T) {
	var request *http.Request
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/photo" {
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n"))
			return
		}
		request = r
		_, _ = fmt.Fprintf(w, `{"data": {"items": [
			{"files": [{"link": "javascript:alert(1)"}], "w": 2000, "h": 1000},
			{"files": [{"link": "%s/tiny"}], "w": 100, "h": 100},
			{"files": [{"link": "%s/photo"}], "w": "2000", "h": 1000, "by": {"name": "<b>Eva</b>"}, "link": "https://j.example/7", "text": "Kaffee"}
		]}}`, server.URL, server.URL)
	}))
	defer server.Close()
	useServer(t, server)
	t.Setenv("TEST_JSON_KEY", "json-key")
	rest := `"kind": "json", "api_key_env": "TEST_JSON_KEY", "license": "J-Lizenz", "results": "data.items",
		"fields": {"url": "files.0.link", "width": "w", "height": "h", "creator": "by.name", "page": "link", "title": "text"}}`
	load := func(query string) (importedImage, *importHost, error) {
		host := &importHost{}
		image, err := (&aiBundle{host: host}).newImageImporter(bundletest.UserAccess(t, 1, true), pageBuilderRequest{}, "de").load(t.Context(), mediaImage, imageWish{Search: query})
		return image, host, err
	}
	useSources(t, server, `{"name": "J", "url": "$/find?q={query}&n=5", "auth_header": "x-api-key", "auth_prefix": "Key ", `+rest)
	image, host, err := load("coffee & tea")
	if err != nil || image.Credit != "Eva, J-Lizenz" || host.images[0].SourceURL != "https://j.example/7" || host.images[0].Title != "Kaffee" {
		t.Fatalf("image = %+v, %v", image, err)
	}
	if request.URL.Query().Get("q") != "coffee & tea" || request.URL.Query().Get("n") != "5" || request.Header.Get("X-Api-Key") != "Key json-key" {
		t.Errorf("request = %s %v", request.URL, request.Header)
	}
	useSources(t, server, `{"name": "J", "url": "$/find?q={query}&key={key}", `+rest)
	if _, _, err := load("coffee"); err != nil || request.URL.Query().Get("key") != "json-key" || request.Header.Get("Authorization") != "" {
		t.Errorf("key in the address: %v, %s", err, request.URL)
	}
	useSources(t, server, `{"name": "J", "url": "$/find?q={query}", `+strings.Replace(rest, "data.items", "data", 1))
	if _, _, err := load("coffee"); err == nil || !strings.Contains(err.Error(), "there is no list") {
		t.Errorf("wrong path: %v", err)
	}
}

func TestCommonsFileName(t *testing.T) {
	commons := mediaSource{Kind: "commons", URL: "https://commons.example.org/w/api.php"}
	for address, want := range map[string]string{
		"https://commons.example.org/wiki/File:A_b.jpg":                                "A_b.jpg",
		"https://upload.example.org/wikipedia/commons/thumb/1/1a/C%C3%A9.jpg/80px.jpg": "C%C3%A9.jpg",
		"https://evil.org/wiki/File:A.jpg":                                             "",
		"https://commons.example.org.evil.org/wiki/File:A.jpg":                         "",
		"https://commons.example.org/other.jpg":                                        "",
	} {
		if got := commonsFileName(commons, address); got != want {
			t.Errorf("%s: %q, want %q", address, got, want)
		}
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

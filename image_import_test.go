package tonkagoai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/tonkago/tonkago/bundle"
	"github.com/tonkago/tonkago/bundle/bundletest"
)

type importHost struct {
	bundle.Host
	images []bundle.ImageImport
}

func (h *importHost) ImportImage(_ context.Context, _ bundle.Access, image bundle.ImageImport) (*bundle.Asset, error) {
	h.images = append(h.images, image)
	return &bundle.Asset{ID: int64(100 + len(h.images)), Path: image.Folder + "/" + image.Filename + ".jpg"}, nil
}

var imageCatalog = pageBuilderCatalog([]pageBuilderBrick{
	{Key: "image", Fields: []pageBuilderField{{Name: "asset_id", Type: "asset"}, {Name: "caption", Type: "input"}}},
	{Key: "gallery", Fields: []pageBuilderField{{Name: "asset_ids", Type: "assetlist", AssetTypes: []string{"image"}}}},
	{Key: "video", Fields: []pageBuilderField{{Name: "asset_id", Type: "asset"}}},
}, nil, true, false)

// fakeLibrary serves a search with usable and unusable hits.
func fakeLibrary(t *testing.T) *httptest.Server {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/search":
			hit := func(id, license string, width int) map[string]any {
				return map[string]any{"title": "Café " + id, "url": server.URL + "/" + id, "creator": "Ada", "license": license,
					"license_version": "4.0", "foreign_landing_url": "https://photos.example/" + id, "width": width, "height": 400}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{
				hit("noncommercial", "by-nc", 1200), hit("small", "by", 300), hit("html", "by", 1200), hit("one", "by", 1200), hit("two", "cc0", 1200),
			}})
		case r.URL.Path == "/html":
			_, _ = w.Write([]byte("<html>login</html>"))
		default:
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n" + r.URL.Path))
		}
	}))
	t.Cleanup(server.Close)
	useServer(t, server)
	return server
}

// useServer allows the local test server and makes it the only library.
func useServer(t *testing.T, server *httptest.Server) {
	t.Helper()
	old := imageImportClient
	imageImportClient = func() *http.Client { return server.Client() }
	t.Cleanup(func() { imageImportClient = old })
	writeMediaFile(t, `{"sources": [{"name": "Openverse", "kind": "openverse", "url": "`+server.URL+`/search"}]}`)
}

func importInto(t *testing.T, host *importHost, prompt, raw string, current []pageBuilderStored) ([]pageBuilderStored, int, string) {
	t.Helper()
	answer, err := parsePageBuilderAnswer(raw)
	if err != nil {
		t.Fatal(err)
	}
	b := &aiBundle{host: host}
	importer := b.newImageImporter(bundletest.UserAccess(t, 1, true), pageBuilderRequest{Prompt: prompt}, "de")
	importer.resolve(t.Context(), &answer, imageCatalog, current)
	bricks, blocked := pageBuilderBuild(answer, imageCatalog, current, 0)
	return bricks, blocked, strings.Join(importer.notes, "\n")
}

func TestImageSearchCreatesAssetsWithCredit(t *testing.T) {
	fakeLibrary(t)
	host := &importHost{}
	bricks, blocked, notes := importInto(t, host, "Bilder bitte", `{"bricks":[
		{"type":"image","fields":{"asset_id":{"search":"coffee shop","alt":"Ein Café"},"caption":"Unser Café"}},
		{"id":"g","fields":{"asset_ids":[{"search":"coffee shop"}]}}]}`,
		[]pageBuilderStored{{ID: "g", Type: "gallery", Data: map[string]any{"asset_ids": []any{float64(7)}}}})
	if blocked != 0 || len(bricks) != 2 || len(host.images) != 2 {
		t.Fatalf("bricks %+v, blocked %d, images %d\n%s", bricks, blocked, len(host.images), notes)
	}
	// Not the non-commercial, the small or the broken hit.
	first := host.images[0]
	if first.SourceURL != "https://photos.example/one" || first.Copyright != "Ada, CC BY 4.0 – https://photos.example/one" ||
		first.Alt != "Ein Café" || first.Language != "de" || !strings.HasPrefix(first.Filename, "cafe-one-") {
		t.Errorf("import = %+v", first)
	}
	image, gallery := bricks[0], bricks[1]
	if image.Type != "image" {
		image, gallery = gallery, image
	}
	if image.Data["asset_id"] != "101" || image.Data["caption"] != "Unser Café – Foto: Ada, CC BY 4.0" {
		t.Errorf("image = %+v", image.Data)
	}
	// The list keeps its images; another picture, not the same again.
	if fmt.Sprint(gallery.Data["asset_ids"]) != "[7 102]" || host.images[1].SourceURL != "https://photos.example/two" {
		t.Errorf("gallery = %+v, %+v", gallery.Data, host.images[1])
	}
}

func TestImageAddressMustComeFromTheRequest(t *testing.T) {
	server := fakeLibrary(t)
	host := &importHost{}
	address := server.URL + "/photo.jpg"
	answer := func(address string) string {
		return `{"bricks":[{"type":"image","fields":{"asset_id":{"url":"` + address + `","credit":"Bea"}}}]}`
	}
	// Invented by the model, or only the beginning of the real address.
	for _, prompt := range []string{"Nimm ein Bild", "Nimm " + address + "?size=1"} {
		bricks, _, notes := importInto(t, host, prompt, answer(address), nil)
		if len(bricks) != 0 || len(host.images) != 0 || !strings.Contains(notes, "steht nicht im Auftrag") {
			t.Fatalf("%q: %+v %s", prompt, bricks, notes)
		}
	}
	bricks, _, notes := importInto(t, host, "Nimm "+address+", Foto von Bea.", answer(address), nil)
	if len(bricks) != 1 || bricks[0].Data["asset_id"] != "101" || bricks[0].Data["caption"] != "Foto: Bea" {
		t.Fatalf("%+v %s", bricks, notes)
	}
	if !strings.Contains(notes, "Nutzungsrechte prüfen") {
		t.Errorf("no hint about the rights: %s", notes)
	}
	// An id of an existing asset is no wish.
	if _, blocked, _ := importInto(t, host, "x", `{"bricks":[{"type":"gallery","fields":{"asset_ids":[5]}}]}`, nil); len(host.images) != 1 || blocked != 0 {
		t.Errorf("existing asset accepted (blocked %d)", blocked)
	}
}

func TestImageImportLimitsAndRights(t *testing.T) {
	if len(imageCatalog["video"].Fields) != 0 || len(imageCatalog["image"].Fields) != 2 {
		t.Errorf("catalog = %+v", imageCatalog)
	}
	b := &aiBundle{host: &importHost{}}
	if b.newImageImporter(bundletest.UserAccess(t, 2, false), pageBuilderRequest{}, "de") != nil {
		t.Error("import without the right")
	}
	// The real client refuses internal targets.
	for _, address := range []string{"http://127.0.0.1:1/x.png", "http://localhost/x.png", "file:///etc/passwd", "http://user:pw@example.com/x.png"} {
		if _, err := downloadImage(t.Context(), address); err == nil {
			t.Errorf("%s loaded", address)
		}
	}
}

// Against the real libraries: TONKAGO_AI_LIVE_IMAGES=1.
func TestImageImportLive(t *testing.T) {
	if os.Getenv("TONKAGO_AI_LIVE_IMAGES") == "" {
		t.Skip("TONKAGO_AI_LIVE_IMAGES not set")
	}
	sources, err := loadMediaSources("docs/media-sources.example.json")
	if err != nil {
		t.Fatal(err)
	}
	library := func(kind string) mediaSource {
		return sources[slices.IndexFunc(sources, func(source mediaSource) bool { return source.Kind == kind })]
	}
	images, err := searchOpenverse(t.Context(), library("openverse"), "coffee shop interior")
	if err != nil || len(images) == 0 {
		t.Fatalf("search: %v, %d hits", err, len(images))
	}
	t.Logf("%d hits", len(images))
	page, err := imageFromURL(t.Context(), sources, strings.Replace(library("commons").URL, "/w/api.php", "/wiki/File:Latte_and_dark_coffee.jpg", 1))
	if err != nil || page.License == "" || page.Creator == "" {
		t.Fatalf("commons: %v %+v", err, page)
	}
	for _, image := range append(images[:min(3, len(images))], page) {
		data, err := downloadImage(t.Context(), image.URL)
		t.Logf("%s | %s | %d bytes, %v", image.copyright(), imageFilename(image, imageWish{}), len(data), err)
	}
}

// "Another picture": what the page already shows is skipped.
func TestImageSearchSkipsImagesOfThePage(t *testing.T) {
	fakeLibrary(t)
	present := pageAssets([]bundle.Editable{
		{Name: "areas:content", Data: map[string]any{"bricks": []any{
			map[string]any{"id": "a", "type": "image", "data": map[string]any{"asset_id": "101", "caption": "7"}},
			map[string]any{"id": "b", "type": "gallery", "data": map[string]any{"asset_ids": []any{float64(5)}}},
		}}},
	})
	if len(present) != 2 || !present[101] || !present[5] {
		t.Fatalf("present = %v", present)
	}
	host := &importHost{}
	importer := (&aiBundle{host: host}).newImageImporter(bundletest.UserAccess(t, 1, true), pageBuilderRequest{}, "de")
	importer.present = present
	image, err := importer.load(t.Context(), mediaImage, imageWish{Search: "coffee"})
	if err != nil || image.AssetID != 102 || host.images[1].SourceURL != "https://photos.example/two" {
		t.Fatalf("image = %+v, %v", image, err)
	}
}

package tonkagoai

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/TonkaGo/TonkaGoCore/bundle"
)

func TestTranslationFields(t *testing.T) {
	data := map[string]any{"text": "Hallo", "caption": `<p><a href="/DE">Start</a></p>`, "asset_id": 43, "url": "/DE"}
	rows := map[string]any{"bricks": []any{map[string]any{"data": data, "type": "headline"}}}
	err := translateFields(rows, "block", func(text string) (string, error) {
		switch text {
		case "Hallo":
			return "Hello", nil
		case "Start":
			return "Home & more", nil
		}
		return "", errors.New("unexpected text")
	})
	if err != nil || data["text"] != "Hello" || data["caption"] != `<p><a href="/DE">Home &amp; more</a></p>` || data["asset_id"] != 43 || data["url"] != "/DE" {
		t.Fatal(data, err)
	}
	if err = translateFields(rows, "block", func(string) (string, error) { return "", errors.New("provider failed") }); err == nil {
		t.Fatal("provider error lost")
	}
}

type translationTestHost struct {
	siteTestHost
	lang string
	tree bool
}

func (h *translationTestHost) TranslateDocumentBranch(ctx context.Context, a bundle.Access, id int64, lang string, tree bool, targetID int64, progress func(int, int, string), f func(string, []bundle.Editable) ([]bundle.Editable, error)) (int, int, error) {
	h.lang = lang
	h.tree = tree
	if progress != nil {
		progress(0, 1, "/DE")
	}
	if targetID == 99 {
		return 0, 0, &translationFailures{causes: []error{errors.New("private provider response")}}
	}
	_, err := f("de", nil)
	return 1, 0, err
}
func TestTargetLanguageAction(t *testing.T) {
	for _, kind := range []string{"page", "tree"} {
		path := "/admin/plugins/ai/actions/translate-" + kind
		if permissions.Required(path, "POST") != permissions.Translate {
			t.Fatal("permission", kind)
		}
		h := &translationTestHost{}
		b := &aiBundle{host: h}
		w := httptest.NewRecorder()
		b.serveActions(w, httptest.NewRequest("POST", path, strings.NewReader(`{"id":68,"language":"en_gb"}`)))
		if w.Code != 200 || h.lang != "en_gb" || h.tree != (kind == "tree") {
			t.Fatal(w.Code, w.Body.String(), h.lang, h.tree)
		}
	}
}

func TestTranslationProgressAndRedactedFailure(t *testing.T) {
	for _, target := range []string{"69", "99"} {
		host := &translationTestHost{}
		b := &aiBundle{host: host}
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/admin/plugins/ai/actions/translate-tree", strings.NewReader(`{"id":68,"target_id":`+target+`,"language":"en_gb"}`))
		r.Header.Set("Accept", "application/x-ndjson")
		b.serveActions(w, r)
		body := w.Body.String()
		if !w.Flushed || !strings.Contains(body, `"path":"/DE"`) || strings.Contains(body, "private provider response") || strings.Contains(body, `"error"`) != (target == "99") {
			t.Fatal(body)
		}
	}
}

func TestSelectedLocaleReachesProvider(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || !strings.Contains(string(body), "Target locale en_gb") || !strings.Contains(string(body), "Guten Morgen") {
			t.Error("wrong prompt locale or text")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"Good morning"}}]}`)
	}))
	defer server.Close()
	reg, err := provider.NewRegistry([]provider.Config{{Name: "local-test", Kind: "openai", BaseURL: server.URL + "/v1", Model: "local-test"}})
	if err != nil {
		t.Fatal(err)
	}
	b := &aiBundle{registry: reg, registryFile: providersFileVersion(providersFilePath())}
	payload := map[string]any{"text": "Guten Morgen"}
	if err := translateFields(payload, "input", b.translator(t.Context(), "de", "en_gb")); err != nil || payload["text"] != "Good morning" {
		t.Fatal(err, payload)
	}
}

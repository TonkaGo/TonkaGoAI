package tonkagoai

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TonkaGo/TonkaGoAI/internal/automation"
	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/bundle/bundletest"
)

// objectHost has one object whose draft is newer than the published state.
type objectHost struct {
	bundle.Host
	access   bundle.Access
	imported []bundle.ObjectImport
	updated  map[string]any
}

func (h *objectHost) AccessFromRequest(*http.Request) (bundle.Access, error) { return h.access, nil }

func (h *objectHost) Languages(context.Context) ([]bundle.Language, error) {
	return []bundle.Language{{Code: "de", IsDefault: true, Active: true}, {Code: "en", Active: true}, {Code: "fr", Active: true}, {Code: "it"}}, nil
}

func (h *objectHost) Classes(context.Context) ([]bundle.ClassInfo, error) {
	return []bundle.ClassInfo{{ID: 2, Key: "other"}, {ID: 1, Key: "product"}}, nil
}

func (h *objectHost) ClassDetail(context.Context, bundle.Access, int64) (*bundle.ClassDetail, error) {
	return &bundle.ClassDetail{ID: 1, Key: "product", Fields: []bundle.ClassField{
		{Name: "title", Type: "input", Localized: true}, {Name: "text", Type: "wysiwyg", Localized: true}, {Name: "note", Type: "input", Localized: true},
		{Name: "erp", Type: "input", Localized: true, Locked: true}, {Name: "sku", Type: "input"}, {Name: "color", Type: "select"},
	}}, nil
}

func (h *objectHost) EachObject(context.Context, bundle.Access, bundle.ObjectQuery, func(bundle.Object) bool) error {
	return nil
}

func (h *objectHost) GetObject(context.Context, bundle.Access, int64) (*bundle.Object, error) {
	return &bundle.Object{ID: 9, Path: "/tent", ClassKey: "product", Published: true, Data: map[string]any{"title": map[string]any{"de": "Alt"}, "sku": "OLD"}}, nil
}

func (h *objectHost) ObjectState(_ context.Context, _ bundle.Access, id int64) (*bundle.ObjectState, error) {
	if id != 9 {
		return nil, nil
	}
	own := map[string]any{
		"title": map[string]any{"de": "Zelt", "en": "My tent"}, "text": map[string]any{"de": `<p class="lead">Gross</p>`, "fr": " "},
		"erp": map[string]any{"de": "Intern"}, "sku": "NEW", "color": "rot",
	}
	return &bundle.ObjectState{
		Object: bundle.Object{ID: 9, Path: "/tent", ClassKey: "product", Data: map[string]any{"note": map[string]any{"de": "Vom Produkt"}}},
		Own:    own, Inherits: true,
	}, nil
}

func (h *objectHost) ChildStates(context.Context, bundle.Access, int64) ([]bundle.ObjectState, error) {
	return nil, nil
}
func (h *objectHost) ObjectID(context.Context, bundle.Access, string) (int64, error) { return 0, nil }

func (h *objectHost) ImportObject(_ context.Context, _ bundle.Access, row bundle.ObjectImport, _ bool) (bundle.ObjectImportResult, error) {
	h.imported = append(h.imported, row)
	return bundle.ObjectImportResult{ID: row.ID}, nil
}

func (h *objectHost) UpdateObject(_ context.Context, _ bundle.Access, _ int64, data map[string]any) error {
	h.updated = data
	return nil
}

func translatingBundle(t *testing.T) (*aiBundle, *objectHost) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"translated"}}]}`)
	}))
	t.Cleanup(server.Close)
	registry, err := provider.NewRegistry([]provider.Config{{Name: "local-test", Kind: "openai", BaseURL: server.URL + "/v1", Model: "local-test"}})
	if err != nil {
		t.Fatal(err)
	}
	host := &objectHost{access: bundletest.UserAccess(t, 1, true)}
	return &aiBundle{host: host, registry: registry, registryFile: providersFileVersion(providersFilePath())}, host
}

// The translation adds missing languages to the draft. It keeps the
// source, existing translations, locked, inherited and other fields.
func TestTranslateObjectOnlyFillsMissingLanguages(t *testing.T) {
	const want = `[{product 9   map[text:map[en:<p class="lead">translated</p> fr:<p class="lead">translated</p>] title:map[fr:translated]] false}]`
	b, host := translatingBundle(t)
	w := httptest.NewRecorder()
	b.serveActions(w, httptest.NewRequest(http.MethodPost, "/admin/plugins/ai/actions/translate-object", strings.NewReader(`{"id":9}`)))
	if got := fmt.Sprint(host.imported); w.Code != http.StatusOK || got != want || host.updated != nil || !strings.Contains(w.Body.String(), "3 text fields") {
		t.Errorf("action: %d %s\n%s\nupdated %v", w.Code, w.Body, got, host.updated)
	}
	w = httptest.NewRecorder()
	b.serveActions(w, httptest.NewRequest(http.MethodPost, "/admin/plugins/ai/actions/translate-object", strings.NewReader(`{"id":8}`)))
	if w.Code != http.StatusNotFound {
		t.Errorf("unknown object: %d", w.Code)
	}

	b, host = translatingBundle(t)
	if result := runObjectNode(t, b, host, "object.translate", map[string]string{"object_id": "9"}); result.Status == "error" || fmt.Sprint(host.imported) != want {
		t.Errorf("flow: %s %s\n%v", result.Status, result.Message, host.imported)
	}
}

func TestSetFieldKeepsTheDraft(t *testing.T) {
	b, host := translatingBundle(t)
	result := runObjectNode(t, b, host, "object.set_field", map[string]string{"object_id": "9", "field": "color", "value": "blau"})
	if result.Status == "error" || host.updated["color"] != "blau" || host.updated["sku"] != "NEW" || host.updated["note"] != nil {
		t.Errorf("%s %s %v", result.Status, result.Message, host.updated)
	}
}

func runObjectNode(t *testing.T, b *aiBundle, host *objectHost, kind string, params map[string]string) runResult {
	t.Helper()
	return b.runGraph(t.Context(), &automationFlow{Graph: &automation.Graph{
		Nodes:       []automation.Node{{ID: "start", Type: "trigger.manual"}, {ID: "n", Type: kind, Params: params}},
		Connections: []automation.Connection{{From: "start", To: "n"}},
	}}, host.access, "test", nil, 0)
}

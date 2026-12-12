package tonkagoai

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tonkago/tonkago"
)

func TestBundleImplementsContract(t *testing.T) {
	var _ tonkago.Bundle = Bundle()
	bundle := Bundle()
	if bundle.Manifest().Key != "ai" {
		t.Fatalf("key = %q", bundle.Manifest().Key)
	}
	if len(bundle.Manifest().Navigation) != 1 || bundle.Manifest().Navigation[0].Key != "ai" {
		t.Fatalf("navigation = %+v, want the single KI entry", bundle.Manifest().Navigation)
	}
}

func TestAdminHandlerRendersFeature(t *testing.T) {
	handler := Bundle().AdminHandler()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/admin/plugins/ai/translate", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "Übersetzung") {
		t.Fatalf("body = %q", recorder.Body.String())
	}
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/admin/plugins/ai/automations", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "Automatisierungen") {
		t.Fatalf("body = %q", recorder.Body.String())
	}
}

func TestAdminHandlerServesStaticAssets(t *testing.T) {
	handler := Bundle().AdminHandler()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/admin/plugins/ai/static/admin.js", nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("admin.js: status=%d type=%s", recorder.Code, recorder.Header().Get("Content-Type"))
	}
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/admin/plugins/ai/static/admin.css", nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Header().Get("Content-Type"), "css") {
		t.Fatalf("admin.css: status=%d type=%s", recorder.Code, recorder.Header().Get("Content-Type"))
	}
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/admin/plugins/ai/static/nope.txt", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("unknown asset status = %d", recorder.Code)
	}
}

func TestIntegrationDeclaration(t *testing.T) {
	bundleImpl, ok := Bundle().(*aiBundle)
	if !ok {
		t.Fatal("bundle is not *aiBundle")
	}
	integration := bundleImpl.Integration()
	if err := integration.Validate(); err != nil {
		t.Fatalf("integration invalid: %v", err)
	}
	// One "KI" entry under Einstellungen; the sections live as tabs
	// inside the bundle page.
	if len(integration.Tabs) != 1 || len(integration.Nav) != 1 || len(BundleManifest.Navigation) != 1 {
		t.Fatalf("tabs=%d nav=%d manifestNav=%d, want exactly one KI entry each", len(integration.Tabs), len(integration.Nav), len(BundleManifest.Navigation))
	}
	if len(integration.ContextMenus) != 4 || len(integration.WysiwygActions) != 5 {
		t.Fatalf("menus=%d wysiwyg=%d", len(integration.ContextMenus), len(integration.WysiwygActions))
	}
	js := tonkago.StudioModuleJS(BundleManifest.Key, integration)
	if !strings.Contains(js, "translate-page") || !strings.Contains(js, "/actions/rewrite") {
		t.Fatalf("generated module misses actions: %.200s", js)
	}
	for _, route := range BundleManifest.Routes {
		if strings.HasPrefix(route.Path, "/admin/plugins/ai/actions/") && route.Method != "POST" {
			t.Fatalf("action route %s must be POST", route.Path)
		}
	}
}

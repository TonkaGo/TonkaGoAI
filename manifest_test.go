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
	nav := bundle.Manifest().Navigation
	if len(nav) != 6 || nav[0].Key != "ai" || nav[0].Parent != "" {
		t.Fatalf("navigation = %+v, want the KI parent plus five section entries", nav)
	}
	routes := map[string]bool{}
	for _, route := range bundle.Manifest().Routes {
		routes[route.Path] = true
	}
	for _, item := range nav[1:] {
		if item.Parent != "ai" {
			t.Errorf("%s: parent = %q, want ai", item.Key, item.Parent)
		}
		if !routes[item.Route] {
			t.Errorf("%s: route %s is not a declared bundle route", item.Key, item.Route)
		}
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
	// The menu comes from the manifest (group KI with its pages); the
	// integration adds only the native tab, no second nav entry.
	if len(integration.Tabs) != 1 || len(integration.Nav) != 0 || len(BundleManifest.Navigation) != 6 {
		t.Fatalf("tabs=%d nav=%d manifestNav=%d, want 1 tab, no integration nav, 6 manifest entries", len(integration.Tabs), len(integration.Nav), len(BundleManifest.Navigation))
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

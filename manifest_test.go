package tonkagoai

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
	"github.com/TonkaGo/TonkaGoCore"
)

func TestBundleImplementsContract(t *testing.T) {
	bundle := Bundle()
	if bundle.Manifest().Key != "ai" {
		t.Fatalf("key = %q", bundle.Manifest().Key)
	}
	nav := bundle.Manifest().Navigation
	if len(nav) != 7 || nav[0].Key != "ai" || nav[0].Parent != "" {
		t.Fatalf("navigation = %+v, want the KI parent plus six section entries", nav)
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

// allowAll returns the admin handler with the rights check replaced
// (package tests have no host to issue an access).
func allowAll() http.Handler {
	b := Bundle().(*aiBundle)
	b.permit = func(string) bool { return true }
	return b.AdminHandler()
}

func TestAdminHandlerRefusesWithoutAccessOrRight(t *testing.T) {
	recorder := httptest.NewRecorder()
	Bundle().AdminHandler().ServeHTTP(recorder, httptest.NewRequest("GET", "/admin/plugins/ai/translate", nil))
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("without host: status = %d, want 403", recorder.Code)
	}
	b := Bundle().(*aiBundle)
	b.permit = func(permission string) bool { return permission == permissions.Images }
	recorder = httptest.NewRecorder()
	b.AdminHandler().ServeHTTP(recorder, httptest.NewRequest("POST", "/admin/plugins/ai/actions/theme-dev", nil))
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("images-only user on theme-dev: status = %d, want 403", recorder.Code)
	}
}

func TestAdminHandlerRendersFeature(t *testing.T) {
	handler := allowAll()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/admin/plugins/ai/translate", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "Translation") {
		t.Fatalf("body = %q", recorder.Body.String())
	}
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/admin/plugins/ai/automations", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "Automations") {
		t.Fatalf("body = %q", recorder.Body.String())
	}
}

func TestAdminHandlerServesStaticAssets(t *testing.T) {
	handler := allowAll()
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
	if len(integration.Tabs) != 1 || len(integration.Nav) != 0 || len(BundleManifest.Navigation) != 7 {
		t.Fatalf("tabs=%d nav=%d manifestNav=%d, want 1 tab, no integration nav, 7 manifest entries", len(integration.Tabs), len(integration.Nav), len(BundleManifest.Navigation))
	}
	if len(integration.ContextMenus) != 5 || len(integration.WysiwygActions) != 5 {
		t.Fatalf("menus=%d wysiwyg=%d", len(integration.ContextMenus), len(integration.WysiwygActions))
	}
	js := tonkago.StudioModuleJS(BundleManifest.Key, integration)
	if !strings.Contains(js, "translate-page") || !strings.Contains(js, "/actions/rewrite") {
		t.Fatalf("generated module misses actions: %.200s", js)
	}
	// Only the history of the assistant is read with GET.
	for _, route := range BundleManifest.Routes {
		if strings.HasPrefix(route.Path, "/admin/plugins/ai/actions/") && (route.Method != "POST") != strings.HasSuffix(route.Path, "/history") {
			t.Fatalf("action route %s has method %s", route.Path, route.Method)
		}
	}
}

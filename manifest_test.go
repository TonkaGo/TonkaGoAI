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
	if len(bundle.Manifest().Navigation) != 6 {
		t.Fatalf("navigation = %+v", bundle.Manifest().Navigation)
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

func TestStudioModule(t *testing.T) {
	response := httptest.NewRecorder()
	Bundle().AdminHandler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/admin/plugins/ai"+BundleManifest.StudioModule, nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Header().Get("Content-Type"), "javascript") || !strings.Contains(response.Body.String(), "export function init(sdk)") {
		t.Fatalf("studio module: status=%d type=%s", response.Code, response.Header().Get("Content-Type"))
	}
}

package tonkagoai

import (
	"bytes"
	_ "embed"
	"html/template"
	"io/fs"
	"net/http"
	"strings"

	aiadmin "github.com/TonkaGo/TonkaGoAI/admin"
)

//go:embed studio-module.js
var studioModule string

// serveAdmin serves the plugin pages under /admin/plugins/ai: the native
// studio module, the shared static assets and one HTML page per workspace
// section (overview, translation, generation, checks, automations). All
// data flows through the core admin API called from the browser, so the
// pages stay stateless.
func serveAdmin(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path

	// Handle API endpoints
	if strings.HasPrefix(path, "/admin/plugins/ai/providers") {
		// Provider API - use noop store for now
		api := &providersAPI{store: &noopProviderStore{}}
		api.ServeHTTP(w, r)
		return
	}
	if path == "/admin/plugins/ai/generate" && r.Method == http.MethodPost {
		// Generate API
		bundle := Bundle()
		bundle.(*aiBundle).generateHandler(w, r)
		return
	}

	if path == "/admin/plugins/ai/studio-module.js" {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write([]byte(studioModule))
		return
	}
	if strings.HasPrefix(path, "/admin/plugins/ai/static/") {
		name := strings.TrimPrefix(path, "/admin/plugins/ai/static/")
		switch name {
		case "admin.js", "admin.css":
			data, err := fs.ReadFile(aiadmin.Files, "static/"+name)
			if err != nil {
				http.Error(w, "failed to load AI asset", http.StatusInternalServerError)
				return
			}
			if strings.HasSuffix(name, ".css") {
				w.Header().Set("Content-Type", "text/css; charset=utf-8")
			} else {
				w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			}
			w.Header().Set("X-Content-Type-Options", "nosniff")
			// The bundle is recompiled into the binary; browsers must
			// revalidate so an update reaches every session.
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = w.Write(data)
		default:
			http.NotFound(w, r)
		}
		return
	}
	section := "overview"
	switch {
	case strings.HasPrefix(path, "/admin/plugins/ai/providers"):
		section = "providers"
	case strings.HasPrefix(path, "/admin/plugins/ai/translate"):
		section = "translate"
	case strings.HasPrefix(path, "/admin/plugins/ai/generate"):
		section = "generate"
	case strings.HasPrefix(path, "/admin/plugins/ai/checks"):
		section = "checks"
	case strings.HasPrefix(path, "/admin/plugins/ai/automations"):
		section = "automations"
	}
	tmpl, err := template.ParseFS(aiadmin.Files,
		"templates/layout.html", "templates/"+section+".html")
	if err != nil {
		http.Error(w, "failed to load AI template", http.StatusInternalServerError)
		return
	}
	var output bytes.Buffer
	if err := tmpl.ExecuteTemplate(&output, "layout.html", map[string]any{"Version": BundleManifest.Version}); err != nil {
		http.Error(w, "failed to render AI page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(output.Bytes())
}

package tonkagoai

import (
	"html/template"
	"path/filepath"
	"testing"
)

func TestAdminPageCatalog(t *testing.T) {
	labels := (&aiBundle{}).Labels()
	paths, err := filepath.Glob("admin/templates/*.html")
	if err != nil || len(paths) < 2 {
		t.Fatal(paths, err)
	}
	for _, path := range paths {
		if filepath.Base(path) == "layout.html" {
			continue
		}
		_, err := template.New("layout.html").Funcs(template.FuncMap{"t": func(s string) string { return s }, "lang": func() string { return "en" }}).ParseFiles("admin/templates/layout.html", path)
		if err != nil {
			t.Fatal(path, err)
		}
	}
	for key := range adminLabels {
		for _, lang := range []string{"de", "fr", "it", "es"} {
			if labels[lang][key] == "" {
				t.Fatal(key, lang)
			}
		}
	}
}

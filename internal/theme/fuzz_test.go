package theme

import "testing"

// Templates come from a model. No answer may stop the server.
func FuzzThemeMarkupProblems(f *testing.F) {
	for _, seed := range []string{
		`<p>{{ .Title }}</p>`, `{{ define "a" }}{{ if .X }}<a href="{{ .Y }}">{{ else }}b{{ end }}{{ end }}`,
		`{{ range $i, $x := .Items }}{{ $x }}{{ end }}`, `<script>alert(1)</script>`, `{{`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, content string) {
		_, err := parseThemeTemplate(content)
		if problems := themeMarkupProblems(content); err != nil && len(problems) == 0 {
			t.Fatalf("invalid template accepted: %q", content)
		}
	})
}

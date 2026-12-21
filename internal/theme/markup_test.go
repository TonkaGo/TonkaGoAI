package theme

import (
	"strings"
	"testing"
)

func TestThemeMarkupBypasses(t *testing.T) {
	check := func(path, content string) string {
		return strings.Join(StaticCheck(File{Path: path, Content: content}), "; ")
	}
	for _, markup := range []string{
		`<svg/onload=alert(1)>`, `<img src="x"/onerror=alert(1)>`, `<a href="java&#115;cript:alert(1)">x</a>`, "<a href=\"java\tscript:alert(1)\">x</a>",
		`<img {{ if .a }}on{{ end }}error=alert(1) src=x>`, `<img {{ "o" }}nerror=alert(1) src=x>`, `<s{{ "cript" }}>alert(1)</script>`,
		`<svg><animate attributeName="href" values="javascript:alert(1)"/></svg>`,
		`<svg><image href="//evil.example/p"/></svg>`, `<a href="/x" ping="https://evil.example/p">x</a>`, `<table background="//evil.example/p">`,
		`<img srcset="a.png 1x, //evil.example/p 2x">`, `<img src="\\evil.example/p">`, `<img src="/\evil.example/p">`, `<img src="https:evil.example/p">`,
		`<img src="{{ print "https:" "//evil.example/p" }}">`, `<img src="{{ "//" }}evil.example/p">`, `<div style="background:u\72l(//evil.example/t.gif)">x</div>`,
		`<style>@\69mport "//evil.example/x.css";</style>`, `{{ if }}`,
	} {
		if check("templates/site/documents/x.html", `{{ define "content" }}`+markup+`{{ end }}`) == "" {
			t.Errorf("accepted %s", markup)
		}
	}
	for _, css := range []string{
		`a{background:u\72l(//evil.example/t.gif)}`, `@\69mport "x.css";`, `a{background:url("\\\\evil.example/p")}`, `a{background:image-set("https://evil.example/a" 1x)}`,
		`a{background:url(/**/https://evil.example/a)}`,
	} {
		if check("templates/site/assets/theme.css", css) == "" {
			t.Errorf("accepted %s", css)
		}
	}
	for path, content := range map[string]string{
		"templates/site/documents/ok.html": `{{ define "content" }}<h{{ .level }} class="{{ if eq .a "b" }}x{{ end }} y" id="t">{{ .Doc.Editable.Input "title" (dict "placeholder" "Titel") }}</h{{ .level }}>
			<a href="https://example.com">extern</a> <a href="mailto:a@example.com">Mail</a><img src="/thumb/card/{{ .id }}" srcset="/a.png 1x, /b.png 2x" alt="online, on time">
			<input name="x" {{ if .c }}checked{{ end }}><img src="data:image/png;base64,iVBORw0KGgo=" alt=""><p style="color:red">{{ range .list }}{{ . }}{{ end }}</p>{{ end }}`,
		"bricks/a/render.html":         `{{ $to := "../x" }}{{ if and .to (not (contains .to "://")) }}{{ $to = .to }}{{ end }}<a href="{{ $to }}">x</a>`,
		"templates/site/assets/ok.css": `/* Kopf */ .a::before{content:"\201C"} .b{background:url("/static/a.png")} .c{background:url(data:image/png;base64,AAAA)} .md\:flex{display:flex}`,
	} {
		if problems := check(path, content); problems != "" {
			t.Errorf("%s rejected: %s", path, problems)
		}
	}
}

func TestThemeTrustRules(t *testing.T) {
	for _, test := range []struct {
		name        string
		file        File
		user, admin bool
	}{
		{"script", File{Path: "templates/site/assets/theme.js", Content: "a()"}, false, true},
		{"script download", File{Path: "frontend/a/b.js", Content: "a()", Download: true}, true, true},
		{"rich text field", File{Path: "bricks/a/render.html", Content: `<p>{{ html .text }}</p>`}, false, true},
		{"existing rich text field", File{Path: "bricks/a/render.html", Before: `{{ html .text }}`, Content: `<p>{{ html .text }}</p>`}, true, true},
		{"built markup", File{Path: "bricks/a/render.html", Content: `{{ html (print "\x3cimg src=x o" "nerror=alert(1)\x3e") }}`}, false, false},
		{"piped markup", File{Path: "bricks/a/render.html", Content: `{{ print "\x3cimg" | html }}`}, false, false},
		{"inky", File{Path: "templates/site/documents/a.html", Content: `{{ inky .x }}`}, false, false},
		{"plain", File{Path: "bricks/a/render.html", Content: `<p>{{ .text }}</p>`}, true, true},
	} {
		if ok := len(TrustProblems(test.file, false)) == 0; ok != test.user {
			t.Errorf("%s: user accepted = %v", test.name, ok)
		}
		if ok := len(TrustProblems(test.file, true)) == 0; ok != test.admin {
			t.Errorf("%s: admin accepted = %v", test.name, ok)
		}
	}
}

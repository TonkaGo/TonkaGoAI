package tonkagoai

import (
	"strings"
	"testing"
)

func TestThemeCollectRejectsUnsafeFiles(t *testing.T) {
	answer, err := parseThemeAnswer("```json\n" + `{"message":"ok","files":[
		{"path":"templates/site/assets/theme.css","content":"body{color:#222}"},
		{"path":"templates/site/documents/angebot.html","content":"{{ define \"content\" }}<h1>{{ .Doc.Editable.Input \"title\" }}</h1><a href=\"https://example.com\">extern ok</a>{{ end }}"},
		{"path":"bricks/teaser/brick.json","content":"{\"key\":\"teaser\",\"label\":\"Teaser\",\"fields\":[{\"name\":\"title\",\"type\":\"input\"}]}"},
		{"path":"cmd/tonkago/main.go","content":"package main"},
		{"path":"../.env","content":"x"},
		{"path":"templates/site/assets/theme.js","content":"fetch('/admin/api/v1/users')"},
		{"path":"templates/site/documents/evil.html","content":"{{ define \"content\" }}<img src=x onerror=alert(1)>{{ end }}"},
		{"path":"templates/site/documents/cdn.html","content":"{{ define \"content\" }}<img src=\"https://tracker.example/p.gif\">{{ end }}"},
		{"path":"bricks/slider/slider.css","content":"@import url(https://fonts.example/x.css);"},
		{"path":"bricks/wrong/brick.json","content":"{\"key\":\"other\"}"},
		{"path":"templates/site/layout.html","content":"<html><body>kaputt</body></html>"},
		{"path":"templates/site/assets/menu.js","content":"document.querySelector('.nav').classList.toggle('open');"}
	]}` + "\n```")
	if err != nil {
		t.Fatal(err)
	}
	files, problems := themeCollect(answer)
	if len(files) != 10 {
		t.Fatalf("files = %d: %+v", len(files), files)
	}
	joined := strings.Join(problems, "\n")
	for _, want := range []string{
		"cmd/tonkago/main.go: Pfad nicht erlaubt",
		"../.env: Pfad nicht erlaubt",
		"theme.js: verbotene JavaScript-Funktion",
		"evil.html: unsicheres Markup",
		"cdn.html: externe Ressource",
		"slider.css: unsicheres CSS",
		"wrong/brick.json: key \"other\" passt nicht",
		"layout.html: Layout ohne .Doc.LayoutStyles",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing problem %q in\n%s", want, joined)
		}
	}
	for _, clean := range []string{"theme.css:", "angebot.html:", "teaser/brick.json:", "menu.js:"} {
		if strings.Contains(joined, clean) {
			t.Errorf("clean file flagged %q:\n%s", clean, joined)
		}
	}
}

func TestThemeJSRules(t *testing.T) {
	for _, js := range []string{
		"eval('1')", "new Function('a')", "localStorage.setItem('a','b')", "document.cookie",
		"el.innerHTML = x", "var s = document.createElement('script')", "img.src = u",
		"navigator.sendBeacon('/x')", "new WebSocket('wss://x')", "setTimeout('alert(1)', 10)",
		"window.open('/')", "location.href = '/admin'", "fetch('/api/x')", "import('./x.js')",
		"el.style.backgroundImage = 'url(x)'", "const u = 'https://evil.example'",
	} {
		if problems := themeStaticCheck(themeFile{Path: "templates/site/assets/theme.js", Content: js}); len(problems) == 0 {
			t.Errorf("accepted %q", js)
		}
	}
	ok := "// Menü umschalten\ndocument.querySelectorAll('.nav-toggle').forEach((button) => {\n  button.addEventListener('click', () => button.closest('nav').classList.toggle('is-open'));\n});\nsetTimeout(() => document.body.classList.add('ready'), 100);"
	if problems := themeStaticCheck(themeFile{Path: "templates/site/assets/theme.js", Content: ok}); len(problems) != 0 {
		t.Fatalf("rejected plain DOM code: %v", problems)
	}
}

func TestThemeDropUnchangedAndDiff(t *testing.T) {
	files := themeDropUnchanged([]themeFile{
		{Path: "a.css", Content: "x", Before: "x", Existed: true},
		{Path: "b.css", Delete: true, Existed: false},
		{Path: "c.css", Content: "y", Before: "x", Existed: true},
	})
	if len(files) != 1 || files[0].Path != "c.css" {
		t.Fatalf("drop = %+v", files)
	}
	diff, added, removed := themeDiff("a\nb\nc\nd\ne\nf\ng\nh\n", "a\nb\nc\nD\ne\nf\ng\nh\n")
	if added != 1 || removed != 1 || !strings.Contains(diff, "- d") || !strings.Contains(diff, "+ D") || !strings.Contains(diff, "  c") || strings.Contains(diff, "  a\n") {
		t.Fatalf("diff = %d/%d\n%s", added, removed, diff)
	}
	view := themeView(themeProposal{ID: "tp_1", Status: "pending", Files: []themeFile{
		{Path: "templates/site/assets/theme.css", Content: "a{}\n"},
		{Path: "bricks/x/render.html", Delete: true, Existed: true, Before: "<p>x</p>"},
	}})
	if view.Files[0].Change != "neu" || view.Files[1].Change != "gelöscht" || view.Review.Findings == nil {
		t.Fatalf("view = %+v", view)
	}
}

func TestThemeReviewNeedsVerdict(t *testing.T) {
	if _, err := parseThemeReview(`{"findings":[]}`); err == nil {
		t.Fatal("review without verdict accepted")
	}
	review, err := parseThemeReview("Ergebnis:\n```json\n{\"ok\": false, \"findings\": [\"lädt externe Schrift\"]}\n```")
	if err != nil || review.OK || len(review.Findings) != 1 {
		t.Fatalf("review = %+v, %v", review, err)
	}
}

func TestThemeApplyHints(t *testing.T) {
	hints := themeApplyHints([]themeFile{
		{Path: "templates/site/documents/angebot.html", Content: "x"},
		{Path: "bricks/teaser/brick.json", Content: "{}"},
		{Path: "templates/site/layout.html", Content: "x", Existed: true},
	})
	if !strings.Contains(hints, "„angebot“") || !strings.Contains(hints, "„teaser“") || strings.Contains(hints, "layout") {
		t.Fatalf("hints = %q", hints)
	}
}

func TestThemeDownloadOnlyFiles(t *testing.T) {
	ctrl := "package controllers\n\nimport \"github.com/tonkago/tonkago/site\"\n\ntype Shop struct{ site.Controller }\n\nfunc (Shop) List(c *site.Context) error { return c.Render(site.Vars{\"n\": 3}) }\n"
	files, problems := themeCollect(themeAnswer{Files: []struct {
		Path    string `json:"path"`
		Content string `json:"content"`
		Delete  bool   `json:"delete"`
	}{
		{Path: "controllers/shop.go", Content: ctrl},
		{Path: "frontend/default/scss/_shop.scss", Content: ".shop{color:red}"},
		{Path: "controllers/evil.go", Content: "package controllers\nimport \"os/exec\"\n"},
		{Path: "controllers/shop_test.go", Content: ctrl},
		{Path: "controllers/../main.go", Content: ctrl},
		{Path: "controllers/old.go", Delete: true},
		{Path: "frontend/default/vite.config.mjs", Content: "x"},
		{Path: "config/app.go", Content: ctrl},
	}})
	downloads := map[string]bool{}
	for _, file := range files {
		if !file.Download {
			t.Fatalf("%s not marked download-only", file.Path)
		}
		downloads[file.Path] = true
	}
	if !downloads["controllers/shop.go"] || !downloads["frontend/default/scss/_shop.scss"] {
		t.Fatalf("download files missing: %v", downloads)
	}
	for _, rejected := range []string{"controllers/shop_test.go", "controllers/../main.go", "controllers/old.go", "frontend/default/vite.config.mjs", "config/app.go"} {
		if downloads[rejected] {
			t.Fatalf("%s accepted", rejected)
		}
	}
	joined := strings.Join(problems, "\n")
	if !strings.Contains(joined, "os/exec") {
		t.Fatalf("unsafe Go not flagged: %v", problems)
	}
	if kept := themeDropUnchanged(files); len(kept) != len(files) {
		t.Fatal("download files dropped as unchanged")
	}
	view := themeView(themeProposal{Files: files})
	if view.Files[0].Change != "download" || view.Files[0].Content == "" {
		t.Fatalf("view: %+v", view.Files[0])
	}
	if blocked := themeView(themeProposal{Files: files, Blocked: true}); blocked.Files[0].Content != "" {
		t.Fatal("blocked proposal still offers the download")
	}
}

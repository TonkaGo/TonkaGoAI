package theme

import (
	"testing"
)

func TestThemeJSRules(t *testing.T) {
	for _, js := range []string{
		"eval('1')", "new Function('a')", "localStorage.setItem('a','b')", "document.cookie",
		"el.innerHTML = x", "var s = document.createElement('script')", "img.src = u",
		"navigator.sendBeacon('/x')", "new WebSocket('wss://x')", "setTimeout('alert(1)', 10)",
		"window.open('/')", "location.href = '/admin'", "fetch('/api/x')", "import('./x.js')",
		"el.style.backgroundImage = 'url(x)'", "const u = 'https://evil.example'",
	} {
		if problems := StaticCheck(File{Path: "templates/site/assets/theme.js", Content: js}); len(problems) == 0 {
			t.Errorf("accepted %q", js)
		}
	}
	ok := "// Menü umschalten\ndocument.querySelectorAll('.nav-toggle').forEach((button) => {\n  button.addEventListener('click', () => button.closest('nav').classList.toggle('is-open'));\n});\nsetTimeout(() => document.body.classList.add('ready'), 100);"
	if problems := StaticCheck(File{Path: "templates/site/assets/theme.js", Content: ok}); len(problems) != 0 {
		t.Fatalf("rejected plain DOM code: %v", problems)
	}
}

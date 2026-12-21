package tonkagoai

import (
	"strings"
	"testing"

	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
)

func TestFixPromptAndCleanSuggestion(t *testing.T) {
	prompt, tokens := fixPrompt(fixSeoTitle, "en", "Inhalt: Über uns", "", "kurz")
	if !strings.Contains(prompt, "höchstens 70 Zeichen") || !strings.Contains(prompt, "Sprache der Antwort: en") ||
		!strings.Contains(prompt, "Hinweis der Redaktion: kurz") || tokens != 200 {
		t.Fatalf("prompt = %q (%d)", prompt, tokens)
	}
	if _, tokens := fixPrompt(fixText, "de", "", "", ""); tokens != 600 {
		t.Fatalf("text tokens = %d", tokens)
	}
	if got := cleanSuggestion(fixSeoTitle, "„<b>Über uns</b> – Firma“"); got != "Über uns – Firma" {
		t.Fatalf("clean = %q", got)
	}
	long := strings.Repeat("a", 200)
	if got := cleanSuggestion(fixSeoDescription, long); len([]rune(got)) > 160 {
		t.Fatalf("not truncated: %d", len(got))
	}
}

func TestCheckRoutesNeedCheckRight(t *testing.T) {
	for _, path := range []string{"/admin/plugins/ai/checks/versions", "/admin/plugins/ai/checks/suggest", "/admin/plugins/ai/checks/apply"} {
		if got := permissions.Required(path, "POST"); got != permissions.Check {
			t.Fatalf("%s needs %q, want ai.check", path, got)
		}
	}
}

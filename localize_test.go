package tonkagoai

import (
	"fmt"
	"strings"
	"testing"

	"github.com/TonkaGo/TonkaGoAI/internal/automation"
)

func german(text string) string {
	for _, catalog := range []map[string][4]string{adminLabels, automationLabels, messageLabels} {
		if row, ok := catalog[text]; ok {
			return row[0]
		}
	}
	return text
}

// A stored English message with values reads in the user's language.
func TestLocalizeFilledMessages(t *testing.T) {
	const key = "more than %d steps in one run, flow stopped"
	format := german(key)
	if format == key {
		t.Fatalf("no translation for %q", key)
	}
	want := fmt.Sprintf(format, 500)
	if got := localize(german, fmt.Sprintf(key, 500)); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	joined := fmt.Sprintf(key, 500) + messageSeparator + "unknown text 7"
	if got := localize(german, joined); got != want+messageSeparator+"unknown text 7" {
		t.Errorf("joined = %q", got)
	}
	if got := localize(func(text string) string { return text }, fmt.Sprintf(key, 500)); got != fmt.Sprintf(key, 500) {
		t.Errorf("English changed to %q", got)
	}
}

// Every catalog row keeps the values and placeholders of its key, and
// every text of the node catalog and the templates has a row.
func TestCatalogRowsAreComplete(t *testing.T) {
	seen := map[string]bool{}
	for _, catalog := range []map[string][4]string{aiLabels, adminLabels, automationLabels, messageLabels} {
		for key, row := range catalog {
			seen[key] = true
			for i, text := range row {
				if strings.TrimSpace(text) == "" {
					t.Errorf("%q: translation %d is empty", key, i)
				}
				if len(verb.FindAllString(text, -1)) != len(verb.FindAllString(key, -1)) || strings.Count(text, "{") != strings.Count(key, "{") {
					t.Errorf("%q: other values in %q", key, text)
				}
			}
		}
	}
	need := func(text string) string {
		if strings.TrimSpace(text) != "" && !seen[text] {
			t.Errorf("no translation for %q", text)
		}
		return text
	}
	localNodeTypes(need)
	localTemplates(need)
	// Serving a translated catalog leaves the shared one in English.
	localNodeTypes(func(string) string { return "x" })
	if automation.NodeTypes[0].Label == "x" || (len(automation.NodeTypes[1].Params) > 0 && automation.NodeTypes[1].Params[0].Label == "x") {
		t.Error("shared node catalog changed")
	}
}

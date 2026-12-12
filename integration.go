package tonkagoai

import (
	"github.com/tonkago/tonkago"
)

// Integration declares how the AI bundle appears inside the studio:
// native tabs, extensions navigation, tree context menus, editor
// actions and WYSIWYG toolbar actions (tonkago.Integration,
// docs/bundle-integration.md). The host generates the studio module
// from this declaration and still enforces session, CSRF and the
// ai.manage permission in front of every endpoint, so all logic
// stays in this bundle — no core or studio changes.
func (b *aiBundle) Integration() tonkago.Integration {
	return tonkago.Integration{
		Tabs: []tonkago.TabSpec{
			{Kind: "ai-providers", Title: "Anbieter", Route: "/providers", Icon: "settings"},
			{Kind: "ai-translate", Title: "Übersetzung", Route: "/translate", Icon: "translate"},
			{Kind: "ai-generate", Title: "Seitenbau", Route: "/generate", Icon: "auto_awesome"},
			{Kind: "ai-checks", Title: "Seitenprüfung", Route: "/checks", Icon: "fact_check"},
			{Kind: "ai-automations", Title: "Automatisierungen", Route: "/automations", Icon: "bolt"},
		},
		Nav: []tonkago.NavSpec{
			{Key: "ai-providers", Label: "KI-Anbieter", Icon: "settings", Module: "ai-providers", Parent: "extensions"},
			{Key: "ai-translate", Label: "KI-Übersetzung", Icon: "translate", Module: "ai-translate", Parent: "extensions", Sidebar: true},
			{Key: "ai-generate", Label: "KI-Seitenbau", Icon: "auto_awesome", Module: "ai-generate", Parent: "extensions"},
			{Key: "ai-checks", Label: "KI-Seitenprüfung", Icon: "fact_check", Module: "ai-checks", Parent: "extensions", Sidebar: true},
			{Key: "ai-automations", Label: "KI-Automatisierungen", Icon: "bolt", Module: "ai-automations", Parent: "extensions"},
		},
		ContextMenus: []tonkago.ElementActionSpec{
			// One action per kind: keys must be unique across both groups.
			{Key: "ai-translate-page", Label: "Seite mit KI übersetzen", Icon: "translate",
				OnlyKinds: []string{tonkago.IntegrationKindDocument}, ActionEndpoint: "/actions/translate-page"},
			{Key: "ai-check-page", Label: "Seite mit KI prüfen", Icon: "fact_check",
				OnlyKinds: []string{tonkago.IntegrationKindDocument}, ActionEndpoint: "/actions/check-page"},
			{Key: "ai-translate-object", Label: "Objekt mit KI übersetzen", Icon: "translate",
				OnlyKinds: []string{tonkago.IntegrationKindObject}, ActionEndpoint: "/actions/translate-object"},
			{Key: "ai-check-object", Label: "Objekt mit KI prüfen", Icon: "fact_check",
				OnlyKinds: []string{tonkago.IntegrationKindObject}, ActionEndpoint: "/actions/check-object"},
		},
		EditorActions: []tonkago.ElementActionSpec{
			{Key: "ai-translate-page-editor", Label: "Seite mit KI übersetzen", Icon: "translate",
				OnlyKinds: []string{tonkago.IntegrationKindDocument}, ActionEndpoint: "/actions/translate-page"},
			{Key: "ai-check-page-editor", Label: "Seite mit KI prüfen", Icon: "fact_check",
				OnlyKinds: []string{tonkago.IntegrationKindDocument}, ActionEndpoint: "/actions/check-page"},
			{Key: "ai-translate-object-editor", Label: "Objekt mit KI übersetzen", Icon: "translate",
				OnlyKinds: []string{tonkago.IntegrationKindObject}, ActionEndpoint: "/actions/translate-object"},
			{Key: "ai-check-object-editor", Label: "Objekt mit KI prüfen", Icon: "fact_check",
				OnlyKinds: []string{tonkago.IntegrationKindObject}, ActionEndpoint: "/actions/check-object"},
		},
		WysiwygActions: []tonkago.WysiwygActionSpec{
			{Key: "rewrite", Label: "Umschreiben", Icon: "auto_awesome", ActionEndpoint: "/actions/rewrite"},
			{Key: "correct", Label: "Korrigieren", Icon: "spellcheck", ActionEndpoint: "/actions/correct"},
			{Key: "shorten", Label: "Kürzen", Icon: "compress", ActionEndpoint: "/actions/shorten"},
			{Key: "expand", Label: "Erweitern", Icon: "expand", ActionEndpoint: "/actions/expand"},
			{Key: "generate", Label: "Text generieren", Icon: "auto_fix_high", ActionEndpoint: "/actions/generate"},
		},
	}
}

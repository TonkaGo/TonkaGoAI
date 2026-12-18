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
		// One tab + one nav entry: all AI functions live under the
		// single "KI" page (Einstellungen) and switch sections via
		// the in-page tab bar, exactly like Shop/Newsletter.
		Tabs: []tonkago.TabSpec{
			{Kind: "ai", Title: "KI", Route: "/", Icon: "auto_awesome"},
		},
		// No native nav entry: the menu group "KI" with all section
		// pages comes from the manifest navigation (parent "ai").
		Nav: nil,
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
		// Page builder in the page editor sidebar: content only, as a
		// draft (pagebuilder_api.go).
		DocumentPanels: []tonkago.DocumentPanelSpec{
			{Key: "ai-page-builder", Label: "Seitenbau mit KI", Icon: "auto_awesome",
				Description:    "Beschreibe die Seite. Die KI füllt den gewählten Bereich mit Blöcken (Entwurf). Sie erzeugt nur Inhalte, keinen Code.",
				ActionEndpoint: "/actions/build-page"},
			{Key: "ai-theme", Label: "Theme & Bricks mit KI", Icon: "design_services",
				Description:    "Beschreibe Layout-, Template-, CSS/JS- oder Brick-Wünsche. Die KI erstellt einen geprüften Vorschlag; erst „Übernehmen“ ändert Dateien. Kein Zugriff auf Core, Studio oder Go-Code.",
				Placeholder:    "z. B. „Mach den Header dunkel mit gelbem Akzent“ oder „Neuer Brick Teaser mit Bild, Titel und Button“",
				ActionEndpoint: "/actions/theme-dev", Mode: "page", Permission: "theme.files"},
		},
		// AI image editing in the studio image editor (images_api.go).
		ImageTools: imageTools(),
		WysiwygActions: []tonkago.WysiwygActionSpec{
			{Key: "rewrite", Label: "Umschreiben", Icon: "auto_awesome", ActionEndpoint: "/actions/rewrite"},
			{Key: "correct", Label: "Korrigieren", Icon: "spellcheck", ActionEndpoint: "/actions/correct"},
			{Key: "shorten", Label: "Kürzen", Icon: "compress", ActionEndpoint: "/actions/shorten"},
			{Key: "expand", Label: "Erweitern", Icon: "expand", ActionEndpoint: "/actions/expand"},
			{Key: "generate", Label: "Text generieren", Icon: "auto_fix_high", ActionEndpoint: "/actions/generate"},
		},
	}
}

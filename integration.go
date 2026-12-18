package tonkagoai

import (
	"github.com/tonkago/tonkago"
)

// Integration declares how the AI bundle appears inside the studio:
// native tabs, extensions navigation, tree context menus, editor
// actions and WYSIWYG toolbar actions (tonkago.Integration,
// docs/bundle-integration.md). The host generates the studio module
// from this declaration per user (entries behind a right the user lacks
// are left out) and still enforces session and CSRF in front of every
// endpoint; the bundle checks the specific AI right of each endpoint
// itself (permissions.go).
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
				OnlyKinds: []string{tonkago.IntegrationKindDocument}, ActionEndpoint: "/actions/translate-page", Permission: anyOf(permTranslate)},
			{Key: "ai-check-page", Label: "Seite mit KI prüfen", Icon: "fact_check",
				OnlyKinds: []string{tonkago.IntegrationKindDocument}, ActionEndpoint: "/actions/check-page", Permission: anyOf(permCheck)},
			{Key: "ai-translate-object", Label: "Objekt mit KI übersetzen", Icon: "translate",
				OnlyKinds: []string{tonkago.IntegrationKindObject}, ActionEndpoint: "/actions/translate-object", Permission: anyOf(permTranslate)},
			{Key: "ai-check-object", Label: "Objekt mit KI prüfen", Icon: "fact_check",
				OnlyKinds: []string{tonkago.IntegrationKindObject}, ActionEndpoint: "/actions/check-object", Permission: anyOf(permCheck)},
		},
		EditorActions: []tonkago.ElementActionSpec{
			{Key: "ai-translate-page-editor", Label: "Seite mit KI übersetzen", Icon: "translate",
				OnlyKinds: []string{tonkago.IntegrationKindDocument}, ActionEndpoint: "/actions/translate-page", Permission: anyOf(permTranslate)},
			{Key: "ai-check-page-editor", Label: "Seite mit KI prüfen", Icon: "fact_check",
				OnlyKinds: []string{tonkago.IntegrationKindDocument}, ActionEndpoint: "/actions/check-page", Permission: anyOf(permCheck)},
			{Key: "ai-translate-object-editor", Label: "Objekt mit KI übersetzen", Icon: "translate",
				OnlyKinds: []string{tonkago.IntegrationKindObject}, ActionEndpoint: "/actions/translate-object", Permission: anyOf(permTranslate)},
			{Key: "ai-check-object-editor", Label: "Objekt mit KI prüfen", Icon: "fact_check",
				OnlyKinds: []string{tonkago.IntegrationKindObject}, ActionEndpoint: "/actions/check-object", Permission: anyOf(permCheck)},
		},
		// Page builder in the page editor sidebar: content only, as a
		// draft (pagebuilder_api.go).
		DocumentPanels: []tonkago.DocumentPanelSpec{
			{Key: "ai-page-builder", Label: "Seitenbau mit KI", Icon: "auto_awesome",
				Description:    "Beschreibe die Seite. Die KI füllt den gewählten Bereich mit Blöcken (Entwurf). Sie erzeugt nur Inhalte, keinen Code.",
				ActionEndpoint: "/actions/build-page", Permission: anyOf(permContent)},
			{Key: "ai-theme", Label: "Theme & Bricks mit KI", Icon: "design_services",
				Description:    "Beschreibe Layout-, Template-, CSS/JS- oder Brick-Wünsche. Die KI erstellt einen geprüften Vorschlag; erst „Übernehmen“ ändert Dateien. Kein Zugriff auf Core, Studio oder Go-Code.",
				Placeholder:    "z. B. „Mach den Header dunkel mit gelbem Akzent“ oder „Neuer Brick Teaser mit Bild, Titel und Button“",
				ActionEndpoint: "/actions/theme-dev", Mode: "page", Permission: anyOf(permCode)},
		},
		// AI image editing in the studio image editor (images_api.go).
		ImageTools: imageTools(),
		WysiwygActions: []tonkago.WysiwygActionSpec{
			{Key: "rewrite", Label: "Umschreiben", Icon: "auto_awesome", ActionEndpoint: "/actions/rewrite", Permission: anyOf(permContent)},
			{Key: "correct", Label: "Korrigieren", Icon: "spellcheck", ActionEndpoint: "/actions/correct", Permission: anyOf(permContent)},
			{Key: "shorten", Label: "Kürzen", Icon: "compress", ActionEndpoint: "/actions/shorten", Permission: anyOf(permContent)},
			{Key: "expand", Label: "Erweitern", Icon: "expand", ActionEndpoint: "/actions/expand", Permission: anyOf(permContent)},
			{Key: "generate", Label: "Text generieren", Icon: "auto_fix_high", ActionEndpoint: "/actions/generate", Permission: anyOf(permContent)},
		},
	}
}

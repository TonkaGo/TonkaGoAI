package tonkagoai

import (
	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
	"github.com/TonkaGo/TonkaGoCore"
)

// aiPanelGroup merges the document panels into one sidebar section.
const aiPanelGroup = "ai-assistant"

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
		// single AI page and switch sections via
		// the in-page tab bar, exactly like Shop/Newsletter.
		Tabs: []tonkago.TabSpec{
			{Kind: "ai", Title: "AI Studio", Route: "/", Icon: "auto_awesome"},
		},
		// No native nav entry: the menu group "AI" with all section
		// pages comes from the manifest navigation (parent "ai").
		Nav: nil,
		ContextMenus: []tonkago.ElementActionSpec{
			// One action per kind: keys must be unique across both groups.
			{Key: "ai-translate-page", Label: "Translate page with AI", Icon: "translate",
				OnlyKinds: []string{tonkago.IntegrationKindDocument}, TargetLanguage: true, ActionEndpoint: "/actions/translate-page", Permission: permissions.AnyOf(permissions.Translate)},
			{Key: "ai-translate-tree", Label: "Translate document tree with AI", Icon: "translate", TargetLanguage: true, TranslationTree: true, OnlyKinds: []string{tonkago.IntegrationKindDocument}, ActionEndpoint: "/actions/translate-tree", Permission: permissions.AnyOf(permissions.Translate)},
			{Key: "ai-check-page", Label: "Check page with AI", Icon: "fact_check",
				OnlyKinds: []string{tonkago.IntegrationKindDocument}, ActionEndpoint: "/actions/check-page", Permission: permissions.AnyOf(permissions.Check)},
			{Key: "ai-translate-object", Label: "Translate object with AI", Icon: "translate",
				OnlyKinds: []string{tonkago.IntegrationKindObject}, ActionEndpoint: "/actions/translate-object", Permission: permissions.AnyOf(permissions.Translate)},
			{Key: "ai-check-object", Label: "Check object with AI", Icon: "fact_check",
				OnlyKinds: []string{tonkago.IntegrationKindObject}, ActionEndpoint: "/actions/check-object", Permission: permissions.AnyOf(permissions.Check)},
		},
		EditorActions: []tonkago.ElementActionSpec{
			{Key: "ai-translate-page-editor", Label: "Translate page with AI", Icon: "translate",
				OnlyKinds: []string{tonkago.IntegrationKindDocument}, TargetLanguage: true, ActionEndpoint: "/actions/translate-page", Permission: permissions.AnyOf(permissions.Translate)},
			{Key: "ai-check-page-editor", Label: "Check page with AI", Icon: "fact_check",
				OnlyKinds: []string{tonkago.IntegrationKindDocument}, ActionEndpoint: "/actions/check-page", Permission: permissions.AnyOf(permissions.Check)},
			{Key: "ai-translate-object-editor", Label: "Translate object with AI", Icon: "translate",
				OnlyKinds: []string{tonkago.IntegrationKindObject}, ActionEndpoint: "/actions/translate-object", Permission: permissions.AnyOf(permissions.Translate)},
			{Key: "ai-check-object-editor", Label: "Check object with AI", Icon: "fact_check",
				OnlyKinds: []string{tonkago.IntegrationKindObject}, ActionEndpoint: "/actions/check-object", Permission: permissions.AnyOf(permissions.Check)},
		},
		// Page builder in the page editor sidebar: content only, as a
		// draft (pagebuilder_api.go).
		DocumentPanels: []tonkago.DocumentPanelSpec{
			// One sidebar section "AI assistant" with a mode switch: content
			// (areas) and design & code (templates, bricks, assets; controllers
			// and frontend sources only as download proposals).
			{Key: "ai-page-builder", Label: "Content", Icon: "auto_awesome",
				Group: aiPanelGroup, GroupLabel: "AI assistant", GroupIcon: "auto_awesome",
				Description:    "Describe the page or the next change. The AI develops the blocks of the chosen area further (draft); existing content stays unless you ask to replace it. It creates content only, no code.",
				ActionEndpoint: "/actions/build-page", HistoryEndpoint: "/actions/build-page/history", Permission: permissions.AnyOf(permissions.Content)},
			{Key: "ai-theme", Label: "Design & code", Icon: "design_services",
				Group: aiPanelGroup, GroupLabel: "AI assistant", GroupIcon: "auto_awesome",
				Description:    "Layout, templates, CSS/JS, assets and bricks. The AI creates a reviewed proposal; only “Apply” changes files. Controllers and frontend sources are offered as downloads. No access to core, studio or other folders.",
				Placeholder:    "e.g. “Make the header dark with a yellow accent” or “New brick teaser with image, title and button”",
				ActionEndpoint: "/actions/theme-dev", HistoryEndpoint: "/actions/theme-dev/history", Mode: "page", Permission: permissions.AnyOf(permissions.Code)},
		},
		// AI image editing in the studio image editor (images_api.go).
		ImageTools: imageTools(),
		// Alt text, title, description and tags of an image (assets_api.go).
		AssetTextTools: assetTextTools(),
		WysiwygActions: []tonkago.WysiwygActionSpec{
			{Key: "rewrite", Label: "Rewrite", Icon: "auto_awesome", ActionEndpoint: "/actions/rewrite", Permission: permissions.AnyOf(permissions.Content)},
			{Key: "correct", Label: "Correct", Icon: "spellcheck", ActionEndpoint: "/actions/correct", Permission: permissions.AnyOf(permissions.Content)},
			{Key: "shorten", Label: "Shorten", Icon: "compress", ActionEndpoint: "/actions/shorten", Permission: permissions.AnyOf(permissions.Content)},
			{Key: "expand", Label: "Extend", Icon: "expand", ActionEndpoint: "/actions/expand", Permission: permissions.AnyOf(permissions.Content)},
			{Key: "generate", Label: "Generate text", Icon: "auto_fix_high", ActionEndpoint: "/actions/generate", Permission: permissions.AnyOf(permissions.Content)},
		},
	}
}

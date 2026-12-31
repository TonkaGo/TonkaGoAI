package tonkagoai

import (
	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
	"github.com/TonkaGo/TonkaGoCore"
)

// BundleManifest is the immutable public description of the AI bundle
// (TonkaGoShop pattern: compiled bundle, no dynamic loading). The bundle
// only ever works through the documented extension points (admin API,
// hooks, editables, bricks) and never modifies core, studio or other
// bundles directly, so TonkaGo stays updatable.
var BundleManifest = tonkago.BundleManifest{
	Key:         "ai",
	Name:        "TonkaGoAI",
	Version:     "2026.12.2-beta",
	MinCore:     "2026.12.0",
	MinStudio:   "2026.12.0",
	Description: "AI bundle: translation, content generation, site checks and automations",
	// No StudioModule: the host generates the studio module from the
	// declarative Integration() (integration.go) — tabs, nav, tree
	// context menus, editor and WYSIWYG actions stay in this bundle.
	// Fine-grained rights (permissions.go): one of them opens the KI
	// area; every endpoint checks its own right, ai.manage includes all.
	AnyPermissions:    permissions.All,
	PermissionGroup:   "AI",
	PermissionCatalog: permissions.Catalog,
	// Labels are English; labels.go has the translations. The parent
	// entry "ai" is the studio menu group (its overview "AI Studio" first); every section page hangs below it. The bundle page
	// keeps its own section tabs as well.
	Navigation: []tonkago.BundleNavigationItem{
		{Key: "ai", Label: "AI", PageLabel: "AI Studio", Icon: "auto_awesome", Route: "/admin/plugins/ai", Sidebar: true},
		{Key: "ai-providers", Label: "Providers", Icon: "hub", Parent: "ai", Route: "/admin/plugins/ai/providers", Permission: "ai.providers|ai.manage"},
		{Key: "ai-translate", Label: "Translation", Icon: "translate", Parent: "ai", Route: "/admin/plugins/ai/translate", Permission: "ai.translate|ai.manage"},
		{Key: "ai-generate", Label: "Page builder", Icon: "web", Parent: "ai", Route: "/admin/plugins/ai/generate", Permission: "ai.content|ai.manage"},
		{Key: "ai-checks", Label: "Page check", Icon: "fact_check", Parent: "ai", Route: "/admin/plugins/ai/checks", Permission: "ai.check|ai.manage"},
		{Key: "ai-automations", Label: "Automations", Icon: "bolt", Parent: "ai", Route: "/admin/plugins/ai/automations", Permission: "ai.automations|ai.manage"},
		{Key: "ai-usage", Label: "Usage & limits", Icon: "data_usage", Parent: "ai", Route: "/admin/plugins/ai/usage"},
	},
	Routes: []tonkago.BundleRoute{
		{Method: "GET", Path: "/admin/plugins/ai"},
		{Method: "GET", Path: "/admin/plugins/ai/providers"},
		{Method: "GET", Path: "/admin/plugins/ai/translate"},
		{Method: "GET", Path: "/admin/plugins/ai/generate"},
		{Method: "POST", Path: "/admin/plugins/ai/generate"},
		{Method: "GET", Path: "/admin/plugins/ai/checks"},
		{Method: "GET", Path: "/admin/plugins/ai/translate/status"},
		{Method: "GET", Path: "/admin/plugins/ai/providers/api"},
		{Method: "PUT", Path: "/admin/plugins/ai/providers/api"},
		{Method: "POST", Path: "/admin/plugins/ai/providers/test"},
		{Method: "GET", Path: "/admin/plugins/ai/providers/presets"},
		{Method: "POST", Path: "/admin/plugins/ai/providers/models"},
		{Method: "GET", Path: "/admin/plugins/ai/automations"},
		{Method: "POST", Path: "/admin/plugins/ai/checks/run"},
		{Method: "POST", Path: "/admin/plugins/ai/checks/versions"},
		{Method: "POST", Path: "/admin/plugins/ai/checks/suggest"},
		{Method: "POST", Path: "/admin/plugins/ai/checks/apply"},
		{Method: "GET", Path: "/admin/plugins/ai/automations/catalog"},
		{Method: "GET", Path: "/admin/plugins/ai/automations/list"},
		{Method: "GET", Path: "/admin/plugins/ai/automations/{id}"},
		{Method: "GET", Path: "/admin/plugins/ai/automations/{id}/runs"},
		{Method: "POST", Path: "/admin/plugins/ai/automations/save"},
		{Method: "POST", Path: "/admin/plugins/ai/automations/create"},
		{Method: "POST", Path: "/admin/plugins/ai/automations/run"},
		{Method: "POST", Path: "/admin/plugins/ai/automations/ai-draft"},
		{Method: "POST", Path: "/admin/plugins/ai/automations/{id}/run"},
		{Method: "POST", Path: "/admin/plugins/ai/automations/{id}/delete"},
		{Method: "POST", Path: "/admin/plugins/ai/automations/{id}/enable"},
		{Method: "POST", Path: "/admin/plugins/ai/automations/{id}/duplicate"},
		{Method: "POST", Path: "/admin/plugins/ai/images/edit"},
		{Method: "POST", Path: "/admin/plugins/ai/assets/describe"},
		{Method: "GET", Path: "/admin/plugins/ai/usage"},
		{Method: "GET", Path: "/admin/plugins/ai/usage/api"},
		{Method: "GET", Path: "/admin/plugins/ai/usage/history"},
		{Method: "PUT", Path: "/admin/plugins/ai/usage/history"},
		{Method: "PUT", Path: "/admin/plugins/ai/usage/limits"},
		{Method: "PUT", Path: "/admin/plugins/ai/usage/settings"},
		{Method: "GET", Path: "/admin/plugins/ai/images/preview/{token}"},
		// Webhook: the only public route (mounted at /b/ai/... outside
		// the admin session, POST + >=32-char token, see PublicRoutes).
		{Method: "POST", Path: "/b/ai/webhook/{token}"},
		{Method: "POST", Path: "/admin/plugins/ai/actions/translate-page"},
		{Method: "POST", Path: "/admin/plugins/ai/actions/translate-tree"},
		{Method: "POST", Path: "/admin/plugins/ai/actions/check-page"},
		{Method: "POST", Path: "/admin/plugins/ai/actions/translate-object"},
		{Method: "POST", Path: "/admin/plugins/ai/actions/check-object"},
		{Method: "POST", Path: "/admin/plugins/ai/actions/build-page"},
		{Method: "GET", Path: "/admin/plugins/ai/actions/build-page/history"},
		{Method: "POST", Path: "/admin/plugins/ai/actions/theme-dev"},
		{Method: "GET", Path: "/admin/plugins/ai/actions/theme-dev/history"},
		{Method: "POST", Path: "/admin/plugins/ai/actions/rewrite"},
		{Method: "POST", Path: "/admin/plugins/ai/actions/correct"},
		{Method: "POST", Path: "/admin/plugins/ai/actions/shorten"},
		{Method: "POST", Path: "/admin/plugins/ai/actions/expand"},
		{Method: "POST", Path: "/admin/plugins/ai/actions/generate"},
	},
}

package tonkagoai

import (
	"net/http"

	"github.com/tonkago/tonkago"
)

// BundleManifest is the immutable public description of the AI bundle
// (TonkaGoShop pattern: compiled bundle, no dynamic loading). The bundle
// only ever works through the documented extension points (admin API,
// hooks, editables, bricks) and never modifies core, studio or other
// bundles directly, so TonkaGo stays updatable.
var BundleManifest = tonkago.BundleManifest{
	Key:          "ai",
	Name:         "TonkaGoAI",
	Version:      "0.1.0",
	Description:  "AI bundle: translation, content generation, site checks and automations",
	StudioModule: "/studio-module.js",
	Permissions:  []string{"ai.manage"},
	Navigation: []tonkago.BundleNavigationItem{
		{Key: "ai", Label: "KI", Icon: "auto_awesome", Route: "/admin/plugins/ai", Sidebar: true},
		{Key: "ai-translate", Label: "Übersetzung", Parent: "ai", Route: "/admin/plugins/ai/translate"},
		{Key: "ai-generate", Label: "Seitenbau", Parent: "ai", Route: "/admin/plugins/ai/generate"},
		{Key: "ai-checks", Label: "Seitenprüfung", Parent: "ai", Route: "/admin/plugins/ai/checks"},
		{Key: "ai-automations", Label: "Automatisierungen", Parent: "ai", Route: "/admin/plugins/ai/automations"},
	},
	Routes: []tonkago.BundleRoute{
		{Method: "GET", Path: "/admin/plugins/ai"},
		{Method: "GET", Path: "/admin/plugins/ai/translate"},
		{Method: "GET", Path: "/admin/plugins/ai/generate"},
		{Method: "GET", Path: "/admin/plugins/ai/checks"},
		{Method: "GET", Path: "/admin/plugins/ai/automations"},
	},
}

// Bundle implements the public TonkaGo bundle contract.
var _ tonkago.Bundle = aiBundle{}

type aiBundle struct{}

func (aiBundle) Manifest() tonkago.BundleManifest {
	return BundleManifest
}

func (aiBundle) AdminHandler() http.Handler {
	return http.HandlerFunc(serveAdmin)
}

// Bundle returns the TonkaGoAI bundle for registration with
// tonkago.WithBundle.
func Bundle() tonkago.Bundle {
	return aiBundle{}
}

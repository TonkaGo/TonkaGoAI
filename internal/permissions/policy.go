package permissions

import (
	"strings"

	"github.com/TonkaGo/TonkaGoCore"
	"github.com/TonkaGo/TonkaGoCore/bundle"
)

// Fine-grained AI rights (roles editor group "AI"). ai.manage is the
// full right and includes every other one; ai.code additionally needs
// admin rights while the code lock (setting code_admin_only, default
// on) is active.
const (
	Manage      = "ai.manage"
	Providers   = "ai.providers"
	Translate   = "ai.translate"
	Content     = "ai.content"
	Check       = "ai.check"
	Automations = "ai.automations"
	Images      = "ai.images"
	Import      = "ai.image_import"
	Code        = "ai.code"
)

// All lists every AI right (manifest AnyPermissions: one of
// them opens the plugin area).
var All = []string{Manage, Providers, Translate, Content, Check, Automations, Images, Import, Code}

// Catalog describes the rights for the roles editor.
var Catalog = []tonkago.BundlePermission{
	{Key: Manage, Label: "Manage AI completely", Description: "All AI functions, usage of all users and limits. Code additionally needs admin rights while the code lock is active."},
	{Key: Providers, Label: "Manage AI providers", Description: "Set up and test providers, models and API keys."},
	{Key: Translate, Label: "Translate with AI", Description: "Translate pages, objects and texts."},
	{Key: Content, Label: "Write content with AI", Description: "Rewrite, shorten, extend and generate texts and fill pages with content. No code."},
	{Key: Check, Label: "Check pages with AI", Description: "Page check and checks of single pages and objects."},
	{Key: Automations, Label: "AI automations", Description: "Create, edit and start automations."},
	{Key: Images, Label: "Edit images with AI", Description: "AI tool in the image editor (saving also needs the save right on the asset)."},
	{Key: Import, Label: "Load external images with AI", Description: "The page assistant may search free images (Openverse, Wikimedia Commons) or load image addresses from the request and create them as assets with copyright. Also needs the rights to upload and create assets."},
	{Key: Code, Label: "Write code with AI", Description: "Let the AI create layout, page templates, theme CSS/JS and bricks. Only for admins while the code lock is active."},
}

// AnyOf is the permission expression "key or ai.manage" for studio
// declarations (navigation, panels, tools).
func AnyOf(permission string) string {
	if permission == Manage {
		return Manage
	}
	return permission + "|" + Manage
}

// Has reports whether access holds an AI right (ai.manage includes
// every right).
func Has(access bundle.Access, permission string) bool {
	if permission == "" {
		return access.Valid()
	}
	return access.Has(permission) || access.Has(Manage)
}

// Feature names the usage feature of a right ("translate", "code" …).
func Feature(permission string) string {
	return strings.TrimPrefix(permission, "ai.")
}

// Required maps a bundle request to the right it needs. ""
// means any AI right (the plugin guard already demanded one); unknown
// paths need ai.manage, so a new endpoint is closed until mapped.
func Required(path, method string) string {
	rest := strings.TrimPrefix(path, "/admin/plugins/ai")
	switch {
	case rest == "" || rest == "/" || strings.HasPrefix(rest, "/static/"):
		return ""
	case rest == "/usage" || rest == "/usage/api" || rest == "/usage/history":
		return "" // own usage; the handler shows other users only to managers
	case strings.HasPrefix(rest, "/usage/"):
		return Manage
	case rest == "/providers" || strings.HasPrefix(rest, "/providers/"):
		return Providers
	case rest == "/translate" || strings.HasPrefix(rest, "/translate/"):
		return Translate
	case rest == "/generate":
		return Content
	case rest == "/checks" || strings.HasPrefix(rest, "/checks/"):
		return Check
	case rest == "/automations" || strings.HasPrefix(rest, "/automations/"):
		return Automations
	case strings.HasPrefix(rest, "/images/"):
		return Images
	case rest == "/assets/describe":
		return Content
	case strings.HasPrefix(rest, "/actions/"):
		switch strings.TrimPrefix(rest, "/actions/") {
		case "translate-page", "translate-tree", "translate-object":
			return Translate
		case "check-page", "check-object":
			return Check
		case "rewrite", "correct", "shorten", "expand", "generate", "build-page", "build-page/history":
			return Content
		case "theme-dev", "theme-dev/history":
			return Code
		}
	}
	return Manage
}

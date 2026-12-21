package tonkagoai

import (
	"net/http"
	"strings"

	"github.com/tonkago/tonkago"
	"github.com/tonkago/tonkago/bundle"
)

// Fine-grained AI rights (roles editor group "AI"). ai.manage is the
// full right and includes every other one; ai.code additionally needs
// admin rights while the code lock (setting code_admin_only, default
// on) is active.
const (
	permManage      = "ai.manage"
	permProviders   = "ai.providers"
	permTranslate   = "ai.translate"
	permContent     = "ai.content"
	permCheck       = "ai.check"
	permAutomations = "ai.automations"
	permImages      = "ai.images"
	permImport      = "ai.image_import"
	permCode        = "ai.code"
)

// aiPermissions lists every AI right (manifest AnyPermissions: one of
// them opens the plugin area).
var aiPermissions = []string{permManage, permProviders, permTranslate, permContent, permCheck, permAutomations, permImages, permImport, permCode}

// aiPermissionCatalog describes the rights for the roles editor.
var aiPermissionCatalog = []tonkago.BundlePermission{
	{Key: permManage, Label: "Manage AI completely", Description: "All AI functions, usage of all users and limits. Code additionally needs admin rights while the code lock is active."},
	{Key: permProviders, Label: "Manage AI providers", Description: "Set up and test providers, models and API keys."},
	{Key: permTranslate, Label: "Translate with AI", Description: "Translate pages, objects and texts."},
	{Key: permContent, Label: "Write content with AI", Description: "Rewrite, shorten, extend and generate texts and fill pages with content. No code."},
	{Key: permCheck, Label: "Check pages with AI", Description: "Page check and checks of single pages and objects."},
	{Key: permAutomations, Label: "AI automations", Description: "Create, edit and start automations."},
	{Key: permImages, Label: "Edit images with AI", Description: "AI tool in the image editor (saving also needs the save right on the asset)."},
	{Key: permImport, Label: "Load external images with AI", Description: "The page assistant may search free images (Openverse, Wikimedia Commons) or load image addresses from the request and create them as assets with copyright. Also needs the rights to upload and create assets."},
	{Key: permCode, Label: "Write code with AI", Description: "Let the AI create layout, page templates, theme CSS/JS and bricks. Only for admins while the code lock is active."},
}

// anyOf is the permission expression "key or ai.manage" for studio
// declarations (navigation, panels, tools).
func anyOf(permission string) string {
	if permission == permManage {
		return permManage
	}
	return permission + "|" + permManage
}

// hasAI reports whether access holds an AI right (ai.manage includes
// every right).
func hasAI(access bundle.Access, permission string) bool {
	if permission == "" {
		return access.Valid()
	}
	return access.Has(permission) || access.Has(permManage)
}

// featureOf names the usage feature of a right ("translate", "code" …).
func featureOf(permission string) string {
	return strings.TrimPrefix(permission, "ai.")
}

// requiredPermission maps a bundle request to the right it needs. ""
// means any AI right (the plugin guard already demanded one); unknown
// paths need ai.manage, so a new endpoint is closed until mapped.
func requiredPermission(path, method string) string {
	rest := strings.TrimPrefix(path, "/admin/plugins/ai")
	switch {
	case rest == "" || rest == "/" || strings.HasPrefix(rest, "/static/"):
		return ""
	case rest == "/usage" || rest == "/usage/api":
		return "" // own usage; the handler shows other users only to managers
	case strings.HasPrefix(rest, "/usage/"):
		return permManage
	case rest == "/providers" || strings.HasPrefix(rest, "/providers/"):
		return permProviders
	case rest == "/translate" || strings.HasPrefix(rest, "/translate/"):
		return permTranslate
	case rest == "/generate":
		return permContent
	case rest == "/checks" || strings.HasPrefix(rest, "/checks/"):
		return permCheck
	case rest == "/automations" || strings.HasPrefix(rest, "/automations/"):
		return permAutomations
	case strings.HasPrefix(rest, "/images/"):
		return permImages
	case strings.HasPrefix(rest, "/actions/"):
		switch strings.TrimPrefix(rest, "/actions/") {
		case "translate-page", "translate-object":
			return permTranslate
		case "check-page", "check-object":
			return permCheck
		case "rewrite", "correct", "shorten", "expand", "generate", "build-page", "build-page/history":
			return permContent
		case "theme-dev", "theme-dev/history":
			return permCode
		}
	}
	return permManage
}

// authorize checks the right of a bundle request and attaches the usage
// meter. It answers the refusal itself (false = stop).
func (b *aiBundle) authorize(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	permission := requiredPermission(r.URL.Path, r.Method)
	if b.permit != nil { // package tests only (no host, no access)
		if !b.permit(permission) {
			writeActionError(w, http.StatusForbidden, "Keine Berechtigung.")
			return r, false
		}
		return r, true
	}
	access, err := b.requestAccess(r)
	if err != nil {
		writeActionError(w, http.StatusForbidden, "Keine Berechtigung.")
		return r, false
	}
	if (permission == permProviders || permission == permManage) && !access.HasSite(permission, 0) && !access.HasSite(permManage, 0) {
		writeActionError(w, http.StatusForbidden, "Project-wide permission required.")
		return r, false
	}
	if !hasAI(access, permission) {
		writeActionError(w, http.StatusForbidden, "Dafür fehlt das Recht „"+permissionLabel(permission)+"“.")
		return r, false
	}
	if permission == permCode && !access.IsAdmin() && b.codeAdminOnly(r.Context()) {
		writeActionError(w, http.StatusForbidden, "Code mit KI schreiben ist nur für Admins freigegeben (Code-Sperre).")
		return r, false
	}
	feature := featureOf(permission)
	if feature == "" {
		feature = "other"
	}
	return r.WithContext(b.withMeter(r.Context(), access, feature)), true
}

// permissionLabel is the roles-editor label of a right.
func permissionLabel(permission string) string {
	for _, entry := range aiPermissionCatalog {
		if entry.Key == permission {
			return translateLabel("de", entry.Label)
		}
	}
	return permission
}

// can reports whether the caller of r holds an AI right.
func (b *aiBundle) can(r *http.Request, permission string) bool {
	if b.permit != nil {
		return b.permit(permission)
	}
	access, err := b.requestAccess(r)
	return err == nil && hasAI(access, permission)
}

// visibleTabs filters the in-bundle section tabs by the caller's rights.
func visibleTabs(can func(string) bool, tabs []aiTab) []aiTab {
	out := make([]aiTab, 0, len(tabs))
	for _, tab := range tabs {
		if can(requiredPermission(tab.Route, http.MethodGet)) {
			out = append(out, tab)
		}
	}
	return out
}

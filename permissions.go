package tonkagoai

import (
	"net/http"

	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/i18n"
)

// authorize checks the right of a bundle request and attaches the usage
// meter. It answers the refusal itself (false = stop).
func (b *aiBundle) authorize(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	permission := permissions.Required(r.URL.Path, r.Method)
	if b.permit != nil { // package tests only (no host, no access)
		if !b.permit(permission) {
			writeActionError(w, http.StatusForbidden, bundle.Translator(r)("Access denied."))
			return r, false
		}
		return r, true
	}
	access, err := b.requestAccess(r)
	if err != nil {
		writeActionError(w, http.StatusForbidden, bundle.Translator(r)("Access denied."))
		return r, false
	}
	if (permission == permissions.Providers || permission == permissions.Manage) && !access.HasSite(permission, 0) && !access.HasSite(permissions.Manage, 0) {
		writeActionError(w, http.StatusForbidden, bundle.Translator(r)("Project-wide permission required."))
		return r, false
	}
	if !permissions.Has(access, permission) {
		writeActionError(w, http.StatusForbidden, i18n.Format(bundle.Translator(r)("Permission required: {permission}."), map[string]any{"permission": bundle.Translator(r)(permissionLabel(permission))}))
		return r, false
	}
	if permission == permissions.Code && !access.IsAdmin() && b.codeAdminOnly(r.Context()) {
		writeActionError(w, http.StatusForbidden, bundle.Translator(r)("Only admins can write code with AI while the code lock is active."))
		return r, false
	}
	feature := permissions.Feature(permission)
	if feature == "" {
		feature = "other"
	}
	return r.WithContext(b.withMeter(r.Context(), access, feature)), true
}

// permissionLabel is the roles-editor label of a right.
func permissionLabel(permission string) string {
	for _, entry := range permissions.Catalog {
		if entry.Key == permission {
			return entry.Label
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
	return err == nil && permissions.Has(access, permission)
}

// visibleTabs filters the in-bundle section tabs by the caller's rights.
func visibleTabs(can func(string) bool, tabs []aiTab) []aiTab {
	out := make([]aiTab, 0, len(tabs))
	for _, tab := range tabs {
		if can(permissions.Required(tab.Route, http.MethodGet)) {
			out = append(out, tab)
		}
	}
	return out
}

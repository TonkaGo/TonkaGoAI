package permissions

import (
	"net/http"
	"testing"
)

func TestRequiredPermissionMapsEveryEndpoint(t *testing.T) {
	cases := map[string]string{
		"/admin/plugins/ai":                        "",
		"/admin/plugins/ai/static/admin.js":        "",
		"/admin/plugins/ai/usage":                  "",
		"/admin/plugins/ai/usage/api":              "",
		"/admin/plugins/ai/usage/limits":           Manage,
		"/admin/plugins/ai/providers":              Providers,
		"/admin/plugins/ai/providers/api":          Providers,
		"/admin/plugins/ai/translate/status":       Translate,
		"/admin/plugins/ai/generate":               Content,
		"/admin/plugins/ai/checks/run":             Check,
		"/admin/plugins/ai/automations/save":       Automations,
		"/admin/plugins/ai/images/edit":            Images,
		"/admin/plugins/ai/assets/describe":        Content,
		"/admin/plugins/ai/assets/other":           Manage,
		"/admin/plugins/ai/actions/translate-page": Translate,
		"/admin/plugins/ai/actions/check-object":   Check,
		"/admin/plugins/ai/actions/rewrite":        Content,
		"/admin/plugins/ai/actions/build-page":     Content,
		"/admin/plugins/ai/actions/theme-dev":      Code,
		"/admin/plugins/ai/actions/unknown":        Manage,
		"/admin/plugins/ai/something-new":          Manage,
		"/admin/plugins/ai/providersX":             Manage,
	}
	for path, want := range cases {
		if got := Required(path, http.MethodPost); got != want {
			t.Errorf("requiredPermission(%q) = %q, want %q", path, got, want)
		}
	}
}

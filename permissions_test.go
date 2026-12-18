package tonkagoai

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRequiredPermissionMapsEveryEndpoint(t *testing.T) {
	cases := map[string]string{
		"/admin/plugins/ai":                        "",
		"/admin/plugins/ai/static/admin.js":        "",
		"/admin/plugins/ai/usage":                  "",
		"/admin/plugins/ai/usage/api":              "",
		"/admin/plugins/ai/usage/limits":           permManage,
		"/admin/plugins/ai/providers":              permProviders,
		"/admin/plugins/ai/providers/api":          permProviders,
		"/admin/plugins/ai/translate/status":       permTranslate,
		"/admin/plugins/ai/generate":               permContent,
		"/admin/plugins/ai/checks/run":             permCheck,
		"/admin/plugins/ai/automations/save":       permAutomations,
		"/admin/plugins/ai/images/edit":            permImages,
		"/admin/plugins/ai/actions/translate-page": permTranslate,
		"/admin/plugins/ai/actions/check-object":   permCheck,
		"/admin/plugins/ai/actions/rewrite":        permContent,
		"/admin/plugins/ai/actions/build-page":     permContent,
		"/admin/plugins/ai/actions/theme-dev":      permCode,
		"/admin/plugins/ai/actions/unknown":        permManage,
		"/admin/plugins/ai/something-new":          permManage,
		"/admin/plugins/ai/providersX":             permManage,
	}
	for path, want := range cases {
		if got := requiredPermission(path, http.MethodPost); got != want {
			t.Errorf("requiredPermission(%q) = %q, want %q", path, got, want)
		}
	}
	// Every manifest route must map to a known right (or the open set).
	for _, route := range BundleManifest.Routes {
		if !strings.HasPrefix(route.Path, "/admin/plugins/ai") {
			continue
		}
		path := strings.ReplaceAll(strings.ReplaceAll(route.Path, "{id}", "7"), "{token}", strings.Repeat("a", 48))
		if got := requiredPermission(path, route.Method); got == permManage && !strings.HasPrefix(path, "/admin/plugins/ai/usage/") {
			t.Errorf("route %s %s falls back to ai.manage", route.Method, route.Path)
		}
	}
}

func TestAnyOfAndCatalog(t *testing.T) {
	if anyOf(permImages) != "ai.images|ai.manage" || anyOf(permManage) != "ai.manage" {
		t.Fatalf("anyOf = %q / %q", anyOf(permImages), anyOf(permManage))
	}
	if len(aiPermissionCatalog) != len(aiPermissions) {
		t.Fatalf("catalog has %d entries, rights %d", len(aiPermissionCatalog), len(aiPermissions))
	}
	for i, entry := range aiPermissionCatalog {
		if entry.Key != aiPermissions[i] || entry.Label == "" {
			t.Fatalf("catalog entry %d = %+v", i, entry)
		}
	}
	if err := (&aiBundle{}).Integration().Validate(); err != nil {
		t.Fatalf("integration: %v", err)
	}
	// A user with only ai.images sees the image tool and nothing else.
	seen := (&aiBundle{}).Integration().ForUser(func(p string) bool { return p == permImages })
	if len(seen.ImageTools) != 1 || len(seen.WysiwygActions) != 0 || len(seen.DocumentPanels) != 0 || len(seen.ContextMenus) != 0 {
		t.Fatalf("ai.images user sees %+v", seen)
	}
}

func TestEffectiveLimitsPrecedence(t *testing.T) {
	rows := []usageLimit{
		{Scope: "all", Feature: "", Period: "day", MaxTokens: 1000},
		{Scope: "role", SubjectID: 1, Feature: "", Period: "day", MaxTokens: 5000},
		{Scope: "role", SubjectID: 2, Feature: "", Period: "day", MaxTokens: 8000, MaxRequests: 10},
		{Scope: "all", Feature: "images", Period: "month", MaxImages: 20},
		{Scope: "user", SubjectID: 9, Feature: "images", Period: "month"}, // explicitly unlimited
		{Scope: "all", Feature: "", Period: "hour", MaxRequests: 30},
	}
	got := effectiveLimits(rows)
	if len(got) != 2 {
		t.Fatalf("effective = %+v, want hour and day (roles merged)", got)
	}
	hour, day := got[0], got[1]
	if day.Period != "day" || day.Scope != "role" || day.MaxTokens != 8000 || day.MaxRequests != 0 {
		t.Fatalf("day limit = %+v, want role 8000 tokens, requests unlimited (one role has none)", day)
	}
	if hour.Period != "hour" || hour.MaxRequests != 30 {
		t.Fatalf("hour limit = %+v", hour)
	}
}

func TestLimitExceededMessages(t *testing.T) {
	reset := time.Date(2026, 12, 19, 0, 0, 0, 0, time.Local)
	limit := usageLimit{Scope: "all", Feature: "translate", Period: "day", MaxTokens: 50000, MaxImages: 3}
	if msg := limitExceeded(limit, usageTotals{Tokens: 49999, ResetsAt: reset}, false); msg != "" {
		t.Fatalf("below limit refused: %s", msg)
	}
	msg := limitExceeded(limit, usageTotals{Tokens: 50000, ResetsAt: reset}, false)
	if !strings.Contains(msg, "50\u202f000 Tokens pro Tag (Übersetzen)") || !strings.Contains(msg, "19.12.2026 00:00") {
		t.Fatalf("message = %q", msg)
	}
	if msg := limitExceeded(limit, usageTotals{Images: 3, ResetsAt: reset}, false); msg != "" {
		t.Fatalf("image limit applied to a text call: %s", msg)
	}
	if msg := limitExceeded(limit, usageTotals{Images: 3, ResetsAt: reset}, true); !strings.Contains(msg, "3 Bilder") {
		t.Fatalf("image limit message = %q", msg)
	}
}

func TestUsageLimitValidate(t *testing.T) {
	bad := []usageLimit{
		{Scope: "team", Period: "day", MaxTokens: 1},
		{Scope: "role", Period: "day", MaxTokens: 1},
		{Scope: "all", SubjectID: 3, Period: "day", MaxTokens: 1},
		{Scope: "all", Period: "year", MaxTokens: 1},
		{Scope: "all", Period: "day", Feature: "magic", MaxTokens: 1},
		{Scope: "all", Period: "day", MaxTokens: -1},
		{Scope: "all", Period: "day"},
	}
	for _, l := range bad {
		if l.validate() == nil {
			t.Errorf("accepted %+v", l)
		}
	}
	good := []usageLimit{
		{Scope: "all", Period: "day", MaxTokens: 1},
		{Scope: "user", SubjectID: 4, Period: "week"},
		{Scope: "role", SubjectID: 2, Period: "month", Feature: "images", MaxImages: 5},
	}
	for _, l := range good {
		if err := l.validate(); err != nil {
			t.Errorf("rejected %+v: %v", l, err)
		}
	}
}

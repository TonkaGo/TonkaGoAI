package tonkagoai

import (
	"strings"
	"testing"

	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
)

func TestManifestRoutePermissions(t *testing.T) {

	// Every manifest route must map to a known right (or the open set).
	for _, route := range BundleManifest.Routes {
		if !strings.HasPrefix(route.Path, "/admin/plugins/ai") {
			continue
		}
		path := strings.ReplaceAll(strings.ReplaceAll(route.Path, "{id}", "7"), "{token}", strings.Repeat("a", 48))
		if got := permissions.Required(path, route.Method); got == permissions.Manage && !strings.HasPrefix(path, "/admin/plugins/ai/usage/") {
			t.Errorf("route %s %s falls back to ai.manage", route.Method, route.Path)
		}
	}
}

func TestAnyOfAndCatalog(t *testing.T) {
	if permissions.AnyOf(permissions.Images) != "ai.images|ai.manage" || permissions.AnyOf(permissions.Manage) != "ai.manage" {
		t.Fatalf("anyOf = %q / %q", permissions.AnyOf(permissions.Images), permissions.AnyOf(permissions.Manage))
	}
	if len(permissions.Catalog) != len(permissions.All) {
		t.Fatalf("catalog has %d entries, rights %d", len(permissions.Catalog), len(permissions.All))
	}
	for i, entry := range permissions.Catalog {
		if entry.Key != permissions.All[i] || entry.Label == "" {
			t.Fatalf("catalog entry %d = %+v", i, entry)
		}
	}
	if err := (&aiBundle{}).Integration().Validate(); err != nil {
		t.Fatalf("integration: %v", err)
	}
	// A user with only ai.images sees the image tool and nothing else.
	seen := (&aiBundle{}).Integration().ForUser(func(p string) bool { return p == permissions.Images })
	if len(seen.ImageTools) != 1 || len(seen.WysiwygActions) != 0 || len(seen.DocumentPanels) != 0 || len(seen.ContextMenus) != 0 {
		t.Fatalf("ai.images user sees %+v", seen)
	}
}

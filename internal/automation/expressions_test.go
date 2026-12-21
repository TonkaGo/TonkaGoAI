package automation

import (
	"testing"
)

func testScope() ExprScope {
	return ExprScope{
		"trigger": map[string]any{"object": map[string]any{"id": float64(7), "data": map[string]any{
			"title": `Say "hi" <b>now</b>`, "price": "12.5", "tags": []any{"a", "b"},
		}}},
		"nodes": map[string]any{"ki": map[string]any{"text": "Hallo Welt"}},
		"vars":  map[string]any{},
	}
}

// The editor iterates over params and outputs: a nil slice would reach it
// as JSON null and break the canvas for every flow using that node.
func TestCatalogListsAreNeverNil(t *testing.T) {
	for _, nt := range NodeTypes {
		if nt.Params == nil || nt.Outputs == nil {
			t.Errorf("%s: params and outputs must be empty lists, not nil", nt.Type)
		}
	}
}

func TestExpressions(t *testing.T) {
	scope := testScope()
	cases := map[string]string{
		"{{trigger.object.id}}":                     "7",
		"ID {{ trigger.object.id }}!":               "ID 7!",
		"{{nodes.ki.text | upper}}":                 "HALLO WELT",
		"{{trigger.object.data.title | text}}":      `Say "hi" now`,
		"{{trigger.object.data.tags | join:\"-\"}}": "a-b",
		"{{trigger.object.data.tags | length}}":     "2",
		"{{trigger.object.data.tags.1}}":            "b",
		"{{missing.path | default:\"leer\"}}":       "leer",
		"{{nodes.ki.text | truncate:5}}":            "Hallo…",
		"{{\"Grüße aus Zürich\" | slug}}":           "gruesse-aus-zuerich",
		"{{trigger.object.data.tags | first}}":      "a",
	}
	for in, want := range cases {
		if got, _ := ResolveString(in, scope, ExprText); got != want {
			t.Errorf("%s = %q, want %q", in, got, want)
		}
	}
	// JSON params stay valid whatever the value contains.
	got, _ := ResolveString(`{"title": "{{trigger.object.data.title}}", "tags": {{trigger.object.data.tags}}}`, scope, exprJSON)
	if got != `{"title": "Say \"hi\" \u003cb\u003enow\u003c/b\u003e", "tags": ["a","b"]}` {
		t.Errorf("json mode = %s", got)
	}
	tags, _ := ResolveValue("{{trigger.object.data.tags}}", scope)
	if list, ok := tags.([]any); !ok || len(list) != 2 {
		t.Errorf("resolveValue did not keep the list")
	}
}

func TestConditions(t *testing.T) {
	cases := []struct {
		left  any
		op    string
		right string
		want  bool
	}{
		{"Hallo", "equals", "hallo", true},
		{"12.5", "gt", "10", true},
		{"12,5", "lt", "13", true},
		{"", "empty", "", true},
		{[]any{"a", "b"}, "contains", "b", true},
		{"abc123", "regex", `^[a-z]+\d+$`, true},
		{"yes", "is_true", "", true},
		{"x", "not_empty", "", true},
		{"foo", "starts_with", "bar", false},
	}
	for _, c := range cases {
		got, err := EvalCondition(c.left, c.op, c.right, true)
		if err != nil || got != c.want {
			t.Errorf("%v %s %s = %v (%v), want %v", c.left, c.op, c.right, got, err, c.want)
		}
	}
}

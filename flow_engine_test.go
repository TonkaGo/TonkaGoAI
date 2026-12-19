package tonkagoai

import (
	"strings"
	"testing"
	"time"

	"github.com/tonkago/tonkago/bundle"
)

func testScope() exprScope {
	return exprScope{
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
	for _, nt := range flowNodeTypes {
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
		if got, _ := resolveString(in, scope, exprText); got != want {
			t.Errorf("%s = %q, want %q", in, got, want)
		}
	}
	// JSON params stay valid whatever the value contains.
	got, _ := resolveString(`{"title": "{{trigger.object.data.title}}", "tags": {{trigger.object.data.tags}}}`, scope, exprJSON)
	if got != `{"title": "Say \"hi\" \u003cb\u003enow\u003c/b\u003e", "tags": ["a","b"]}` {
		t.Errorf("json mode = %s", got)
	}
	tags, _ := resolveValue("{{trigger.object.data.tags}}", scope)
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
		got, err := evalCondition(c.left, c.op, c.right, true)
		if err != nil || got != c.want {
			t.Errorf("%v %s %s = %v (%v), want %v", c.left, c.op, c.right, got, err, c.want)
		}
	}
}

// The engine follows ports: IF branches, switch cases, loops and the
// error output, without a host (logic and log nodes only).
func TestEngineBranchesAndLoops(t *testing.T) {
	b := &aiBundle{}
	g := &flowGraph{
		Nodes: []flowNode{
			{ID: "s", Type: "trigger.manual"},
			{ID: "set", Type: "logic.set", Params: map[string]string{"assignments": "list = {{trigger.payload.items}}\nlimit = 2"}},
			{ID: "if", Type: "logic.if", Params: map[string]string{"left": "{{vars.limit}}", "operator": "gt", "right": "1"}},
			{ID: "loop", Type: "logic.for_each", Params: map[string]string{"list": "{{vars.list}}"}},
			{ID: "each", Type: "util.log", Params: map[string]string{"message": "item {{index}}={{item}}"}},
			{ID: "done", Type: "util.log", Params: map[string]string{"message": "fertig"}},
			{ID: "no", Type: "util.log", Params: map[string]string{"message": "falsch"}},
			{ID: "sw", Type: "logic.switch", Params: map[string]string{"value": "B", "case1": "a", "case2": "b"}},
			{ID: "b", Type: "logic.set", Params: map[string]string{"assignments": "response = ok-{{nodes.sw.matched}}"}},
		},
		Connections: []flowConnection{
			{From: "s", To: "set"}, {From: "set", To: "if"},
			{From: "if", Port: "true", To: "loop"}, {From: "if", Port: "false", To: "no"},
			{From: "loop", Port: "each", To: "each"}, {From: "loop", Port: "done", To: "done"},
			{From: "done", To: "sw"}, {From: "sw", Port: "case2", To: "b"},
		},
	}
	if msg := validateGraph(g); msg != "" {
		t.Fatal(msg)
	}
	flow := &automationFlow{Name: "t", Graph: g}
	result := b.runGraph(t.Context(), flow, bundle.Access{}, "test", map[string]any{"payload": map[string]any{"items": []any{"x", "y", "z"}}}, 0)
	if result.Status != "ok" {
		t.Fatalf("status %s: %s", result.Status, result.Message)
	}
	var messages []string
	for _, s := range result.Steps {
		if s.Type == "util.log" {
			messages = append(messages, s.Message)
		}
		if s.Node == "no" {
			t.Fatal("false branch ran")
		}
	}
	if strings.Join(messages, "|") != "item 0=x|item 1=y|item 2=z|fertig" {
		t.Fatalf("messages = %v", messages)
	}
	if result.Response != "ok-case2" {
		t.Fatalf("response = %v", result.Response)
	}
}

func TestEngineErrorPortAndStop(t *testing.T) {
	b := &aiBundle{} // no host: data nodes fail
	g := &flowGraph{
		Nodes: []flowNode{
			{ID: "s", Type: "trigger.manual"},
			{ID: "get", Type: "object.get", Params: map[string]string{"object_id": "5"}},
			{ID: "fallback", Type: "util.log", Params: map[string]string{"message": "Fehler: {{nodes.get.error}}"}},
			{ID: "stop", Type: "logic.stop", Params: map[string]string{"status": "ok", "message": "abgebrochen"}},
			{ID: "never", Type: "util.log", Params: map[string]string{"message": "nie"}},
		},
		Connections: []flowConnection{{From: "s", To: "get"}, {From: "get", Port: "error", To: "fallback"}, {From: "fallback", To: "stop"}, {From: "fallback", To: "never"}},
	}
	result := b.runGraph(t.Context(), &automationFlow{Graph: g}, bundle.Access{}, "test", nil, 0)
	if result.Message != "abgebrochen" {
		t.Fatalf("message = %q", result.Message)
	}
	for _, s := range result.Steps {
		if s.Node == "never" {
			t.Fatal("ran after stop")
		}
	}
	// Without an error port the run fails.
	g.Connections = []flowConnection{{From: "s", To: "get"}}
	result = b.runGraph(t.Context(), &automationFlow{Graph: g}, bundle.Access{}, "test", nil, 0)
	if result.Status != "error" {
		t.Fatalf("status = %s", result.Status)
	}
}

func TestScheduleNextRun(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Zurich")
	from := time.Date(2026, 12, 18, 10, 0, 0, 0, loc) // Friday
	if got := nextRun(map[string]string{"every_minutes": "15"}, from); !got.Equal(from.Add(15 * time.Minute)) {
		t.Errorf("interval = %v", got)
	}
	got := nextRun(map[string]string{"mode": "daily", "time": "07:30", "timezone": "Europe/Zurich"}, from)
	if want := time.Date(2026, 12, 19, 7, 30, 0, 0, loc); !got.Equal(want) {
		t.Errorf("daily = %v, want %v", got, want)
	}
	got = nextRun(map[string]string{"mode": "weekly", "time": "07:00", "weekdays": "1", "timezone": "Europe/Zurich"}, from)
	if want := time.Date(2026, 12, 21, 7, 0, 0, 0, loc); !got.Equal(want) {
		t.Errorf("weekly = %v, want %v", got, want)
	}
}

func TestEventMatchingAndLoopGuard(t *testing.T) {
	trigger := &flowNode{Type: "trigger.element", Params: map[string]string{"kind": "object", "actions": "create, save", "path_prefix": "/news"}}
	base := queuedEvent{Kind: "object", Action: "save", Path: "/news/a"}
	if !eventMatches(trigger, 1, base) {
		t.Fatal("matching event refused")
	}
	for name, e := range map[string]queuedEvent{
		"kind":       {Kind: "document", Action: "save", Path: "/news/a"},
		"action":     {Kind: "object", Action: "delete", Path: "/news/a"},
		"path":       {Kind: "object", Action: "save", Path: "/blog/a"},
		"self":       {Kind: "object", Action: "save", Path: "/news/a", OriginFlow: 1, Depth: 1},
		"by flow":    {Kind: "object", Action: "save", Path: "/news/a", OriginFlow: 2, Depth: 1},
		"too nested": {Kind: "object", Action: "save", Path: "/news/a", OriginFlow: 2, Depth: 3},
	} {
		if eventMatches(trigger, 1, e) {
			t.Errorf("%s: matched", name)
		}
	}
	trigger.Params["allow_chain"] = "true"
	if !eventMatches(trigger, 1, queuedEvent{Kind: "object", Action: "save", Path: "/news/a", OriginFlow: 2, Depth: 1}) {
		t.Error("allow_chain did not allow a flow-made change")
	}
}

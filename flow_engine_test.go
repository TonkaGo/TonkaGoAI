package tonkagoai

import (
	"strings"
	"testing"

	"github.com/TonkaGo/TonkaGoAI/internal/automation"
	"github.com/TonkaGo/TonkaGoCore/bundle"
)

// The engine follows ports: IF branches, switch cases, loops and the
// error output, without a host (logic and log nodes only).
func TestEngineBranchesAndLoops(t *testing.T) {
	b := &aiBundle{}
	g := &automation.Graph{
		Nodes: []automation.Node{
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
		Connections: []automation.Connection{
			{From: "s", To: "set"}, {From: "set", To: "if"},
			{From: "if", Port: "true", To: "loop"}, {From: "if", Port: "false", To: "no"},
			{From: "loop", Port: "each", To: "each"}, {From: "loop", Port: "done", To: "done"},
			{From: "done", To: "sw"}, {From: "sw", Port: "case2", To: "b"},
		},
	}
	if msg := automation.ValidateGraph(g); msg != "" {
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
	g := &automation.Graph{
		Nodes: []automation.Node{
			{ID: "s", Type: "trigger.manual"},
			{ID: "get", Type: "object.get", Params: map[string]string{"object_id": "5"}},
			{ID: "fallback", Type: "util.log", Params: map[string]string{"message": "Fehler: {{nodes.get.error}}"}},
			{ID: "stop", Type: "logic.stop", Params: map[string]string{"status": "ok", "message": "abgebrochen"}},
			{ID: "never", Type: "util.log", Params: map[string]string{"message": "nie"}},
		},
		Connections: []automation.Connection{{From: "s", To: "get"}, {From: "get", Port: "error", To: "fallback"}, {From: "fallback", To: "stop"}, {From: "fallback", To: "never"}},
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
	g.Connections = []automation.Connection{{From: "s", To: "get"}}
	result = b.runGraph(t.Context(), &automationFlow{Graph: g}, bundle.Access{}, "test", nil, 0)
	if result.Status != "error" {
		t.Fatalf("status = %s", result.Status)
	}
}

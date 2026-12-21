package automation

import (
	"testing"
)

func TestEventMatchingAndLoopGuard(t *testing.T) {
	trigger := &Node{Type: "trigger.element", Params: map[string]string{"kind": "object", "actions": "create, save", "path_prefix": "/news"}}
	base := QueuedEvent{Kind: "object", Action: "save", Path: "/news/a"}
	if !EventMatches(trigger, 1, base) {
		t.Fatal("matching event refused")
	}
	for name, e := range map[string]QueuedEvent{
		"kind":       {Kind: "document", Action: "save", Path: "/news/a"},
		"action":     {Kind: "object", Action: "delete", Path: "/news/a"},
		"path":       {Kind: "object", Action: "save", Path: "/blog/a"},
		"self":       {Kind: "object", Action: "save", Path: "/news/a", OriginFlow: 1, Depth: 1},
		"by flow":    {Kind: "object", Action: "save", Path: "/news/a", OriginFlow: 2, Depth: 1},
		"too nested": {Kind: "object", Action: "save", Path: "/news/a", OriginFlow: 2, Depth: 3},
	} {
		if EventMatches(trigger, 1, e) {
			t.Errorf("%s: matched", name)
		}
	}
	trigger.Params["allow_chain"] = "true"
	if !EventMatches(trigger, 1, QueuedEvent{Kind: "object", Action: "save", Path: "/news/a", OriginFlow: 2, Depth: 1}) {
		t.Error("allow_chain did not allow a flow-made change")
	}
}

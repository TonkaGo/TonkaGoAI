package tonkagoai

import (
	"testing"

	"github.com/TonkaGo/TonkaGoAI/internal/automation"
	"github.com/TonkaGo/TonkaGoCore"
)

func TestEventTriggerMatching(t *testing.T) {
	trigger := &automation.Node{Type: "trigger.event", Params: map[string]string{"events": "form.submitted, custom.order.*"}}
	cases := []struct {
		event automation.QueuedEvent
		want  bool
	}{
		{automation.QueuedEvent{Name: "form.submitted"}, true},
		{automation.QueuedEvent{Name: "custom.order.paid"}, true},
		{automation.QueuedEvent{Name: "custom.newsletter"}, false},
		{automation.QueuedEvent{Name: "form.submitted", Depth: 1}, false},      // chain off
		{automation.QueuedEvent{Name: "form.submitted", OriginFlow: 9}, false}, // never itself
	}
	for _, c := range cases {
		if got := automation.EventMatches(trigger, 9, c.event); got != c.want {
			t.Errorf("%+v: got %v", c.event, got)
		}
	}
	trigger.Params["allow_chain"] = "true"
	if !automation.EventMatches(trigger, 9, automation.QueuedEvent{Name: "form.submitted", Depth: 1}) {
		t.Fatal("allow_chain ignored")
	}
	element := &automation.Node{Type: "trigger.element", Params: map[string]string{"kind": "object", "actions": "save"}}
	if !automation.EventMatches(element, 1, automation.QueuedEvent{Name: "object.save", Kind: "object", Action: "save"}) {
		t.Fatal("element trigger no longer matches bus events")
	}
}

func TestEventPatternsAndIndex(t *testing.T) {
	for _, ok := range []string{"*", "form.submitted", "custom.*", "custom.order.*"} {
		if !automation.ValidEventPattern(ok) {
			t.Errorf("%s rejected", ok)
		}
	}
	for _, bad := range []string{"security.login", "security.*", "Form.x", "a..b", "x.*.y"} {
		if automation.ValidEventPattern(bad) {
			t.Errorf("%s accepted", bad)
		}
	}
	if kind, action := elementParts(tonkago.Event{Name: "asset.move", Kind: "asset"}); kind != "asset" || action != "move" {
		t.Fatalf("elementParts: %s %s", kind, action)
	}
	if kind, _ := elementParts(tonkago.Event{Name: "form.submitted"}); kind != "" {
		t.Fatal("form event read as element event")
	}
	var index triggerIndex
	index.set(map[string]bool{"object:save": true}, []string{"custom.*"})
	if !index.wants("object.save", "object", "save") || !index.wants("custom.x", "", "") || index.wants("page.not_found", "", "") {
		t.Fatal("trigger index wrong")
	}
	if flowFromOrigin(flowOriginName(42)) != 42 || flowFromOrigin("core") != 0 {
		t.Fatal("origin round trip")
	}
	// The mark of an AI step survives in the origin, once.
	ctx := markAfterAI(markAfterAI(tonkago.WithEventOrigin(t.Context(), flowOriginName(42), 2)))
	if origin, depth := tonkago.EventOrigin(ctx); origin != "ai.flow:42:ai" || depth != 2 || flowFromOrigin(origin) != 42 {
		t.Fatalf("marked origin = %q, depth %d", origin, depth)
	}
	if origin, _ := tonkago.EventOrigin(markAfterAI(t.Context())); origin != "" {
		t.Fatalf("origin outside a flow = %q", origin)
	}
}

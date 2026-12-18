package tonkagoai

import (
	"testing"

	"github.com/tonkago/tonkago"
)

func TestEventTriggerMatching(t *testing.T) {
	trigger := &flowNode{Type: "trigger.event", Params: map[string]string{"events": "form.submitted, custom.order.*"}}
	cases := []struct {
		event queuedEvent
		want  bool
	}{
		{queuedEvent{Name: "form.submitted"}, true},
		{queuedEvent{Name: "custom.order.paid"}, true},
		{queuedEvent{Name: "custom.newsletter"}, false},
		{queuedEvent{Name: "form.submitted", Depth: 1}, false},      // chain off
		{queuedEvent{Name: "form.submitted", OriginFlow: 9}, false}, // never itself
	}
	for _, c := range cases {
		if got := eventMatches(trigger, 9, c.event); got != c.want {
			t.Errorf("%+v: got %v", c.event, got)
		}
	}
	trigger.Params["allow_chain"] = "true"
	if !eventMatches(trigger, 9, queuedEvent{Name: "form.submitted", Depth: 1}) {
		t.Fatal("allow_chain ignored")
	}
	element := &flowNode{Type: "trigger.element", Params: map[string]string{"kind": "object", "actions": "save"}}
	if !eventMatches(element, 1, queuedEvent{Name: "object.save", Kind: "object", Action: "save"}) {
		t.Fatal("element trigger no longer matches bus events")
	}
}

func TestEventPatternsAndIndex(t *testing.T) {
	for _, ok := range []string{"*", "form.submitted", "custom.*", "custom.order.*"} {
		if !validEventPattern(ok) {
			t.Errorf("%s rejected", ok)
		}
	}
	for _, bad := range []string{"security.login", "security.*", "Form.x", "a..b", "x.*.y"} {
		if validEventPattern(bad) {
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
}

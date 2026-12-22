package automation

import (
	"strings"

	"github.com/TonkaGo/TonkaGoCore"
)

const MaxChainDepth = 3

type QueuedEvent struct {
	ID         int64
	Name       string
	Data       map[string]any
	Kind       string
	Action     string
	ElementID  int64
	Path       string
	ActorID    int64
	OriginFlow int64
	Depth      int
	AfterAI    bool // changed by a flow after an AI step
}

// EventMatches applies the static trigger filters (kind, action, path,
// chain rules); class and field filters need the element and run later.
func EventMatches(trigger *Node, flowID int64, event QueuedEvent) bool {
	switch trigger.Type {
	case "trigger.element":
		if trigger.Params["kind"] != event.Kind {
			return false
		}
		matched := false
		for _, action := range SplitList(trigger.Params["actions"]) {
			if action == event.Action {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	case "trigger.event":
		if event.Name == "" || !tonkago.MatchEventPattern(trigger.Params["events"], event.Name) {
			return false
		}
	default:
		return false
	}
	if prefix := strings.TrimSpace(trigger.Params["path_prefix"]); prefix != "" && !strings.HasPrefix(event.Path, prefix) {
		return false
	}
	if event.OriginFlow == flowID {
		return false // a flow never triggers itself
	}
	if event.Depth > 0 && trigger.Params["allow_chain"] != "true" {
		return false
	}
	return event.Depth < MaxChainDepth
}

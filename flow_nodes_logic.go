package tonkagoai

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/TonkaGo/TonkaGoAI/internal/automation"
	"github.com/TonkaGo/TonkaGoAI/internal/textutil"
)

// Nodes that decide, set variables, wait or log.

func (b *aiBundle) nodeLogicIf(_ context.Context, s *runState, node *automation.Node, p map[string]string) (map[string]any, []string, error) {
	left, err := automation.ResolveValue(node.Params["left"], s.scope)
	if err != nil {
		return nil, nil, err
	}
	ok, err := automation.EvalCondition(left, p["operator"], p["right"], p["ignore_case"] != "false")
	if err != nil {
		return nil, nil, err
	}
	out := map[string]any{"result": ok}
	if node.Type == "logic.filter" {
		if !ok {
			out["message"] = "Condition not met, branch ends"
			return out, nil, nil
		}
		return out, mainPort, nil
	}
	if ok {
		return out, []string{automation.PortTrue}, nil
	}
	return out, []string{automation.PortFalse}, nil
}

func (b *aiBundle) nodeLogicSwitch(_ context.Context, s *runState, node *automation.Node, p map[string]string) (map[string]any, []string, error) {
	resolved, err := automation.ResolveValue(node.Params["value"], s.scope)
	if err != nil {
		return nil, nil, err
	}
	value := automation.Stringify(resolved)
	for _, c := range []string{"case1", "case2", "case3", "case4"} {
		if want, ok := p[c]; ok && want != "" && strings.EqualFold(strings.TrimSpace(want), strings.TrimSpace(value)) {
			return map[string]any{"value": value, "matched": c}, []string{c}, nil
		}
	}
	return map[string]any{"value": value, "matched": "default"}, []string{"default"}, nil
}

func (b *aiBundle) nodeLogicSet(_ context.Context, s *runState, node *automation.Node, _ map[string]string) (map[string]any, []string, error) {
	vars := s.scope["vars"].(map[string]any)
	set := map[string]any{}
	for line := range strings.SplitSeq(node.Params["assignments"], "\n") {
		name, expr, ok := strings.Cut(line, "=")
		name = strings.TrimSpace(name)
		if !ok || name == "" {
			continue
		}
		if !automation.ValidNodeID(name) {
			return nil, nil, fmt.Errorf("invalid variable name %q", name)
		}
		value, err := automation.ResolveValue(strings.TrimSpace(expr), s.scope)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", name, err)
		}
		if err := s.keep("vars."+name, value); err != nil {
			return nil, nil, err
		}
		vars[name] = value
		set[name] = value
	}
	return map[string]any{"vars": set}, mainPort, nil
}

func (b *aiBundle) nodeLogicWait(ctx context.Context, s *runState, _ *automation.Node, p map[string]string) (map[string]any, []string, error) {
	seconds, _ := strconv.Atoi(p["seconds"])
	if seconds < 0 {
		seconds = 0
	}
	if seconds > 30 {
		seconds = 30
	}
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-time.After(time.Duration(seconds) * time.Second):
	}
	return map[string]any{"message": fmt.Sprintf("Waited %d s", seconds)}, mainPort, nil
}

func (b *aiBundle) nodeLogicStop(_ context.Context, s *runState, _ *automation.Node, p map[string]string) (map[string]any, []string, error) {
	s.status = textutil.FirstNonEmpty(p["status"], "ok")
	s.message = textutil.FirstNonEmpty(p["message"], "Run ended")
	return nil, nil, errStopRun
}

func (b *aiBundle) nodeUtilLog(_ context.Context, _ *runState, _ *automation.Node, p map[string]string) (map[string]any, []string, error) {
	return map[string]any{"message": textutil.TruncateRunes(p["message"], 500)}, mainPort, nil
}

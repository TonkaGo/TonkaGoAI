package tonkagoai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/tonkago/tonkago"
	"github.com/tonkago/tonkago/bundle"
	"github.com/tonkago/tonkago/site"
)

// Flow engine: runs a validated graph depth-first from its trigger.
// Each node receives its params with {{expressions}} resolved against
// the run scope (trigger data, outputs of earlier nodes, variables,
// loop item), returns an output map (stored as nodes.<id>) and the
// output port(s) to follow. Every node execution is logged per run.

const (
	maxExecutedNodes = 500
	maxLoopItems     = 200
	runTimeout       = 5 * time.Minute
	maxRunsKept      = 100
)

// runStep is one entry of the per-node run log.
type runStep struct {
	Node    string `json:"node"`
	Type    string `json:"type"`
	Name    string `json:"name,omitempty"`
	Status  string `json:"status"` // ok | error | skipped
	Port    string `json:"port,omitempty"`
	Ms      int64  `json:"ms"`
	Message string `json:"message,omitempty"`
	Output  any    `json:"output,omitempty"`
	Index   *int   `json:"index,omitempty"`
}

// runResult is what a run reports back (API, webhook, run log).
type runResult struct {
	RunID    int64     `json:"run_id,omitempty"`
	Status   string    `json:"status"`
	Message  string    `json:"message"`
	Steps    []runStep `json:"steps"`
	Response any       `json:"response,omitempty"`
}

type runState struct {
	b        *aiBundle
	access   bundle.Access
	flow     *automationFlow
	graph    *flowGraph
	scope    exprScope
	steps    []runStep
	executed int
	stopped  bool
	status   string
	message  string
	failed   bool
	index    *int
	sizes    map[string]int // stored bytes by node and variable
	stored   int
}

// maxStoredBytes bounds what the steps of one run keep in memory.
const maxStoredBytes = 32 << 20

// keep accounts the stored output of a node or a variable.
func (s *runState) keep(key string, value any) error {
	size, ok := valueSize(value, maxStoredBytes)
	if s.sizes == nil {
		s.sizes = map[string]int{}
	}
	s.stored += size - s.sizes[key]
	s.sizes[key] = size
	if !ok || s.stored > maxStoredBytes {
		return fmt.Errorf("Der Lauf speichert mehr als %d MB – Ablauf abgebrochen", maxStoredBytes>>20)
	}
	return nil
}

// errStopRun ends a run from logic.stop.
var errStopRun = errors.New("stop")

// flowOrigin travels in the context of every host call a flow makes, so
// the after hook can tell flow-made changes apart (loop protection).
type flowOrigin struct {
	FlowID int64
	Depth  int
}

type flowOriginKey struct{}

func withFlowOrigin(ctx context.Context, origin flowOrigin) context.Context {
	// The host bus stamps events caused by this run with the same
	// origin, so their depth bounds chains across the bus too.
	ctx = tonkago.WithEventOrigin(ctx, flowOriginName(origin.FlowID), origin.Depth)
	return context.WithValue(ctx, flowOriginKey{}, origin)
}

// flowOriginName is the bus origin of a flow run ("ai.flow:<id>").
func flowOriginName(flowID int64) string {
	return "ai.flow:" + strconv.FormatInt(flowID, 10)
}

// flowFromOrigin parses flowOriginName (0 = not a flow).
func flowFromOrigin(origin string) int64 {
	id, err := strconv.ParseInt(strings.TrimPrefix(origin, "ai.flow:"), 10, 64)
	if err != nil || !strings.HasPrefix(origin, "ai.flow:") {
		return 0
	}
	return id
}

func originFrom(ctx context.Context) (flowOrigin, bool) {
	origin, ok := ctx.Value(flowOriginKey{}).(flowOrigin)
	return origin, ok
}

// runGraph executes a flow and records the run. mode is manual, test,
// schedule, event or webhook; trigger is the trigger output.
func (b *aiBundle) runGraph(ctx context.Context, flow *automationFlow, access bundle.Access, mode string, trigger map[string]any, depth int) runResult {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	ctx = withFlowOrigin(ctx, flowOrigin{FlowID: flow.ID, Depth: depth + 1})
	// Provider calls of the flow count (and are limited) as the owner's
	// automation usage.
	ctx = b.withMeter(ctx, access, featureOf(permAutomations))
	graph := flow.Graph
	if graph == nil {
		graph = legacyGraph(flow.TriggerType, flow.TriggerData, flow.Steps)
	}
	if trigger == nil {
		trigger = map[string]any{}
	}
	now := time.Now()
	state := &runState{
		b: b, access: access, flow: flow, graph: graph, status: "ok",
		scope: exprScope{
			"trigger": trigger,
			"nodes":   map[string]any{},
			"vars":    map[string]any{},
			"flow":    map[string]any{"id": float64(flow.ID), "name": flow.Name},
			"now": map[string]any{
				"iso": now.Format(time.RFC3339), "date": now.Format("2006-01-02"), "time": now.Format("15:04"),
				"year": float64(now.Year()), "month": float64(now.Month()), "day": float64(now.Day()),
				"weekday": float64(isoWeekday(now)), "unix": float64(now.Unix()),
				"de": now.Format("02.01.2006"),
			},
		},
	}
	runID := b.startRunRecord(ctx, flow.ID, mode, trigger)
	if msg := validateGraph(graph); msg != "" {
		state.status, state.message = "error", msg
	} else if root := graph.trigger(); root != nil {
		state.scope["nodes"].(map[string]any)[root.ID] = trigger
		state.steps = append(state.steps, runStep{Node: root.ID, Type: root.Type, Name: root.Name, Status: "ok", Port: portMain, Output: previewValue(trigger)})
		if err := state.follow(ctx, root.ID, portMain); err != nil && !errors.Is(err, errStopRun) {
			state.status = "error"
			state.message = err.Error()
		}
	}
	if state.failed && state.status == "ok" {
		state.status = "warning"
	}
	if state.message == "" {
		state.message = state.summary()
	}
	result := runResult{RunID: runID, Status: state.status, Message: truncateRunes(state.message, 500), Steps: state.steps}
	if response, ok := state.scope["vars"].(map[string]any)["response"]; ok {
		if _, fits := valueSize(response, maxExprBytes); fits {
			result.Response = response
		}
	}
	b.finishRunRecord(context.WithoutCancel(ctx), flow, runID, result)
	return result
}

func (s *runState) summary() string {
	var notes []string
	for _, step := range s.steps[1:] {
		if step.Message != "" {
			notes = append(notes, step.Message)
		}
		if len(notes) >= 4 {
			break
		}
	}
	if len(notes) == 0 {
		return fmt.Sprintf("%d Schritte ausgeführt", len(s.steps))
	}
	return strings.Join(notes, " · ")
}

// follow runs every node connected to one output port of a node.
func (s *runState) follow(ctx context.Context, id, port string) error {
	for _, next := range s.graph.outgoing(id, port) {
		if err := s.visit(ctx, next); err != nil {
			return err
		}
		if s.stopped {
			return errStopRun
		}
	}
	return nil
}

func (s *runState) visit(ctx context.Context, id string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("Zeitlimit des Laufs erreicht")
	}
	s.executed++
	if s.executed > maxExecutedNodes {
		return fmt.Errorf("mehr als %d Schritte in einem Lauf – Ablauf abgebrochen", maxExecutedNodes)
	}
	node := s.graph.node(id)
	if node == nil {
		return fmt.Errorf("Knoten %q fehlt", id)
	}
	nt, _ := lookupNodeType(node.Type)
	if node.Disabled {
		s.log(runStep{Node: node.ID, Type: node.Type, Name: node.Name, Status: "skipped", Message: ""})
		if len(nt.Outputs) > 0 {
			return s.follow(ctx, id, nt.Outputs[0])
		}
		return nil
	}
	params := make(map[string]string, len(node.Params))
	for _, p := range nt.Params {
		if p.Default != "" {
			params[p.Key] = p.Default
		}
	}
	var resolveErr error
	for key, value := range node.Params {
		if strings.TrimSpace(value) == "" {
			continue
		}
		if node.Type == "logic.set" && key == "assignments" {
			continue // resolved line by line
		}
		if params[key], resolveErr = resolveString(value, s.scope, paramMode(key)); resolveErr != nil {
			break
		}
	}
	started := time.Now()

	if node.Type == "logic.for_each" && resolveErr == nil {
		return s.runLoop(ctx, node, started)
	}

	var output map[string]any
	var ports []string
	err := resolveErr
	if err == nil {
		output, ports, err = s.b.runNode(ctx, s, node, params)
	}
	step := runStep{Node: node.ID, Type: node.Type, Name: node.Name, Ms: time.Since(started).Milliseconds()}
	nodes := s.scope["nodes"].(map[string]any)
	if errors.Is(err, errStopRun) {
		step.Status = s.status
		step.Message = s.message
		s.log(step)
		s.stopped = true
		return errStopRun
	}
	if err != nil {
		step.Status = "error"
		step.Message = err.Error()
		s.log(step)
		nodes[node.ID] = map[string]any{"error": err.Error()}
		if targets := s.graph.outgoing(id, portError); len(targets) > 0 {
			s.failed = true
			return s.follow(ctx, id, portError)
		}
		if node.ContinueOnError {
			s.failed = true
			return s.follow(ctx, id, portMain)
		}
		return fmt.Errorf("%s: %v", nodeTitle(node, nt), err)
	}
	if output == nil {
		output = map[string]any{}
	}
	if err := s.keep(node.ID, output); err != nil {
		return err
	}
	nodes[node.ID] = output
	step.Status = "ok"
	step.Port = strings.Join(ports, ",")
	if msg, ok := output["message"].(string); ok {
		step.Message = msg
	}
	step.Output = previewValue(output)
	s.log(step)
	for _, port := range ports {
		if err := s.follow(ctx, id, port); err != nil {
			return err
		}
	}
	return nil
}

func (s *runState) log(step runStep) {
	step.Index = s.index
	if len(s.steps) < maxExecutedNodes+10 {
		s.steps = append(s.steps, step)
	}
}

// runLoop runs the "each" branch for every list item, then "done".
func (s *runState) runLoop(ctx context.Context, node *flowNode, started time.Time) error {
	value, err := resolveValue(node.Params["list"], s.scope)
	if err != nil {
		return err
	}
	list := toList(value)
	limit := maxLoopItems
	count, err := resolveString(node.Params["max"], s.scope, exprText)
	if err != nil {
		return err
	}
	if n, err := strconv.Atoi(strings.TrimSpace(count)); err == nil && n > 0 && n < limit {
		limit = n
	}
	if len(list) > limit {
		list = list[:limit]
	}
	nodes := s.scope["nodes"].(map[string]any)
	result := map[string]any{"count": float64(len(list)), "items": list}
	if err := s.keep(node.ID, result); err != nil {
		return err
	}
	nodes[node.ID] = result
	s.log(runStep{Node: node.ID, Type: node.Type, Name: node.Name, Status: "ok", Port: portEach,
		Ms: time.Since(started).Milliseconds(), Message: fmt.Sprintf("%d Elemente", len(list))})
	previousItem, previousIndex, previousLogIndex := s.scope["item"], s.scope["index"], s.index
	for i, item := range list {
		idx := i
		s.scope["item"] = item
		s.scope["index"] = float64(i)
		s.index = &idx
		if err := s.follow(ctx, node.ID, portEach); err != nil {
			s.scope["item"], s.scope["index"], s.index = previousItem, previousIndex, previousLogIndex
			return err
		}
	}
	s.scope["item"], s.scope["index"], s.index = previousItem, previousIndex, previousLogIndex
	return s.follow(ctx, node.ID, portDone)
}

func toList(v any) []any {
	switch t := v.(type) {
	case []any:
		return t
	case nil:
		return nil
	case string:
		trimmed := strings.TrimSpace(t)
		if strings.HasPrefix(trimmed, "[") {
			var list []any
			if json.Unmarshal([]byte(trimmed), &list) == nil {
				return list
			}
		}
		var out []any
		for _, part := range splitList(t) {
			out = append(out, part)
		}
		return out
	default:
		return []any{t}
	}
}

// paramMode says how values are inserted into a param.
func paramMode(key string) exprMode {
	switch {
	case isJSONParam(key):
		return exprJSON
	case key == "recipients":
		return exprRecipients
	case key == "headers":
		return exprLines
	}
	return exprText
}

func isJSONParam(key string) bool {
	return strings.HasSuffix(key, "_json") || key == "body"
}

// previewValue bounds what the run log stores per node.
func previewValue(v any) any {
	if _, ok := valueSize(v, maxStoredBytes); !ok {
		return map[string]any{"_truncated": true, "preview": ""}
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	if len(raw) <= 8*1024 {
		var out any
		_ = json.Unmarshal(raw, &out)
		return out
	}
	return map[string]any{"_truncated": true, "preview": string(raw[:4*1024]) + "…"}
}

func truncateRunes(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}

// --- node execution ----------------------------------------------------

func (b *aiBundle) runNode(ctx context.Context, s *runState, node *flowNode, p map[string]string) (map[string]any, []string, error) {
	main := []string{portMain}
	access := s.access
	switch node.Type {
	case "logic.if", "logic.filter":
		left, err := resolveValue(node.Params["left"], s.scope)
		if err != nil {
			return nil, nil, err
		}
		ok, err := evalCondition(left, p["operator"], p["right"], p["ignore_case"] != "false")
		if err != nil {
			return nil, nil, err
		}
		out := map[string]any{"result": ok}
		if node.Type == "logic.filter" {
			if !ok {
				out["message"] = "Bedingung nicht erfüllt – Zweig endet"
				return out, nil, nil
			}
			return out, main, nil
		}
		if ok {
			return out, []string{portTrue}, nil
		}
		return out, []string{portFalse}, nil
	case "logic.switch":
		resolved, err := resolveValue(node.Params["value"], s.scope)
		if err != nil {
			return nil, nil, err
		}
		value := stringify(resolved)
		for _, c := range []string{"case1", "case2", "case3", "case4"} {
			if want, ok := p[c]; ok && want != "" && strings.EqualFold(strings.TrimSpace(want), strings.TrimSpace(value)) {
				return map[string]any{"value": value, "matched": c}, []string{c}, nil
			}
		}
		return map[string]any{"value": value, "matched": "default"}, []string{"default"}, nil
	case "logic.set":
		vars := s.scope["vars"].(map[string]any)
		set := map[string]any{}
		for _, line := range strings.Split(node.Params["assignments"], "\n") {
			name, expr, ok := strings.Cut(line, "=")
			name = strings.TrimSpace(name)
			if !ok || name == "" {
				continue
			}
			if !nodeIDPattern.MatchString(name) {
				return nil, nil, fmt.Errorf("ungültiger Variablenname %q", name)
			}
			value, err := resolveValue(strings.TrimSpace(expr), s.scope)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", name, err)
			}
			if err := s.keep("vars."+name, value); err != nil {
				return nil, nil, err
			}
			vars[name] = value
			set[name] = value
		}
		return map[string]any{"vars": set}, main, nil
	case "logic.wait":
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
		return map[string]any{"message": fmt.Sprintf("%d s gewartet", seconds)}, main, nil
	case "logic.stop":
		s.status = firstNonEmpty(p["status"], "ok")
		s.message = firstNonEmpty(p["message"], "Lauf beendet")
		return nil, nil, errStopRun
	case "util.log":
		return map[string]any{"message": truncateRunes(p["message"], 500)}, main, nil
	}

	if b.host == nil {
		return nil, nil, errNoHost
	}
	switch node.Type {
	case "object.get":
		id, err := requireID(p, "object_id")
		if err != nil {
			return nil, nil, err
		}
		obj, err := b.host.GetObject(ctx, access, id)
		if err != nil || obj == nil {
			return nil, nil, fmt.Errorf("Objekt %d nicht gefunden", id)
		}
		return map[string]any{"object": objectMap(obj)}, main, nil
	case "object.list":
		filter := bundle.ObjectFilter{ClassKey: p["class_key"], Query: p["query"], PerPage: boundedLimit(p["limit"], 20, 100)}
		if v := p["published"]; v == "true" || v == "false" {
			published := v == "true"
			filter.Published = &published
		}
		if v := parseID(p["parent_id"]); v > 0 {
			filter.ParentID = &v
		}
		if minutes, _ := strconv.Atoi(p["created_since_minutes"]); minutes > 0 {
			filter.CreatedSince = time.Now().Add(-time.Duration(minutes) * time.Minute)
		}
		page, err := b.host.ListObjects(ctx, access, filter)
		if err != nil {
			return nil, nil, err
		}
		items := make([]any, 0, len(page.Items))
		for i := range page.Items {
			items = append(items, objectMap(&page.Items[i]))
		}
		out := map[string]any{"items": items, "total": float64(page.Total), "message": fmt.Sprintf("%d Objekte gefunden", page.Total)}
		if len(items) > 0 {
			out["first"] = items[0]
		}
		return out, main, nil
	case "object.create":
		data, err := jsonObjectParam(p, "data_json")
		if err != nil {
			return nil, nil, err
		}
		var parentID *int64
		if v := parseID(p["parent_id"]); v > 0 {
			parentID = &v
		} else if path := strings.TrimSpace(p["folder_path"]); path != "" {
			folder, err := b.host.EnsureFolder(ctx, access, path)
			if err != nil {
				return nil, nil, fmt.Errorf("Ordner %s: %w", path, err)
			}
			parentID = &folder
		}
		key := strings.TrimSpace(p["key"])
		if key == "" {
			return nil, nil, fmt.Errorf("Schlüssel fehlt")
		}
		created, err := b.host.CreateObject(ctx, access, bundle.NewObject{
			ParentID: parentID, Key: key, ClassKey: p["class_key"], Data: data, Published: p["published"] == "true",
		})
		if err != nil {
			return nil, nil, err
		}
		return map[string]any{"id": float64(created.ID), "key": created.Key, "path": created.Path,
			"message": fmt.Sprintf("Objekt %s angelegt (ID %d)", created.Path, created.ID)}, main, nil
	case "object.update", "object.set_field":
		id, err := requireID(p, "object_id")
		if err != nil {
			return nil, nil, err
		}
		var data map[string]any
		merge := true
		if node.Type == "object.set_field" {
			field := strings.TrimSpace(p["field"])
			if field == "" {
				return nil, nil, fmt.Errorf("Feld fehlt")
			}
			value, err := resolveValue(node.Params["value"], s.scope)
			if err != nil {
				return nil, nil, err
			}
			data = map[string]any{field: value}
		} else {
			data, err = jsonObjectParam(p, "data_json")
			if err != nil {
				return nil, nil, err
			}
			merge = p["merge"] != "false"
		}
		if merge {
			obj, err := b.host.GetObject(ctx, access, id)
			if err != nil || obj == nil {
				return nil, nil, fmt.Errorf("Objekt %d nicht gefunden", id)
			}
			merged := map[string]any{}
			for k, v := range obj.Data {
				merged[k] = v
			}
			for k, v := range data {
				merged[k] = v
			}
			data = merged
		}
		if err := b.host.UpdateObject(ctx, access, id, data); err != nil {
			return nil, nil, err
		}
		return map[string]any{"id": float64(id), "message": fmt.Sprintf("Objekt %d gespeichert", id)}, main, nil
	case "object.publish":
		id, err := requireID(p, "object_id")
		if err != nil {
			return nil, nil, err
		}
		if p["published"] == "false" {
			if err := b.host.UnpublishObject(ctx, access, id); err != nil {
				return nil, nil, err
			}
			return map[string]any{"message": fmt.Sprintf("Objekt %d zurückgezogen", id)}, main, nil
		}
		if err := b.host.PublishObject(ctx, access, id); err != nil {
			return nil, nil, err
		}
		return map[string]any{"message": fmt.Sprintf("Objekt %d veröffentlicht", id)}, main, nil
	case "object.delete":
		id, err := requireID(p, "object_id")
		if err != nil {
			return nil, nil, err
		}
		if err := b.host.DeleteObject(ctx, access, id); err != nil {
			return nil, nil, err
		}
		return map[string]any{"message": fmt.Sprintf("Objekt %d im Papierkorb", id)}, main, nil
	case "object.translate":
		id, err := requireID(p, "object_id")
		if err != nil {
			return nil, nil, err
		}
		obj, err := b.host.GetObject(ctx, access, id)
		if err != nil || obj == nil {
			return nil, nil, fmt.Errorf("Objekt %d nicht gefunden", id)
		}
		changed, err := b.translateObjectData(ctx, obj.Data)
		if err != nil {
			return nil, nil, err
		}
		if changed > 0 {
			if err := b.host.UpdateObject(ctx, access, obj.ID, obj.Data); err != nil {
				return nil, nil, err
			}
		}
		return map[string]any{"changed": float64(changed), "message": fmt.Sprintf("%d Felder übersetzt", changed)}, main, nil
	case "folder.ensure":
		path := strings.TrimSpace(p["path"])
		if !strings.HasPrefix(path, "/") {
			return nil, nil, fmt.Errorf("Pfad muss mit / beginnen")
		}
		id, err := b.host.EnsureFolder(ctx, access, path)
		if err != nil {
			return nil, nil, err
		}
		return map[string]any{"id": float64(id), "path": path}, main, nil
	case "document.get":
		id, err := requireID(p, "document_id")
		if err != nil {
			return nil, nil, err
		}
		doc, err := b.host.GetDocument(ctx, access, id)
		if err != nil || doc == nil {
			return nil, nil, fmt.Errorf("Seite %d nicht gefunden", id)
		}
		editables, err := b.host.DocumentEditables(ctx, access, id)
		if err != nil {
			return nil, nil, err
		}
		list := make([]any, 0, len(editables))
		var text []string
		for _, e := range editables {
			list = append(list, map[string]any{"name": e.Name, "type": e.Type, "data": e.Data})
			switch e.Type {
			case "input", "text", "textarea", "wysiwyg":
				if t, ok := e.Data["text"].(string); ok && strings.TrimSpace(t) != "" {
					text = append(text, htmlToText(t))
				}
			}
		}
		return map[string]any{"document": documentMap(doc), "editables": list, "text": strings.Join(text, "\n\n")}, main, nil
	case "document.list":
		filter := bundle.DocumentFilter{Type: flowDocumentType(p["type"]), PathPrefix: p["path_prefix"], Language: p["language"], Query: p["query"], PerPage: boundedLimit(p["limit"], 20, 200)}
		if v := p["published"]; v == "true" || v == "false" {
			published := v == "true"
			filter.Published = &published
		}
		if minutes, _ := strconv.Atoi(p["updated_since_minutes"]); minutes > 0 {
			filter.UpdatedSince = time.Now().Add(-time.Duration(minutes) * time.Minute)
		}
		page, err := b.host.ListDocuments(ctx, access, filter)
		if err != nil {
			return nil, nil, err
		}
		items := make([]any, 0, len(page.Items))
		for i := range page.Items {
			items = append(items, documentMap(&page.Items[i]))
		}
		out := map[string]any{"items": items, "total": float64(page.Total), "message": fmt.Sprintf("%d Seiten gefunden", page.Total)}
		if len(items) > 0 {
			out["first"] = items[0]
		}
		return out, main, nil
	case "document.create":
		key := strings.TrimSpace(p["key"])
		if key == "" {
			return nil, nil, fmt.Errorf("Schlüssel fehlt")
		}
		var parentID *int64
		if v := parseID(p["parent_id"]); v > 0 {
			parentID = &v
		}
		created, err := b.host.CreateDocument(ctx, access, bundle.NewDocument{
			ParentID: parentID, Key: key, Type: flowDocumentType(firstNonEmpty(p["type"], bundle.DocumentTypeDocument)),
			Template: p["template"], Language: p["language"], SeoTitle: p["seo_title"], NavName: p["nav_name"],
		})
		if err != nil {
			return nil, nil, err
		}
		out := map[string]any{"id": float64(created.ID), "key": created.Key, "path": created.Path,
			"message": fmt.Sprintf("Seite %s angelegt (ID %d)", created.Path, created.ID)}
		if raw := strings.TrimSpace(p["editables_json"]); raw != "" {
			editables, err := parseEditableParams(raw)
			if err != nil {
				return nil, nil, err
			}
			if p["published"] == "true" {
				err = b.host.PublishDocument(ctx, access, created.ID, editables)
				out["message"] = fmt.Sprintf("Seite %s angelegt und veröffentlicht", created.Path)
			} else {
				err = b.host.SaveDocumentEditables(ctx, access, created.ID, editables)
			}
			if err != nil {
				return nil, nil, err
			}
		}
		return out, main, nil
	case "document.update":
		id, err := requireID(p, "document_id")
		if err != nil {
			return nil, nil, err
		}
		var notes []string
		if raw := strings.TrimSpace(p["editables_json"]); raw != "" {
			editables, err := parseEditableParams(raw)
			if err != nil {
				return nil, nil, err
			}
			if p["published"] == "true" {
				err = b.host.PublishDocument(ctx, access, id, editables)
				notes = append(notes, "Inhalte veröffentlicht")
			} else {
				err = b.host.SaveDocumentEditables(ctx, access, id, editables)
				notes = append(notes, "Inhalte als Entwurf gespeichert")
			}
			if err != nil {
				return nil, nil, err
			}
		}
		if p["seo_title"] != "" || p["nav_name"] != "" {
			doc, err := b.host.GetDocument(ctx, access, id)
			if err != nil || doc == nil {
				return nil, nil, fmt.Errorf("Seite %d nicht gefunden", id)
			}
			if err := b.host.UpdateDocumentSettings(ctx, access, id, firstNonEmpty(p["seo_title"], doc.SeoTitle), firstNonEmpty(p["nav_name"], doc.NavName)); err != nil {
				return nil, nil, err
			}
			notes = append(notes, "Einstellungen gespeichert")
		}
		if len(notes) == 0 {
			return nil, nil, fmt.Errorf("nichts zu ändern (Inhalte, SEO-Titel oder Navigationsname angeben)")
		}
		return map[string]any{"id": float64(id), "message": fmt.Sprintf("Seite %d: %s", id, strings.Join(notes, ", "))}, main, nil
	case "document.publish":
		id, err := requireID(p, "document_id")
		if err != nil {
			return nil, nil, err
		}
		if p["published"] == "false" {
			if err := b.host.UnpublishDocument(ctx, access, id); err != nil {
				return nil, nil, err
			}
			return map[string]any{"message": fmt.Sprintf("Seite %d zurückgezogen", id)}, main, nil
		}
		if err := b.host.PublishDocument(ctx, access, id, nil); err != nil {
			return nil, nil, err
		}
		return map[string]any{"message": fmt.Sprintf("Seite %d veröffentlicht", id)}, main, nil
	case "document.delete":
		id, err := requireID(p, "document_id")
		if err != nil {
			return nil, nil, err
		}
		if err := b.host.DeleteDocument(ctx, access, id); err != nil {
			return nil, nil, err
		}
		return map[string]any{"message": fmt.Sprintf("Seite %d im Papierkorb", id)}, main, nil
	case "document.translate":
		id, err := requireID(p, "document_id")
		if err != nil {
			return nil, nil, err
		}
		doc, err := b.loadDocument(ctx, access, id)
		if err != nil {
			return nil, nil, err
		}
		target := p["target_language"]
		if target == "" {
			if target, err = b.nextLanguage(ctx, doc.Language); err != nil {
				return nil, nil, err
			}
		}
		editables, err := b.loadEditables(ctx, access, doc.ID)
		if err != nil {
			return nil, nil, err
		}
		translated, changed, err := b.translateEditables(ctx, editables, doc.Language, target)
		if err != nil {
			return nil, nil, err
		}
		out := map[string]any{"changed": float64(changed), "target_language": target}
		if targetID := parseID(p["target_document_id"]); targetID > 0 {
			converted := make([]bundle.Editable, 0, len(translated))
			for _, e := range translated {
				var data map[string]any
				if err := json.Unmarshal(e.Data, &data); err != nil || data == nil {
					continue
				}
				converted = append(converted, bundle.Editable{Name: e.Name, Type: e.Type, Data: data})
			}
			if err := b.host.SaveDocumentEditables(ctx, access, targetID, converted); err != nil {
				return nil, nil, err
			}
			out["message"] = fmt.Sprintf("%d Texte nach %s übersetzt und in Seite %d als Entwurf gespeichert", changed, target, targetID)
		} else {
			out["message"] = fmt.Sprintf("%d Texte nach %s übersetzt (nicht gespeichert – Zielseite angeben)", changed, target)
		}
		return out, main, nil
	case "ai.text":
		task := firstNonEmpty(p["task"], provider.TaskAutomate)
		system := firstNonEmpty(p["system"], "Du bist ein deutscher Redaktionsassistent. Antworte nur mit dem gewünschten Ergebnis, ohne Einleitung.")
		text, err := b.complete(ctx, task, system, p["prompt"], boundedLimit(p["max_tokens"], 800, 4000))
		if err != nil {
			return nil, nil, err
		}
		return map[string]any{"text": text, "html": textToHTML(text), "message": truncateRunes(text, 120)}, main, nil
	case "ai.summarize":
		instruction := map[string]string{
			"short":  "Fasse den Text in ein bis zwei Sätzen zusammen.",
			"medium": "Fasse den Text in einem Absatz zusammen.",
			"long":   "Fasse den Text ausführlich in mehreren Absätzen zusammen.",
			"meta":   "Schreibe eine Meta-Beschreibung für Suchmaschinen, höchstens 155 Zeichen, ohne Anführungszeichen.",
		}[p["length"]]
		if instruction == "" {
			instruction = "Fasse den Text kurz zusammen."
		}
		text, err := b.complete(ctx, provider.TaskAutomate, "Du fasst Texte präzise auf Deutsch zusammen. Antworte nur mit der Zusammenfassung.",
			instruction+"\n\nText:\n"+htmlToText(p["input"]), 600)
		if err != nil {
			return nil, nil, err
		}
		if p["length"] == "meta" {
			text = truncateRunes(strings.Trim(text, `"„“ `), 155)
		}
		return map[string]any{"text": text, "message": truncateRunes(text, 120)}, main, nil
	case "ai.classify":
		categories := splitList(p["categories"])
		if len(categories) < 2 {
			return nil, nil, fmt.Errorf("mindestens zwei Kategorien angeben")
		}
		prompt := "Ordne den Text genau einer dieser Kategorien zu: " + strings.Join(categories, ", ") +
			".\nAntworte nur mit dem Namen der Kategorie, ohne weitere Worte."
		if hint := strings.TrimSpace(p["instructions"]); hint != "" {
			prompt += "\nHinweise: " + hint
		}
		answer, err := b.complete(ctx, provider.TaskAutomate, "Du bist ein präziser Klassifikator.", prompt+"\n\nText:\n"+htmlToText(p["input"]), 30)
		if err != nil {
			return nil, nil, err
		}
		category := matchCategory(answer, categories)
		return map[string]any{"category": category, "raw": answer, "message": "Kategorie: " + firstNonEmpty(category, "(keine)")}, main, nil
	case "ai.extract":
		fields := splitList(p["fields"])
		if len(fields) == 0 {
			return nil, nil, fmt.Errorf("Felder fehlen")
		}
		prompt := "Lies aus dem Text die Felder " + strings.Join(fields, ", ") +
			" und antworte ausschließlich mit einem JSON-Objekt mit genau diesen Schlüsseln. Fehlende Werte als null."
		if hint := strings.TrimSpace(p["instructions"]); hint != "" {
			prompt += "\nHinweise: " + hint
		}
		answer, err := b.complete(ctx, provider.TaskAutomate, "Du extrahierst Daten und antwortest nur mit gültigem JSON.", prompt+"\n\nText:\n"+htmlToText(p["input"]), 800)
		if err != nil {
			return nil, nil, err
		}
		data, err := firstJSONObject(answer)
		if err != nil {
			return nil, nil, fmt.Errorf("KI-Antwort ist kein JSON: %s", truncateRunes(answer, 120))
		}
		return map[string]any{"data": data, "message": fmt.Sprintf("%d Felder gelesen", len(data))}, main, nil
	case "ai.translate":
		target := strings.TrimSpace(p["target_language"])
		if target == "" {
			return nil, nil, fmt.Errorf("Zielsprache fehlt")
		}
		text, err := b.complete(ctx, provider.TaskTranslate,
			"Du bist ein professioneller Übersetzer. Antworte nur mit der Übersetzung.",
			"Übersetze den folgenden Text in die Sprache mit dem Code "+target+":\n\n"+p["input"], 2000)
		if err != nil {
			return nil, nil, err
		}
		return map[string]any{"text": text, "message": truncateRunes(text, 120)}, main, nil
	case "ai.site_check":
		report, err := b.runSiteChecks(ctx, access)
		if err != nil {
			return nil, nil, err
		}
		findings := make([]any, 0, len(report.Findings))
		var lines []string
		for _, f := range report.Findings {
			findings = append(findings, map[string]any{"path": f.Path, "severity": f.Severity, "code": f.Code, "message": f.Message})
			if len(lines) < 50 {
				lines = append(lines, fmt.Sprintf("%s [%s] %s", f.Path, f.Severity, f.Message))
			}
		}
		return map[string]any{"scanned": float64(report.Scanned), "count": float64(len(findings)), "findings": findings,
			"summary": strings.Join(lines, "\n"),
			"message": fmt.Sprintf("%d Seiten geprüft, %d Hinweise", report.Scanned, len(findings))}, main, nil
	case "mail.send":
		id, err := requireID(p, "document_id")
		if err != nil {
			return nil, nil, err
		}
		recipients := splitRecipients(p["recipients"])
		if len(recipients) == 0 {
			return nil, nil, fmt.Errorf("Empfänger fehlen")
		}
		if len(recipients) > 50 {
			return nil, nil, fmt.Errorf("höchstens 50 Empfänger pro Schritt")
		}
		data, err := jsonObjectParam(p, "data_json")
		if err != nil {
			return nil, nil, err
		}
		if v := p["subject"]; v != "" {
			data["Subject"] = v
		}
		// The host sends system mails without asking for rights: the owner
		// of the flow must be allowed to see the mail document.
		if document, err := b.host.GetDocument(ctx, access, id); err != nil || document == nil {
			return nil, nil, fmt.Errorf("E-Mail-Dokument %d nicht gefunden oder keine Berechtigung", id)
		}
		if _, err := b.host.SendMail(ctx, site.EmailMessage{DocumentID: id, Recipients: recipients, Data: data}); err != nil {
			return nil, nil, err
		}
		return map[string]any{"recipients": float64(len(recipients)), "message": fmt.Sprintf("Mail an %d Empfänger gesendet", len(recipients))}, main, nil
	case "http.request":
		out, err := b.executeHTTPNode(ctx, access, p)
		if err != nil {
			return out, nil, err
		}
		return out, main, nil
	}
	return nil, nil, fmt.Errorf("Knotentyp %q wird nicht unterstützt", node.Type)
}

func requireID(p map[string]string, key string) (int64, error) {
	id := parseID(p[key])
	if id <= 0 {
		return 0, fmt.Errorf("%s fehlt oder ist ungültig (%q)", key, p[key])
	}
	return id, nil
}

func parseID(s string) int64 {
	s = strings.TrimSpace(s)
	if f, err := strconv.ParseFloat(s, 64); err == nil && f > 0 && f == float64(int64(f)) {
		return int64(f)
	}
	return 0
}

func boundedLimit(s string, fallback, max int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n <= 0 {
		n = fallback
	}
	if n > max {
		n = max
	}
	return n
}

func jsonObjectParam(p map[string]string, key string) (map[string]any, error) {
	raw := strings.TrimSpace(p[key])
	data := map[string]any{}
	if raw == "" {
		return data, nil
	}
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		return nil, fmt.Errorf("%s ist kein gültiges JSON-Objekt: %v", key, err)
	}
	if data == nil {
		data = map[string]any{}
	}
	return data, nil
}

var jsonObjectPattern = regexp.MustCompile(`(?s)\{.*\}`)

func firstJSONObject(s string) (map[string]any, error) {
	candidate := jsonObjectPattern.FindString(s)
	if candidate == "" {
		return nil, fmt.Errorf("kein JSON")
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(candidate), &data); err != nil {
		return nil, err
	}
	return data, nil
}

func matchCategory(answer string, categories []string) string {
	normalized := strings.ToLower(strings.Trim(strings.TrimSpace(answer), ".\"'„“ "))
	for _, c := range categories {
		if strings.ToLower(c) == normalized {
			return c
		}
	}
	for _, c := range categories {
		if strings.Contains(normalized, strings.ToLower(c)) {
			return c
		}
	}
	return ""
}

func objectMap(obj *bundle.Object) map[string]any {
	data := map[string]any{}
	if obj.Data != nil {
		raw, _ := json.Marshal(obj.Data)
		_ = json.Unmarshal(raw, &data)
	}
	return map[string]any{"id": float64(obj.ID), "key": obj.Key, "path": obj.Path, "class_key": obj.ClassKey,
		"published": obj.Published, "data": data}
}

func documentMap(doc *bundle.Document) map[string]any {
	out := map[string]any{"id": float64(doc.ID), "key": doc.Key, "path": doc.Path, "type": doc.Type,
		"template": doc.Template, "language": doc.Language, "published": doc.Published,
		"seo_title": doc.SeoTitle, "seo_description": doc.SeoDescription, "nav_name": doc.NavName,
		"link_target": doc.LinkTarget}
	if !doc.UpdatedAt.IsZero() {
		out["updated_at"] = doc.UpdatedAt.Format(time.RFC3339)
	}
	if doc.ParentID != nil {
		out["parent_id"] = float64(*doc.ParentID)
	}
	return out
}

func assetMap(asset *bundle.Asset) map[string]any {
	return map[string]any{"id": float64(asset.ID), "path": asset.Path, "filename": asset.Filename, "type": asset.Type,
		"mime_type": asset.MimeType, "width": float64(asset.Width), "height": float64(asset.Height)}
}

// --- schedule ----------------------------------------------------------

func parseClock(s string) (int, int, bool) {
	h, m, ok := strings.Cut(strings.TrimSpace(s), ":")
	if !ok {
		return 0, 0, false
	}
	hour, err1 := strconv.Atoi(h)
	minute, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return 0, 0, false
	}
	return hour, minute, true
}

func parseWeekdays(s string) map[int]bool {
	out := map[int]bool{}
	for _, part := range splitList(s) {
		if d, err := strconv.Atoi(part); err == nil && d >= 1 && d <= 7 {
			out[d] = true
		}
	}
	return out
}

func isoWeekday(t time.Time) int {
	d := int(t.Weekday())
	if d == 0 {
		return 7
	}
	return d
}

func loadLocation(name string) (*time.Location, error) {
	if strings.TrimSpace(name) == "" {
		return time.Local, nil
	}
	return time.LoadLocation(name)
}

// nextRun computes the next run of a schedule trigger after from.
func nextRun(params map[string]string, from time.Time) time.Time {
	switch params["mode"] {
	case "daily", "weekly":
		hour, minute, ok := parseClock(params["time"])
		if !ok {
			return from.Add(time.Hour)
		}
		loc, err := loadLocation(params["timezone"])
		if err != nil {
			loc = time.Local
		}
		local := from.In(loc)
		days := parseWeekdays(params["weekdays"])
		for i := 0; i <= 8; i++ {
			day := local.AddDate(0, 0, i)
			candidate := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, loc)
			if !candidate.After(from) {
				continue
			}
			if params["mode"] == "weekly" && !days[isoWeekday(candidate)] {
				continue
			}
			return candidate
		}
		return from.Add(24 * time.Hour)
	default:
		minutes, err := strconv.Atoi(firstNonEmpty(params["every_minutes"], "60"))
		if err != nil || minutes < 1 {
			minutes = 60
		}
		return from.Add(time.Duration(minutes) * time.Minute)
	}
}

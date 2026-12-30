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

	"github.com/TonkaGo/TonkaGoAI/internal/automation"
	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
	"github.com/TonkaGo/TonkaGoAI/internal/textutil"
	"github.com/TonkaGo/TonkaGoCore"
	"github.com/TonkaGo/TonkaGoCore/bundle"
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
	graph    *automation.Graph
	scope    automation.ExprScope
	steps    []runStep
	executed int
	stopped  bool
	status   string
	message  string
	failed   bool
	usedAI   bool // a model answered in this run or before its trigger
	index    *int
	sizes    map[string]int // stored bytes by node and variable
	stored   int
}

// maxStoredBytes bounds what the steps of one run keep in memory.
const maxStoredBytes = 32 << 20

// keep accounts the stored output of a node or a variable.
func (s *runState) keep(key string, value any) error {
	size, ok := automation.ValueSize(value, maxStoredBytes)
	if s.sizes == nil {
		s.sizes = map[string]int{}
	}
	s.stored += size - s.sizes[key]
	s.sizes[key] = size
	if !ok || s.stored > maxStoredBytes {
		return fmt.Errorf("the run stores more than %d MB, flow stopped", maxStoredBytes>>20)
	}
	return nil
}

// errAINeedsApproval stops an unreviewed effect after an AI step.
const errAINeedsApproval textutil.MessageError = "This step follows an AI answer and is not approved. Approve it in the step settings or save a draft."

// errStopRun ends a run from logic.stop.
var errStopRun = errors.New("stop")

// flowOriginName is the bus origin of a flow run ("ai.flow:<id>").
func flowOriginName(flowID int64) string {
	return flowOriginPrefix + strconv.FormatInt(flowID, 10)
}

const flowOriginPrefix = "ai.flow:"

// originAfterAI ends the origin of changes made after an AI step, so
// that a flow started by such a change needs the approval as well.
const originAfterAI = ":ai"

// markAfterAI adds originAfterAI to the event origin of a flow run.
func markAfterAI(ctx context.Context) context.Context {
	origin, depth := tonkago.EventOrigin(ctx)
	if flowFromOrigin(origin) == 0 || strings.HasSuffix(origin, originAfterAI) {
		return ctx
	}
	return tonkago.WithEventOrigin(ctx, origin+originAfterAI, depth)
}

// flowFromOrigin parses flowOriginName (0 = not a flow).
func flowFromOrigin(origin string) int64 {
	number, isFlow := strings.CutPrefix(strings.TrimSuffix(origin, originAfterAI), flowOriginPrefix)
	id, err := strconv.ParseInt(number, 10, 64)
	if err != nil || !isFlow {
		return 0
	}
	return id
}

// runGraph executes a flow and records the run. mode is manual, test,
// schedule, event or webhook; trigger is the trigger output.
func (b *aiBundle) runGraph(ctx context.Context, flow *automationFlow, access bundle.Access, mode string, trigger map[string]any, depth int) runResult {
	return b.runGraphAfter(ctx, flow, access, mode, trigger, depth, false)
}

// runGraphAfter is runGraph for a trigger that another flow may have
// caused; afterAI tells that a model answered before the change.
func (b *aiBundle) runGraphAfter(ctx context.Context, flow *automationFlow, access bundle.Access, mode string, trigger map[string]any, depth int, afterAI bool) runResult {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	ctx = tonkago.WithEventOrigin(ctx, flowOriginName(flow.ID), depth+1)
	// Provider calls of the flow count (and are limited) as the owner's
	// automation usage.
	ctx = b.withMeter(ctx, access, permissions.Feature(permissions.Automations))
	graph := flow.Graph
	if graph == nil {
		graph = automation.LegacyGraph(flow.TriggerType, flow.TriggerData, flow.Steps)
	}
	if trigger == nil {
		trigger = map[string]any{}
	}
	now := time.Now()
	state := &runState{
		b: b, access: access, flow: flow, graph: graph, status: "ok", usedAI: afterAI,
		scope: automation.ExprScope{
			"trigger": trigger,
			"nodes":   map[string]any{},
			"vars":    map[string]any{},
			"flow":    map[string]any{"id": float64(flow.ID), "name": flow.Name},
			"now": map[string]any{
				"iso": now.Format(time.RFC3339), "date": now.Format("2006-01-02"), "time": now.Format("15:04"),
				"year": float64(now.Year()), "month": float64(now.Month()), "day": float64(now.Day()),
				"weekday": float64(automation.ISOWeekday(now)), "unix": float64(now.Unix()),
				"de": now.Format("02.01.2006"),
			},
		},
	}
	runID := b.startRunRecord(ctx, flow.ID, mode, trigger)
	if msg := automation.ValidateGraph(graph); msg != "" {
		state.status, state.message = "error", msg
	} else if root := graph.Trigger(); root != nil {
		state.scope["nodes"].(map[string]any)[root.ID] = trigger
		state.steps = append(state.steps, runStep{Node: root.ID, Type: root.Type, Name: root.Name, Status: "ok", Port: automation.PortMain, Output: previewValue(trigger)})
		if err := state.follow(ctx, root.ID, automation.PortMain); err != nil && !errors.Is(err, errStopRun) {
			state.status = "error"
			state.message = failureLabel(ctx, err, operationFailed)
		}
	}
	if state.failed && state.status == "ok" {
		state.status = "warning"
	}
	if state.message == "" {
		state.message = state.summary()
	}
	result := runResult{RunID: runID, Status: state.status, Message: textutil.TruncateRunes(state.message, 500), Steps: state.steps}
	if response, ok := state.scope["vars"].(map[string]any)["response"]; ok {
		if _, fits := automation.ValueSize(response, automation.MaxExprBytes); fits {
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
		return fmt.Sprintf("%d steps run", len(s.steps))
	}
	return strings.Join(notes, " · ")
}

// follow runs every node connected to one output port of a node.
func (s *runState) follow(ctx context.Context, id, port string) error {
	for _, next := range s.graph.Outgoing(id, port) {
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
		return fmt.Errorf("time limit of the run reached")
	}
	s.executed++
	if s.executed > maxExecutedNodes {
		return fmt.Errorf("more than %d steps in one run, flow stopped", maxExecutedNodes)
	}
	node := s.graph.Node(id)
	if node == nil {
		return fmt.Errorf("node %q is missing", id)
	}
	nt, _ := automation.LookupNodeType(node.Type)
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
		if params[key], resolveErr = automation.ResolveString(value, s.scope, automation.ParamMode(key)); resolveErr != nil {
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
	// The switch comes from the stored node, never from an expression, so
	// no answer of a model can turn it on.
	if err == nil && s.usedAI && automation.ActsOutside(node.Type, params) && strings.TrimSpace(node.Params[automation.AllowAIKey]) != "true" {
		err = errAINeedsApproval
	}
	if err == nil {
		s.usedAI = s.usedAI || automation.UsesAI(node.Type)
		if s.usedAI {
			ctx = markAfterAI(ctx)
		}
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
		step.Message = failureLabel(ctx, err, operationFailed)
		s.log(step)
		nodes[node.ID] = map[string]any{"error": step.Message}
		if targets := s.graph.Outgoing(id, automation.PortError); len(targets) > 0 {
			s.failed = true
			return s.follow(ctx, id, automation.PortError)
		}
		if node.ContinueOnError {
			s.failed = true
			return s.follow(ctx, id, automation.PortMain)
		}
		return fmt.Errorf("%s: %w", automation.NodeTitle(node, nt), err)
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
func (s *runState) runLoop(ctx context.Context, node *automation.Node, started time.Time) error {
	value, err := automation.ResolveValue(node.Params["list"], s.scope)
	if err != nil {
		return err
	}
	list := toList(value)
	limit := maxLoopItems
	count, err := automation.ResolveString(node.Params["max"], s.scope, automation.ExprText)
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
	s.log(runStep{Node: node.ID, Type: node.Type, Name: node.Name, Status: "ok", Port: automation.PortEach,
		Ms: time.Since(started).Milliseconds(), Message: fmt.Sprintf("%d items", len(list))})
	previousItem, previousIndex, previousLogIndex := s.scope["item"], s.scope["index"], s.index
	for i, item := range list {
		idx := i
		s.scope["item"] = item
		s.scope["index"] = float64(i)
		s.index = &idx
		if err := s.follow(ctx, node.ID, automation.PortEach); err != nil {
			s.scope["item"], s.scope["index"], s.index = previousItem, previousIndex, previousLogIndex
			return err
		}
	}
	s.scope["item"], s.scope["index"], s.index = previousItem, previousIndex, previousLogIndex
	return s.follow(ctx, node.ID, automation.PortDone)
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
		for _, part := range automation.SplitList(t) {
			out = append(out, part)
		}
		return out
	default:
		return []any{t}
	}
}

// previewValue bounds what the run log stores per node.
func previewValue(v any) any {
	if _, ok := automation.ValueSize(v, maxStoredBytes); !ok {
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

// --- node execution ----------------------------------------------------

// nodeRun executes one node. p holds the parameters with resolved expressions.
// It returns the output and the ports to follow.
type nodeRun func(b *aiBundle, ctx context.Context, s *runState, node *automation.Node, p map[string]string) (map[string]any, []string, error)

// nodeHandler is the implementation of a node type.
type nodeHandler struct {
	run       nodeRun
	needsHost bool // works on elements, mail or the network
}

// mainPort is the only output of nodes without a decision.
var mainPort = []string{automation.PortMain}

var nodeHandlers = map[string]nodeHandler{
	"logic.if":           {run: (*aiBundle).nodeLogicIf},
	"logic.filter":       {run: (*aiBundle).nodeLogicIf},
	"logic.switch":       {run: (*aiBundle).nodeLogicSwitch},
	"logic.set":          {run: (*aiBundle).nodeLogicSet},
	"logic.wait":         {run: (*aiBundle).nodeLogicWait},
	"logic.stop":         {run: (*aiBundle).nodeLogicStop},
	"util.log":           {run: (*aiBundle).nodeUtilLog},
	"object.get":         {run: (*aiBundle).nodeObjectGet, needsHost: true},
	"object.list":        {run: (*aiBundle).nodeObjectList, needsHost: true},
	"object.create":      {run: (*aiBundle).nodeObjectCreate, needsHost: true},
	"object.update":      {run: (*aiBundle).nodeObjectUpdate, needsHost: true},
	"object.set_field":   {run: (*aiBundle).nodeObjectUpdate, needsHost: true},
	"object.publish":     {run: (*aiBundle).nodeObjectPublish, needsHost: true},
	"object.delete":      {run: (*aiBundle).nodeObjectDelete, needsHost: true},
	"object.translate":   {run: (*aiBundle).nodeObjectTranslate, needsHost: true},
	"folder.ensure":      {run: (*aiBundle).nodeFolderEnsure, needsHost: true},
	"document.get":       {run: (*aiBundle).nodeDocumentGet, needsHost: true},
	"document.list":      {run: (*aiBundle).nodeDocumentList, needsHost: true},
	"document.create":    {run: (*aiBundle).nodeDocumentCreate, needsHost: true},
	"document.update":    {run: (*aiBundle).nodeDocumentUpdate, needsHost: true},
	"document.publish":   {run: (*aiBundle).nodeDocumentPublish, needsHost: true},
	"document.delete":    {run: (*aiBundle).nodeDocumentDelete, needsHost: true},
	"document.translate": {run: (*aiBundle).nodeDocumentTranslate, needsHost: true},
	"ai.text":            {run: (*aiBundle).nodeAIText, needsHost: true},
	"ai.summarize":       {run: (*aiBundle).nodeAISummarize, needsHost: true},
	"ai.classify":        {run: (*aiBundle).nodeAIClassify, needsHost: true},
	"ai.extract":         {run: (*aiBundle).nodeAIExtract, needsHost: true},
	"ai.translate":       {run: (*aiBundle).nodeAITranslate, needsHost: true},
	"ai.site_check":      {run: (*aiBundle).nodeAISiteCheck, needsHost: true},
	"mail.send":          {run: (*aiBundle).nodeMailSend, needsHost: true},
	"http.request":       {run: (*aiBundle).nodeHTTPRequest, needsHost: true},
}

func (b *aiBundle) runNode(ctx context.Context, s *runState, node *automation.Node, p map[string]string) (map[string]any, []string, error) {
	handler, known := nodeHandlers[node.Type]
	if !known {
		return nil, nil, fmt.Errorf("node type %q is not supported", node.Type)
	}
	if handler.needsHost && b.host == nil {
		return nil, nil, errNoHost
	}
	return handler.run(b, ctx, s, node, p)
}

// mailProfile checks that access may send the mail document and returns
// the SMTP profile of its website. The host sends system mails without
// asking for rights, so the same rights apply here as for sending in the
// studio: view and publish on the document and smtp.send for the profile.
func (b *aiBundle) mailProfile(ctx context.Context, access bundle.Access, id int64) (string, error) {
	denied := fmt.Errorf("email document %d not found or no permission", id)
	mails, ok := b.host.(bundle.MailHost)
	if !ok {
		return "", denied
	}
	document, err := mails.MailDocument(ctx, access, id)
	if err != nil || document == nil {
		return "", denied
	}
	if allowed, err := b.host.Can(ctx, access, bundle.KindDocument, document.Path, bundle.RightPublish); err != nil || !allowed {
		return "", denied
	}
	profiles, ok := b.host.(bundle.MailProfileHost)
	if !ok {
		return "", nil // single SMTP server
	}
	profile, err := profiles.MailProfile(ctx, access, document.SiteID, "")
	if err != nil {
		return "", fmt.Errorf("no permission for the SMTP profile of the website")
	}
	return profile, nil
}

func requireID(p map[string]string, key string) (int64, error) {
	id := parseID(p[key])
	if id <= 0 {
		return 0, fmt.Errorf("%s is missing or invalid (%q)", key, p[key])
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
		return nil, fmt.Errorf("%s is not a valid JSON object: %v", key, err)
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
		return nil, fmt.Errorf("no JSON")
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

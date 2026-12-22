package automation

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/TonkaGo/TonkaGoAI/internal/textutil"
	"github.com/TonkaGo/TonkaGoCore/bundle"
)

// Graph is an automation as a node graph (n8n style): exactly one
// Trigger node, any number of action/logic nodes, and directed
// connections from an output port of one node to the input of another.
type Graph struct {
	Nodes       []Node       `json:"nodes"`
	Connections []Connection `json:"connections"`
}

type Node struct {
	ID              string            `json:"id"`
	Type            string            `json:"type"`
	Name            string            `json:"name,omitempty"`
	Notes           string            `json:"notes,omitempty"`
	X               float64           `json:"x"`
	Y               float64           `json:"y"`
	Params          map[string]string `json:"params,omitempty"`
	Disabled        bool              `json:"disabled,omitempty"`
	ContinueOnError bool              `json:"continue_on_error,omitempty"`
}

// Normalize only the legacy document parameter. Empty list filters must
// still match every type. Expressions are normalized again at execution.
func DocumentType(value string) string {
	if value == "page" {
		return bundle.DocumentTypeDocument
	}
	return value
}

func (n *Node) UnmarshalJSON(data []byte) error {
	type wire Node
	var node wire
	if err := json.Unmarshal(data, &node); err != nil {
		return err
	}
	if node.Type == "document.list" || node.Type == "document.create" {
		if value, ok := node.Params["type"]; ok {
			node.Params["type"] = DocumentType(value)
		}
	}
	*n = Node(node)
	return nil
}

type Connection struct {
	From string `json:"from"`
	Port string `json:"port,omitempty"` // empty = main
	To   string `json:"to"`
}

const (
	maxFlowNodes       = 60
	maxFlowConnections = 150
	maxParamLength     = 64 * 1024
)

var nodeIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,40}$`)

// Trigger returns the single trigger node (validated graphs have one).
func (g *Graph) Trigger() *Node {
	for i := range g.Nodes {
		if isTriggerType(g.Nodes[i].Type) {
			return &g.Nodes[i]
		}
	}
	return nil
}

func (g *Graph) Node(id string) *Node {
	for i := range g.Nodes {
		if g.Nodes[i].ID == id {
			return &g.Nodes[i]
		}
	}
	return nil
}

// Outgoing returns the target node ids of one output port, in the
// order of the connection list.
func (g *Graph) Outgoing(id, port string) []string {
	var out []string
	for _, c := range g.Connections {
		p := c.Port
		if p == "" {
			p = PortMain
		}
		if c.From == id && p == port {
			out = append(out, c.To)
		}
	}
	return out
}

// ValidateGraph checks that a flow can run: the structure
// (validateStructure) and that it is complete. It never trusts the
// editor: everything the engine relies on is enforced here.
func ValidateGraph(g *Graph) string {
	if g == nil || len(g.Nodes) == 0 {
		return "The flow has no nodes."
	}
	if msg := ValidateStructure(g); msg != "" {
		return msg
	}
	triggers := 0
	for i := range g.Nodes {
		n := &g.Nodes[i]
		nt, _ := LookupNodeType(n.Type) // known: checked with the structure
		if nt.Category == CategoryTrigger {
			triggers++
		}
		if msg := validateNodeParams(n, nt); msg != "" {
			return msg
		}
	}
	if triggers != 1 {
		return "A flow needs exactly one trigger."
	}
	return ""
}

// ValidateStructure is what every stored graph must satisfy, drafts
// included: limits, known node types, no protected areas and sound,
// acyclic connections. Missing settings or a missing trigger are fine.
func ValidateStructure(g *Graph) string {
	if g == nil {
		return "The flow has no graph."
	}
	if len(g.Nodes) > maxFlowNodes {
		return fmt.Sprintf("At most %d nodes per flow.", maxFlowNodes)
	}
	if len(g.Connections) > maxFlowConnections {
		return fmt.Sprintf("At most %d connections per flow.", maxFlowConnections)
	}
	ids := map[string]string{}
	for i := range g.Nodes {
		n := &g.Nodes[i]
		if !ValidNodeID(n.ID) {
			return fmt.Sprintf("Invalid node ID %q.", n.ID)
		}
		if _, dup := ids[n.ID]; dup {
			return fmt.Sprintf("Node ID %q is used twice.", n.ID)
		}
		if automationForbidden(n.Type) {
			return fmt.Sprintf("Node type touches protected areas (users, passwords and roles are forbidden in automations): %s", n.Type)
		}
		if _, ok := LookupNodeType(n.Type); !ok {
			return fmt.Sprintf("Unknown node type: %s", n.Type)
		}
		ids[n.ID] = n.Type
		if len(n.Name) > 120 || len(n.Notes) > 2000 {
			return fmt.Sprintf("Name or note of %q is too long.", n.ID)
		}
		for key, value := range n.Params {
			if automationForbidden(key) {
				return fmt.Sprintf("Parameter touches protected areas (users, passwords and roles are forbidden in automations): %s", key)
			}
			if len(value) > maxParamLength {
				return fmt.Sprintf("Parameter %q of %q is too long.", key, n.ID)
			}
		}
	}
	for _, c := range g.Connections {
		fromType, ok := ids[c.From]
		if !ok {
			return fmt.Sprintf("Connection from unknown node %q.", c.From)
		}
		toType, ok := ids[c.To]
		if !ok {
			return fmt.Sprintf("Connection to unknown node %q.", c.To)
		}
		if c.From == c.To {
			return "A node cannot be connected to itself."
		}
		port := c.Port
		if port == "" {
			port = PortMain
		}
		if !nodeHasPort(fromType, port) {
			return fmt.Sprintf("Node %q has no output %q.", c.From, port)
		}
		if isTriggerType(toType) {
			return "A trigger cannot have an input."
		}
	}
	if cyclic(g) {
		return "The flow contains a loop. Use the node “For each item” for repetitions."
	}
	return ""
}

func validateNodeParams(n *Node, nt *NodeType) string {
	param := func(key string) string { return strings.TrimSpace(n.Params[key]) }
	for _, p := range nt.Params {
		if p.Required && !n.Disabled && param(p.Key) == "" && p.Default == "" {
			return fmt.Sprintf("%s: “%s” is missing.", NodeTitle(n, nt), p.Label)
		}
	}
	switch n.Type {
	case "trigger.webhook":
		token := param("webhook_token")
		if len(token) < MinWebhookTokenLength || len(token) > 128 {
			return "Webhook: the token needs at least 32 characters."
		}
		for _, r := range token {
			valid := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_'
			if !valid {
				return "Webhook: the token may only contain letters, digits, '-' and '_'."
			}
		}
	case "trigger.schedule":
		mode := param("mode")
		switch mode {
		case "", "interval":
			minutes, err := strconv.Atoi(textutil.FirstNonEmpty(param("every_minutes"), "60"))
			if err != nil || minutes < 1 || minutes > 60*24*31 {
				return "Schedule: enter an interval in minutes (1 to 44640)."
			}
		case "daily", "weekly":
			if _, _, ok := parseClock(param("time")); !ok {
				return "Schedule: enter a time in the format HH:MM."
			}
			if mode == "weekly" && len(parseWeekdays(param("weekdays"))) == 0 {
				return "Schedule: enter at least one weekday (1–7)."
			}
		default:
			return fmt.Sprintf("Schedule: unknown frequency %s", mode)
		}
		if tz := param("timezone"); tz != "" {
			if _, err := loadLocation(tz); err != nil {
				return fmt.Sprintf("Schedule: unknown time zone %s", tz)
			}
		}
	case "trigger.event":
		patterns := SplitList(param("events"))
		if len(patterns) == 0 {
			return "Event: enter at least one event (e.g. form.submitted)."
		}
		for _, pattern := range patterns {
			if !ValidEventPattern(pattern) {
				return fmt.Sprintf("Event: invalid pattern %s", pattern)
			}
		}
	case "trigger.element":
		switch param("kind") {
		case "object", "document", "asset":
		default:
			return "Element event: choose the element type object, document or asset."
		}
		actions := SplitList(param("actions"))
		if len(actions) == 0 {
			return "Element event: enter at least one event."
		}
		for _, a := range actions {
			if !validElementAction(a) {
				return fmt.Sprintf("Element event: unknown event %s", a)
			}
		}
	}
	return ""
}

func NodeTitle(n *Node, nt *NodeType) string {
	if strings.TrimSpace(n.Name) != "" {
		return n.Name
	}
	return nt.Label
}

// ValidEventPattern accepts "*", "name.part" and "name.*" (lower case);
// security.* is never delivered to automations.
func ValidEventPattern(p string) bool {
	if p == "*" {
		return true
	}
	if strings.HasPrefix(p, "security.") || len(p) > 120 {
		return false
	}
	return eventPatternRe.MatchString(p)
}

var eventPatternRe = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_-]+)*(\.\*)?$`)

func validElementAction(a string) bool {
	switch a {
	case "create", "save", "publish", "unpublish", "delete", "move", "rename":
		return true
	}
	return false
}

// cyclic reports whether the connections contain a directed cycle.
func cyclic(g *Graph) bool {
	adjacency := map[string][]string{}
	for _, c := range g.Connections {
		adjacency[c.From] = append(adjacency[c.From], c.To)
	}
	const (
		white = iota
		grey
		black
	)
	color := map[string]int{}
	var visit func(string) bool
	visit = func(id string) bool {
		color[id] = grey
		for _, next := range adjacency[id] {
			switch color[next] {
			case grey:
				return true
			case white:
				if visit(next) {
					return true
				}
			}
		}
		color[id] = black
		return false
	}
	for _, n := range g.Nodes {
		if color[n.ID] == white && visit(n.ID) {
			return true
		}
	}
	return false
}

func SplitList(s string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// --- Legacy (v1) flows -------------------------------------------------

// legacyStepTypes maps the v1 linear step types to node types; the
// params keep their names.
var legacyStepTypes = map[string]string{
	StepAIText:        "ai.text",
	stepSiteCheck:     "ai.site_check",
	stepMail:          "mail.send",
	stepTranslate:     "object.translate",
	stepTranslatePage: "document.translate",
	stepCreateObject:  "object.create",
	stepUpdateObject:  "object.update",
	stepPublishObject: "object.publish",
	stepDeleteObject:  "object.delete",
	stepHTTPRequest:   "http.request",
	StepLog:           "util.log",
	stepCreateDoc:     "document.create",
	stepUpdateDoc:     "document.update",
	stepPublishDoc:    "document.publish",
	stepDeleteDoc:     "document.delete",
}

// LegacyGraph converts a v1 flow (trigger + linear step list) into a
// graph laid out from left to right.
func LegacyGraph(triggerType string, triggerData map[string]any, steps []LegacyStep) *Graph {
	g := &Graph{}
	trigger := Node{ID: "trigger", X: 40, Y: 160, Params: map[string]string{}}
	switch triggerType {
	case triggerSchedule:
		trigger.Type = "trigger.schedule"
		trigger.Params["mode"] = "interval"
		trigger.Params["every_minutes"] = anyToString(triggerData["every_minutes"])
	case TriggerNewObject:
		trigger.Type = "trigger.element"
		trigger.Params["kind"] = "object"
		trigger.Params["actions"] = "create"
		trigger.Params["class_key"] = anyToString(triggerData["class_key"])
	case triggerDocPublished:
		trigger.Type = "trigger.element"
		trigger.Params["kind"] = "document"
		trigger.Params["actions"] = "publish"
	case triggerWebhook:
		trigger.Type = "trigger.webhook"
		trigger.Params["webhook_token"] = anyToString(triggerData["webhook_token"])
	default:
		trigger.Type = "trigger.manual"
	}
	g.Nodes = append(g.Nodes, trigger)
	previous := trigger.ID
	for i, step := range steps {
		nodeType, ok := legacyStepTypes[step.Type]
		if !ok {
			nodeType = step.Type // validation reports it
		}
		params := map[string]string{}
		for k, v := range step.Params {
			params[k] = v
		}
		if nodeType == "http.request" {
			var headers []string
			for k, v := range step.Params {
				if strings.HasPrefix(k, "header_") {
					headers = append(headers, strings.TrimPrefix(k, "header_")+": "+v)
					delete(params, k)
				}
			}
			params["headers"] = strings.Join(headers, "\n")
		}
		id := fmt.Sprintf("step%d", i+1)
		g.Nodes = append(g.Nodes, Node{ID: id, Type: nodeType, X: 40 + float64(i+1)*280, Y: 160,
			Params: params, ContinueOnError: step.ContinueOnError})
		g.Connections = append(g.Connections, Connection{From: previous, To: id})
		previous = id
	}
	return g
}

func anyToString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprint(t)
	}
}

// ValidNodeID checks identifiers shared by graph nodes and named variables.
func ValidNodeID(name string) bool { return nodeIDPattern.MatchString(name) }

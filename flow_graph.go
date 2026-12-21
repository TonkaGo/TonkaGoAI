package tonkagoai

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/tonkago/tonkago/bundle"
)

// flowGraph is an automation as a node graph (n8n style): exactly one
// trigger node, any number of action/logic nodes, and directed
// connections from an output port of one node to the input of another.
type flowGraph struct {
	Nodes       []flowNode       `json:"nodes"`
	Connections []flowConnection `json:"connections"`
}

type flowNode struct {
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
func flowDocumentType(value string) string {
	if value == "page" {
		return bundle.DocumentTypeDocument
	}
	return value
}

func (n *flowNode) UnmarshalJSON(data []byte) error {
	type wire flowNode
	var node wire
	if err := json.Unmarshal(data, &node); err != nil {
		return err
	}
	if node.Type == "document.list" || node.Type == "document.create" {
		if value, ok := node.Params["type"]; ok {
			node.Params["type"] = flowDocumentType(value)
		}
	}
	*n = flowNode(node)
	return nil
}

type flowConnection struct {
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

// trigger returns the single trigger node (validated graphs have one).
func (g *flowGraph) trigger() *flowNode {
	for i := range g.Nodes {
		if isTriggerType(g.Nodes[i].Type) {
			return &g.Nodes[i]
		}
	}
	return nil
}

func (g *flowGraph) node(id string) *flowNode {
	for i := range g.Nodes {
		if g.Nodes[i].ID == id {
			return &g.Nodes[i]
		}
	}
	return nil
}

// outgoing returns the target node ids of one output port, in the
// order of the connection list.
func (g *flowGraph) outgoing(id, port string) []string {
	var out []string
	for _, c := range g.Connections {
		p := c.Port
		if p == "" {
			p = portMain
		}
		if c.From == id && p == port {
			out = append(out, c.To)
		}
	}
	return out
}

// validateGraph checks that a flow can run: the structure
// (validateStructure) and that it is complete. It never trusts the
// editor: everything the engine relies on is enforced here.
func validateGraph(g *flowGraph) string {
	if g == nil || len(g.Nodes) == 0 {
		return "Der Flow hat keine Knoten."
	}
	if msg := validateStructure(g); msg != "" {
		return msg
	}
	triggers := 0
	for i := range g.Nodes {
		n := &g.Nodes[i]
		nt, _ := lookupNodeType(n.Type) // known: checked with the structure
		if nt.Category == categoryTrigger {
			triggers++
		}
		if msg := validateNodeParams(n, nt); msg != "" {
			return msg
		}
	}
	if triggers != 1 {
		return "Ein Flow braucht genau einen Auslöser."
	}
	return ""
}

// validateStructure is what every stored graph must satisfy, drafts
// included: limits, known node types, no protected areas and sound,
// acyclic connections. Missing settings or a missing trigger are fine.
func validateStructure(g *flowGraph) string {
	if g == nil {
		return "Der Flow hat keinen Graphen."
	}
	if len(g.Nodes) > maxFlowNodes {
		return fmt.Sprintf("Höchstens %d Knoten pro Flow.", maxFlowNodes)
	}
	if len(g.Connections) > maxFlowConnections {
		return fmt.Sprintf("Höchstens %d Verbindungen pro Flow.", maxFlowConnections)
	}
	ids := map[string]string{}
	for i := range g.Nodes {
		n := &g.Nodes[i]
		if !nodeIDPattern.MatchString(n.ID) {
			return fmt.Sprintf("Ungültige Knoten-ID %q.", n.ID)
		}
		if _, dup := ids[n.ID]; dup {
			return fmt.Sprintf("Knoten-ID %q ist doppelt.", n.ID)
		}
		if automationForbidden(n.Type) {
			return "Knotentyp berührt geschützte Bereiche (Benutzer/Passwörter/Rollen sind in Automatisierungen verboten): " + n.Type
		}
		if _, ok := lookupNodeType(n.Type); !ok {
			return "Unbekannter Knotentyp: " + n.Type
		}
		ids[n.ID] = n.Type
		if len(n.Name) > 120 || len(n.Notes) > 2000 {
			return fmt.Sprintf("Name oder Notiz von %q ist zu lang.", n.ID)
		}
		for key, value := range n.Params {
			if automationForbidden(key) {
				return "Parameter berührt geschützte Bereiche (Benutzer/Passwörter/Rollen sind in Automatisierungen verboten): " + key
			}
			if len(value) > maxParamLength {
				return fmt.Sprintf("Parameter %q von %q ist zu lang.", key, n.ID)
			}
		}
	}
	for _, c := range g.Connections {
		fromType, ok := ids[c.From]
		if !ok {
			return fmt.Sprintf("Verbindung von unbekanntem Knoten %q.", c.From)
		}
		toType, ok := ids[c.To]
		if !ok {
			return fmt.Sprintf("Verbindung zu unbekanntem Knoten %q.", c.To)
		}
		if c.From == c.To {
			return "Ein Knoten kann nicht mit sich selbst verbunden werden."
		}
		port := c.Port
		if port == "" {
			port = portMain
		}
		if !nodeHasPort(fromType, port) {
			return fmt.Sprintf("Knoten %q hat keinen Ausgang %q.", c.From, port)
		}
		if isTriggerType(toType) {
			return "Ein Auslöser kann keinen Eingang haben."
		}
	}
	if cyclic(g) {
		return "Der Flow enthält eine Schleife. Für Wiederholungen den Baustein „Für jedes Element“ verwenden."
	}
	return ""
}

func validateNodeParams(n *flowNode, nt *nodeType) string {
	param := func(key string) string { return strings.TrimSpace(n.Params[key]) }
	for _, p := range nt.Params {
		if p.Required && !n.Disabled && param(p.Key) == "" && p.Default == "" {
			return fmt.Sprintf("%s: „%s“ fehlt.", nodeTitle(n, nt), p.Label)
		}
	}
	switch n.Type {
	case "trigger.webhook":
		token := param("webhook_token")
		if len(token) < minWebhookTokenLength || len(token) > 128 {
			return "Webhook: Token braucht mindestens 32 Zeichen."
		}
		for _, r := range token {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return "Webhook: Token darf nur Buchstaben, Ziffern, '-' und '_' enthalten."
			}
		}
	case "trigger.schedule":
		mode := param("mode")
		switch mode {
		case "", "interval":
			minutes, err := strconv.Atoi(firstNonEmpty(param("every_minutes"), "60"))
			if err != nil || minutes < 1 || minutes > 60*24*31 {
				return "Zeitplan: Intervall in Minuten (1 bis 44640) angeben."
			}
		case "daily", "weekly":
			if _, _, ok := parseClock(param("time")); !ok {
				return "Zeitplan: Uhrzeit im Format HH:MM angeben."
			}
			if mode == "weekly" && len(parseWeekdays(param("weekdays"))) == 0 {
				return "Zeitplan: mindestens einen Wochentag (1–7) angeben."
			}
		default:
			return "Zeitplan: unbekannter Rhythmus " + mode
		}
		if tz := param("timezone"); tz != "" {
			if _, err := loadLocation(tz); err != nil {
				return "Zeitplan: unbekannte Zeitzone " + tz
			}
		}
	case "trigger.event":
		patterns := splitList(param("events"))
		if len(patterns) == 0 {
			return "Ereignis: mindestens ein Ereignis angeben (z. B. form.submitted)."
		}
		for _, pattern := range patterns {
			if !validEventPattern(pattern) {
				return "Ereignis: ungültiges Muster " + pattern
			}
		}
	case "trigger.element":
		switch param("kind") {
		case "object", "document", "asset":
		default:
			return "Element-Ereignis: Elementtyp object, document oder asset wählen."
		}
		actions := splitList(param("actions"))
		if len(actions) == 0 {
			return "Element-Ereignis: mindestens ein Ereignis angeben."
		}
		for _, a := range actions {
			if !validElementAction(a) {
				return "Element-Ereignis: unbekanntes Ereignis " + a
			}
		}
	}
	return ""
}

func nodeTitle(n *flowNode, nt *nodeType) string {
	if strings.TrimSpace(n.Name) != "" {
		return n.Name
	}
	return nt.Label
}

// validEventPattern accepts "*", "name.part" and "name.*" (lower case);
// security.* is never delivered to automations.
func validEventPattern(p string) bool {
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
func cyclic(g *flowGraph) bool {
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

func splitList(s string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// --- Legacy (v1) flows -------------------------------------------------

// legacyStepTypes maps the v1 linear step types to node types; the
// params keep their names.
var legacyStepTypes = map[string]string{
	stepAIText:        "ai.text",
	stepSiteCheck:     "ai.site_check",
	stepMail:          "mail.send",
	stepTranslate:     "object.translate",
	stepTranslatePage: "document.translate",
	stepCreateObject:  "object.create",
	stepUpdateObject:  "object.update",
	stepPublishObject: "object.publish",
	stepDeleteObject:  "object.delete",
	stepHTTPRequest:   "http.request",
	stepLog:           "util.log",
	stepCreateDoc:     "document.create",
	stepUpdateDoc:     "document.update",
	stepPublishDoc:    "document.publish",
	stepDeleteDoc:     "document.delete",
}

// legacyGraph converts a v1 flow (trigger + linear step list) into a
// graph laid out from left to right.
func legacyGraph(triggerType string, triggerData map[string]any, steps []automationStep) *flowGraph {
	g := &flowGraph{}
	trigger := flowNode{ID: "trigger", X: 40, Y: 160, Params: map[string]string{}}
	switch triggerType {
	case triggerSchedule:
		trigger.Type = "trigger.schedule"
		trigger.Params["mode"] = "interval"
		trigger.Params["every_minutes"] = anyToString(triggerData["every_minutes"])
	case triggerNewObject:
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
		g.Nodes = append(g.Nodes, flowNode{ID: id, Type: nodeType, X: 40 + float64(i+1)*280, Y: 160,
			Params: params, ContinueOnError: step.ContinueOnError})
		g.Connections = append(g.Connections, flowConnection{From: previous, To: id})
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

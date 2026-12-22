package automation

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
)

// Template is a ready-made flow offered in the "New Flow" dialog.
type Template struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	Graph       Graph  `json:"graph"`
}

func NewWebhookToken() string {
	raw := make([]byte, 30)
	_, _ = rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw) // 40 characters
}

func n(id, typ string, x, y float64, params map[string]string) Node {
	return Node{ID: id, Type: typ, X: x, Y: y, Params: params}
}

func c(from, port, to string) Connection {
	return Connection{From: from, Port: port, To: to}
}

// Templates returns the templates (fresh webhook tokens each call).
func Templates() []Template {
	return []Template{
		{Key: "blank", Name: "Empty flow", Icon: "add", Description: "Only a manual trigger; add the rest by drag and drop.",
			Graph: Graph{Nodes: []Node{n("start", "trigger.manual", 80, 200, nil)}}},
		{Key: "seo-title", Name: "SEO title on publish", Icon: "travel_explore",
			Description: "When a page is published without an SEO title, the AI writes a suitable one.",
			Graph: Graph{
				Nodes: []Node{
					n("start", "trigger.element", 80, 200, map[string]string{"kind": "document", "actions": "publish"}),
					n("page", "document.get", 360, 200, map[string]string{"document_id": "{{trigger.event.id}}"}),
					n("no_title", "logic.if", 640, 200, map[string]string{"left": "{{nodes.page.document.seo_title}}", "operator": "empty"}),
					n("title", "ai.text", 920, 140, map[string]string{"prompt": "Write an SEO title (60 characters at most, without quotation marks) for this page:\n\n{{nodes.page.text | truncate:3000}}", "max_tokens": "60"}),
					n("save", "document.update", 1200, 140, map[string]string{"document_id": "{{trigger.event.id}}", "seo_title": "{{nodes.title.text | truncate:60}}", AllowAIKey: "true"}),
				},
				Connections: []Connection{c("start", "", "page"), c("page", "", "no_title"), c("no_title", PortTrue, "title"), c("title", "", "save")},
			}},
		{Key: "summary-field", Name: "New object: AI summary", Icon: "summarize",
			Description: "When someone creates an object, the AI summarizes its fields and writes the result to a field (adjust the field name).",
			Graph: Graph{
				Nodes: []Node{
					n("start", "trigger.element", 80, 200, map[string]string{"kind": "object", "actions": "create"}),
					n("summary", "ai.summarize", 360, 200, map[string]string{"input": "{{trigger.object.data | json}}", "length": "short"}),
					n("field", "object.set_field", 640, 200, map[string]string{"object_id": "{{trigger.event.id}}", "field": "teaser", "value": "{{nodes.summary.text}}"}),
				},
				Connections: []Connection{c("start", "", "summary"), c("summary", "", "field")},
			}},
		{Key: "weekly-check", Name: "Weekly website check", Icon: "fact_check",
			Description: "Every Monday at 07:00: check the website and send an email if there are findings (choose an email document).",
			Graph: Graph{
				Nodes: []Node{
					n("start", "trigger.schedule", 80, 200, map[string]string{"mode": "weekly", "time": "07:00", "weekdays": "1"}),
					n("check", "ai.site_check", 360, 200, nil),
					n("findings", "logic.if", 640, 200, map[string]string{"left": "{{nodes.check.count}}", "operator": "gt", "right": "0"}),
					n("mail", "mail.send", 920, 140, map[string]string{"document_id": "", "recipients": "webmaster@example.com", "subject": "{{nodes.check.count}} findings on the website", "data_json": "{\"summary\": \"{{nodes.check.summary}}\"}"}),
					n("ok", "util.log", 920, 280, map[string]string{"message": "No findings"}),
				},
				Connections: []Connection{c("start", "", "check"), c("check", "", "findings"), c("findings", PortTrue, "mail"), c("findings", PortFalse, "ok")},
			}},
		{Key: "webhook-object", Name: "Webhook → create object", Icon: "webhook",
			Description: "An external system sends text by POST; the AI extracts the fields and creates an object (choose a class).",
			Graph: Graph{
				Nodes: []Node{
					n("start", "trigger.webhook", 80, 200, map[string]string{"webhook_token": NewWebhookToken()}),
					n("read", "ai.extract", 360, 200, map[string]string{"input": "{{trigger.body}}", "fields": "name, email, message"}),
					n("create", "object.create", 640, 200, map[string]string{"class_key": "", "key": "request-{{now.unix}}", "folder_path": "/inbox/{{now.year}}", "data_json": "{{nodes.read.data}}"}),
					n("reply", "logic.set", 920, 200, map[string]string{"assignments": "response = {{nodes.create.id}}"}),
				},
				Connections: []Connection{c("start", "", "read"), c("read", "", "create"), c("create", "", "reply")},
			}},
		{Key: "price-watch", Name: "Report a field change", Icon: "notifications_active",
			Description: "When the price of an object changes, a message goes to a chat webhook (Slack/Teams).",
			Graph: Graph{
				Nodes: []Node{
					n("start", "trigger.element", 80, 200, map[string]string{"kind": "object", "actions": "save", "watch_fields": "price"}),
					n("notify", "http.request", 360, 200, map[string]string{"method": "POST", "url": "https://hooks.slack.com/services/…", "body": "{\"text\": \"New price for {{trigger.object.key}}: {{trigger.object.data.price}}\"}"}),
				},
				Connections: []Connection{c("start", "", "notify")},
			}},
		{Key: "classify-inquiry", Name: "Sort requests with AI", Icon: "label",
			Description: "New request objects are classified; complaints are sent by email, all others (including spam) get a status.",
			Graph: Graph{
				Nodes: []Node{
					n("start", "trigger.element", 80, 220, map[string]string{"kind": "object", "actions": "create"}),
					n("category", "ai.classify", 360, 220, map[string]string{"input": "{{trigger.object.data | json}}", "categories": "question, complaint, praise, spam"}),
					n("switch", "logic.switch", 640, 220, map[string]string{"value": "{{nodes.category.category}}", "case1": "complaint"}),
					n("mail", "mail.send", 920, 80, map[string]string{"document_id": "", "recipients": "support@example.com", "subject": "Complaint: {{trigger.object.key}}", AllowAIKey: "true"}),
					n("status", "object.set_field", 920, 360, map[string]string{"object_id": "{{trigger.event.id}}", "field": "status", "value": "{{nodes.category.category}}"}),
				},
				Connections: []Connection{c("start", "", "category"), c("category", "", "switch"), c("switch", "case1", "mail"), c("switch", "default", "status")},
			}},
		{Key: "daily-digest", Name: "Daily overview of new objects", Icon: "event_note",
			Description: "Every evening: find new objects of the last 24 hours and send an AI summary by email.",
			Graph: Graph{
				Nodes: []Node{
					n("start", "trigger.schedule", 80, 200, map[string]string{"mode": "daily", "time": "18:00"}),
					n("new_items", "object.list", 360, 200, map[string]string{"created_since_minutes": "1440", "limit": "50"}),
					n("any_new", "logic.filter", 640, 200, map[string]string{"left": "{{nodes.new_items.total}}", "operator": "gt", "right": "0"}),
					n("text", "ai.text", 920, 200, map[string]string{"prompt": "Summarize today's new entries as a short list:\n{{nodes.new_items.items | json | truncate:6000}}"}),
					n("mail", "mail.send", 1200, 200, map[string]string{"document_id": "", "recipients": "team@example.com", "subject": "{{nodes.new_items.total}} new entries", "data_json": "{\"summary\": \"{{nodes.text.text}}\"}", AllowAIKey: "true"}),
				},
				Connections: []Connection{c("start", "", "new_items"), c("new_items", "", "any_new"), c("any_new", "", "text"), c("text", "", "mail")},
			}},
	}
}

func DraftSystemPrompt() string {
	var b strings.Builder
	b.WriteString(`You design automations for the CMS TonkaGo as a JSON graph.
Answer only with a JSON object:
{"name": "...", "description": "...", "nodes": [{"id": "short_id", "type": "...", "name": "...", "params": {"key": "value"}}], "connections": [{"from": "id", "port": "main", "to": "id"}]}
Rules:
- Exactly one trigger (type starts with "trigger."), always the first node.
- ids: lower case, a-z, 0-9, _ (e.g. "ai_text").
- All param values are strings. Expressions: {{trigger.event.id}}, {{trigger.object.data.FIELD}}, {{trigger.payload.FIELD}}, {{nodes.ID.OUTPUT}}, {{vars.NAME}}, {{item}}, {{now.date}}. Filters: | json, | upper, | truncate:80, | default:"x".
- Ports: "main"; If/then: "true"/"false"; Switch: "case1".."case4","default"; For each: "each"/"done"; error output: "error".
- No loops in the connections. No user, password or role actions.
- Leave unknown IDs (classes, email documents) empty, the user fills them in.
- Write name and description in the language of the request.
Available nodes (type: description | params | outputs):
`)
	for _, nt := range NodeTypes {
		keys := make([]string, 0, len(nt.Params))
		for _, p := range nt.Params {
			if p.Key == AllowAIKey {
				continue // only a person may set it
			}
			key := p.Key
			if p.Required {
				key += "*"
			}
			if len(p.Options) > 0 {
				key += "(" + strings.Join(nonEmpty(p.Options), "|") + ")"
			}
			keys = append(keys, key)
		}
		fmt.Fprintf(&b, "- %s: %s | %s | %s\n", nt.Type, nt.Description, strings.Join(keys, ", "), strings.Join(nt.Produces, ", "))
	}
	return b.String()
}

func nonEmpty(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// AutoLayout places nodes in columns by their distance from the
// Trigger (used for AI drafts and the editor's "Arrange automatically").
func AutoLayout(g *Graph) {
	trigger := g.Trigger()
	if trigger == nil {
		for i := range g.Nodes {
			g.Nodes[i].X, g.Nodes[i].Y = 80+float64(i)*280, 200
		}
		return
	}
	level := map[string]int{trigger.ID: 0}
	queue := []string{trigger.ID}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, conn := range g.Connections {
			if conn.From != id {
				continue
			}
			if l, ok := level[conn.To]; !ok || l < level[id]+1 {
				if level[id]+1 < len(g.Nodes)+1 {
					level[conn.To] = level[id] + 1
					queue = append(queue, conn.To)
				}
			}
		}
	}
	rows := map[int]int{}
	for i := range g.Nodes {
		l, ok := level[g.Nodes[i].ID]
		if !ok {
			l = 0
		}
		g.Nodes[i].X = 80 + float64(l)*280
		g.Nodes[i].Y = 80 + float64(rows[l])*150
		rows[l]++
	}
}

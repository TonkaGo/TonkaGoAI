package automation

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
)

// Template is a ready-made flow offered in the "Neuer Flow" dialog.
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
		{Key: "blank", Name: "Leerer Flow", Icon: "add", Description: "Nur ein manueller Auslöser – alles Weitere per Drag & Drop.",
			Graph: Graph{Nodes: []Node{n("start", "trigger.manual", 80, 200, nil)}}},
		{Key: "seo-title", Name: "SEO-Titel bei Veröffentlichung", Icon: "travel_explore",
			Description: "Wird eine Seite ohne SEO-Titel veröffentlicht, schreibt die KI einen passenden Titel.",
			Graph: Graph{
				Nodes: []Node{
					n("start", "trigger.element", 80, 200, map[string]string{"kind": "document", "actions": "publish"}),
					n("seite", "document.get", 360, 200, map[string]string{"document_id": "{{trigger.event.id}}"}),
					n("ohne_titel", "logic.if", 640, 200, map[string]string{"left": "{{nodes.seite.document.seo_title}}", "operator": "empty"}),
					n("titel", "ai.text", 920, 140, map[string]string{"prompt": "Schreibe einen SEO-Titel (höchstens 60 Zeichen, ohne Anführungszeichen) für diese Seite:\n\n{{nodes.seite.text | truncate:3000}}", "max_tokens": "60"}),
					n("speichern", "document.update", 1200, 140, map[string]string{"document_id": "{{trigger.event.id}}", "seo_title": "{{nodes.titel.text | truncate:60}}"}),
				},
				Connections: []Connection{c("start", "", "seite"), c("seite", "", "ohne_titel"), c("ohne_titel", PortTrue, "titel"), c("titel", "", "speichern")},
			}},
		{Key: "summary-field", Name: "Neues Objekt: KI-Zusammenfassung", Icon: "summarize",
			Description: "Legt jemand ein Objekt an, fasst die KI seine Felder zusammen und schreibt das Ergebnis in ein Feld (Feldname anpassen).",
			Graph: Graph{
				Nodes: []Node{
					n("start", "trigger.element", 80, 200, map[string]string{"kind": "object", "actions": "create"}),
					n("zusammenfassung", "ai.summarize", 360, 200, map[string]string{"input": "{{trigger.object.data | json}}", "length": "short"}),
					n("feld", "object.set_field", 640, 200, map[string]string{"object_id": "{{trigger.event.id}}", "field": "teaser", "value": "{{nodes.zusammenfassung.text}}"}),
				},
				Connections: []Connection{c("start", "", "zusammenfassung"), c("zusammenfassung", "", "feld")},
			}},
		{Key: "weekly-check", Name: "Wöchentliche Website-Prüfung", Icon: "fact_check",
			Description: "Jeden Montag 07:00: Website prüfen und bei Befunden eine E-Mail senden (E-Mail-Dokument wählen).",
			Graph: Graph{
				Nodes: []Node{
					n("start", "trigger.schedule", 80, 200, map[string]string{"mode": "weekly", "time": "07:00", "weekdays": "1"}),
					n("pruefung", "ai.site_check", 360, 200, nil),
					n("befunde", "logic.if", 640, 200, map[string]string{"left": "{{nodes.pruefung.count}}", "operator": "gt", "right": "0"}),
					n("mail", "mail.send", 920, 140, map[string]string{"document_id": "", "recipients": "webmaster@example.com", "subject": "{{nodes.pruefung.count}} Hinweise auf der Website", "data_json": "{\"summary\": \"{{nodes.pruefung.summary}}\"}"}),
					n("ok", "util.log", 920, 280, map[string]string{"message": "Keine Befunde"}),
				},
				Connections: []Connection{c("start", "", "pruefung"), c("pruefung", "", "befunde"), c("befunde", PortTrue, "mail"), c("befunde", PortFalse, "ok")},
			}},
		{Key: "webhook-object", Name: "Webhook → Objekt anlegen", Icon: "webhook",
			Description: "Ein externes System schickt Text per POST; die KI liest die Felder aus und legt ein Objekt an (Klasse wählen).",
			Graph: Graph{
				Nodes: []Node{
					n("start", "trigger.webhook", 80, 200, map[string]string{"webhook_token": NewWebhookToken()}),
					n("lesen", "ai.extract", 360, 200, map[string]string{"input": "{{trigger.body}}", "fields": "name, email, nachricht"}),
					n("anlegen", "object.create", 640, 200, map[string]string{"class_key": "", "key": "anfrage-{{now.unix}}", "folder_path": "/eingang/{{now.year}}", "data_json": "{{nodes.lesen.data}}"}),
					n("antwort", "logic.set", 920, 200, map[string]string{"assignments": "response = {{nodes.anlegen.id}}"}),
				},
				Connections: []Connection{c("start", "", "lesen"), c("lesen", "", "anlegen"), c("anlegen", "", "antwort")},
			}},
		{Key: "price-watch", Name: "Feldänderung melden", Icon: "notifications_active",
			Description: "Ändert sich der Preis eines Objekts, geht eine Meldung an einen Chat-Webhook (Slack/Teams).",
			Graph: Graph{
				Nodes: []Node{
					n("start", "trigger.element", 80, 200, map[string]string{"kind": "object", "actions": "save", "watch_fields": "price"}),
					n("melden", "http.request", 360, 200, map[string]string{"method": "POST", "url": "https://hooks.slack.com/services/…", "body": "{\"text\": \"Neuer Preis für {{trigger.object.key}}: {{trigger.object.data.price}}\"}"}),
				},
				Connections: []Connection{c("start", "", "melden")},
			}},
		{Key: "classify-inquiry", Name: "Anfragen mit KI sortieren", Icon: "label",
			Description: "Neue Anfrage-Objekte werden klassifiziert; Beschwerden gehen per Mail, Spam wird gelöscht, der Rest bekommt einen Status.",
			Graph: Graph{
				Nodes: []Node{
					n("start", "trigger.element", 80, 220, map[string]string{"kind": "object", "actions": "create"}),
					n("kategorie", "ai.classify", 360, 220, map[string]string{"input": "{{trigger.object.data | json}}", "categories": "frage, beschwerde, lob, spam"}),
					n("weiche", "logic.switch", 640, 220, map[string]string{"value": "{{nodes.kategorie.category}}", "case1": "beschwerde", "case2": "spam"}),
					n("mail", "mail.send", 920, 80, map[string]string{"document_id": "", "recipients": "support@example.com", "subject": "Beschwerde: {{trigger.object.key}}"}),
					n("loeschen", "object.delete", 920, 220, map[string]string{"object_id": "{{trigger.event.id}}"}),
					n("status", "object.set_field", 920, 360, map[string]string{"object_id": "{{trigger.event.id}}", "field": "status", "value": "{{nodes.kategorie.category}}"}),
				},
				Connections: []Connection{c("start", "", "kategorie"), c("kategorie", "", "weiche"), c("weiche", "case1", "mail"), c("weiche", "case2", "loeschen"), c("weiche", "default", "status")},
			}},
		{Key: "daily-digest", Name: "Tägliche Übersicht neuer Objekte", Icon: "event_note",
			Description: "Jeden Abend: neue Objekte der letzten 24 Stunden suchen und eine KI-Zusammenfassung per Mail versenden.",
			Graph: Graph{
				Nodes: []Node{
					n("start", "trigger.schedule", 80, 200, map[string]string{"mode": "daily", "time": "18:00"}),
					n("neu", "object.list", 360, 200, map[string]string{"created_since_minutes": "1440", "limit": "50"}),
					n("vorhanden", "logic.filter", 640, 200, map[string]string{"left": "{{nodes.neu.total}}", "operator": "gt", "right": "0"}),
					n("text", "ai.text", 920, 200, map[string]string{"prompt": "Fasse die neuen Einträge des Tages als kurze Liste zusammen:\n{{nodes.neu.items | json | truncate:6000}}"}),
					n("mail", "mail.send", 1200, 200, map[string]string{"document_id": "", "recipients": "team@example.com", "subject": "{{nodes.neu.total}} neue Einträge", "data_json": "{\"summary\": \"{{nodes.text.text}}\"}"}),
				},
				Connections: []Connection{c("start", "", "neu"), c("neu", "", "vorhanden"), c("vorhanden", "", "text"), c("text", "", "mail")},
			}},
	}
}

func DraftSystemPrompt() string {
	var b strings.Builder
	b.WriteString(`Du entwirfst Automatisierungen für das CMS TonkaGo als JSON-Graph.
Antworte ausschließlich mit einem JSON-Objekt:
{"name": "...", "description": "...", "nodes": [{"id": "kurz_id", "type": "...", "name": "...", "params": {"key": "Wert"}}], "connections": [{"from": "id", "port": "main", "to": "id"}]}
Regeln:
- Genau ein Auslöser (type beginnt mit "trigger."), immer der erste Knoten.
- ids: kleingeschrieben, a-z, 0-9, _ (z. B. "ki_text").
- Alle Param-Werte sind Strings. Ausdrücke: {{trigger.event.id}}, {{trigger.object.data.FELD}}, {{trigger.payload.FELD}}, {{nodes.ID.AUSGABE}}, {{vars.NAME}}, {{item}}, {{now.date}}. Filter: | json, | upper, | truncate:80, | default:"x".
- Ports: "main"; Wenn/Dann: "true"/"false"; Weiche: "case1".."case4","default"; Für jedes: "each"/"done"; Fehlerausgang: "error".
- Keine Schleifen in den Verbindungen. Keine Benutzer-, Passwort- oder Rollen-Aktionen.
- Unbekannte IDs (Klassen, E-Mail-Dokumente) leer lassen, der Nutzer ergänzt sie.
Verfügbare Knoten (type: Beschreibung | Params | Ausgaben):
`)
	for _, nt := range NodeTypes {
		keys := make([]string, 0, len(nt.Params))
		for _, p := range nt.Params {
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
// Trigger (used for AI drafts and the editor's "Anordnen").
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

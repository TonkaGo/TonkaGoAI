package tonkagoai

import "github.com/tonkago/tonkago/bundle"

// Node catalog of the automation editor. It is the single source of
// truth for the editor UI (palette, inspector forms, ports), the graph
// validation, the AI flow draft prompt and the documentation
// (docs/automations.md lists the same types).

// Node categories (palette groups).
const (
	categoryTrigger = "trigger"
	categoryLogic   = "logic"
	categoryData    = "data"
	categoryAI      = "ai"
	categoryOutput  = "output"
)

// Ports. Action nodes have a main output and an optional error output
// (followed when the node fails); IF splits into true/false, the loop
// into each/done.
const (
	portMain  = "main"
	portError = "error"
	portTrue  = "true"
	portFalse = "false"
	portEach  = "each"
	portDone  = "done"
)

// nodeParam describes one inspector field. Values are always strings
// and may contain {{expressions}} (see flow_expr.go).
type nodeParam struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Type        string   `json:"type"` // text | textarea | number | select | bool | json | class | language | code | condition
	Options     []string `json:"options,omitempty"`
	OptionNames []string `json:"option_names,omitempty"`
	Default     string   `json:"default,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Help        string   `json:"help,omitempty"`
	Required    bool     `json:"required,omitempty"`
}

// nodeType describes one node kind of the palette.
type nodeType struct {
	Type        string      `json:"type"`
	Category    string      `json:"category"`
	Label       string      `json:"label"`
	Icon        string      `json:"icon"`
	Description string      `json:"description"`
	Outputs     []string    `json:"outputs"`
	Params      []nodeParam `json:"params"`
	// Produces documents the output keys a later node can reference as
	// {{nodes.<id>.<key>}} (shown in the variable picker).
	Produces []string `json:"produces,omitempty"`
}

var conditionOperators = []string{"equals", "not_equals", "contains", "not_contains", "starts_with", "ends_with", "gt", "gte", "lt", "lte", "empty", "not_empty", "regex", "is_true"}
var conditionOperatorNames = []string{"ist gleich", "ist ungleich", "enthält", "enthält nicht", "beginnt mit", "endet mit", "größer als", "größer gleich", "kleiner als", "kleiner gleich", "ist leer", "ist nicht leer", "passt auf Regex", "ist wahr"}

var elementKinds = []string{"object", "document", "asset"}
var elementKindNames = []string{"Objekt", "Seite / Dokument", "Asset"}

var publishedChoice = []string{"", "true", "false"}
var publishedChoiceNames = []string{"egal", "nur veröffentlichte", "nur unveröffentlichte"}

var actionPorts = []string{portMain, portError}

// flowNodeTypes is the full catalog in palette order.
var flowNodeTypes = []nodeType{
	// --- Triggers ---------------------------------------------------
	{Type: "trigger.manual", Category: categoryTrigger, Label: "Manuell", Icon: "play_arrow",
		Description: "Startet nur per Klick auf „Testlauf“ oder „Ausführen“. Optionale Test-Daten stehen als {{trigger.payload}} bereit.",
		Outputs:     []string{portMain}, Params: []nodeParam{}, Produces: []string{"payload"}},
	{Type: "trigger.schedule", Category: categoryTrigger, Label: "Zeitplan", Icon: "schedule",
		Description: "Läuft regelmäßig: im Intervall, täglich oder an bestimmten Wochentagen zur gewählten Uhrzeit.",
		Outputs:     []string{portMain}, Produces: []string{"scheduled_at"},
		Params: []nodeParam{
			{Key: "mode", Label: "Rhythmus", Type: "select", Options: []string{"interval", "daily", "weekly"}, OptionNames: []string{"Intervall", "Täglich", "Wöchentlich"}, Default: "interval"},
			{Key: "every_minutes", Label: "Alle … Minuten", Type: "number", Default: "60", Help: "Nur bei Intervall (mindestens 1)."},
			{Key: "time", Label: "Uhrzeit", Type: "text", Placeholder: "07:30", Help: "HH:MM, bei Täglich/Wöchentlich."},
			{Key: "weekdays", Label: "Wochentage", Type: "text", Placeholder: "1,2,3,4,5", Help: "1=Mo … 7=So, bei Wöchentlich."},
			{Key: "timezone", Label: "Zeitzone", Type: "text", Placeholder: "Europe/Zurich", Help: "Leer = Serverzeit."},
		}},
	{Type: "trigger.element", Category: categoryTrigger, Label: "Element-Ereignis", Icon: "notifications_active",
		Description: "Reagiert sofort, wenn im CMS ein Objekt, eine Seite oder ein Asset angelegt, gespeichert, veröffentlicht, verschoben, umbenannt oder gelöscht wird.",
		Outputs:     []string{portMain}, Produces: []string{"event.kind", "event.action", "event.id", "event.path", "object", "document", "asset", "changed"},
		Params: []nodeParam{
			{Key: "kind", Label: "Elementtyp", Type: "select", Options: elementKinds, OptionNames: elementKindNames, Default: "object", Required: true},
			{Key: "actions", Label: "Ereignisse", Type: "text", Default: "create", Required: true,
				Help: "Kommagetrennt: create, save, publish, unpublish, delete, move, rename."},
			{Key: "class_key", Label: "Klasse", Type: "class", Help: "Nur Objekte dieser Klasse (leer = alle)."},
			{Key: "path_prefix", Label: "Pfad beginnt mit", Type: "text", Placeholder: "/produkte"},
			{Key: "watch_fields", Label: "Nur wenn sich Felder ändern", Type: "text", Placeholder: "price,status",
				Help: "Nur Objekte: löst nur aus, wenn sich einer dieser Feldwerte seit dem letzten Lauf geändert hat. Geänderte Felder stehen in {{trigger.changed}}."},
			{Key: "allow_chain", Label: "Auch auf Änderungen anderer Automatisierungen reagieren", Type: "bool", Default: "false",
				Help: "Aus = Änderungen durch Flows lösen nichts aus (Schutz vor Schleifen). Ein Flow löst sich nie selbst aus; maximal 3 Ebenen."},
		}},
	{Type: "trigger.event", Category: categoryTrigger, Label: "Ereignis", Icon: "bolt",
		Description: "Reagiert auf Ereignisse des Event-Busses: Formulare (form.submitted), Newsletter (newsletter.campaign.completed, newsletter.confirmed), Mails (mail.sent, mail.failed), 404 (page.not_found), Suche ohne Treffer (search.no_results), fehlgeschlagene Jobs (job.failed), Element-Ereignisse (z. B. document.publish) und eigene Ereignisse aus Controllern (custom.*) oder Bundles. Sicherheitsereignisse sind ausgenommen.",
		Outputs:     []string{portMain}, Produces: []string{"event.name", "event.data", "event.kind", "event.id", "event.path", "object", "document", "asset"},
		Params: []nodeParam{
			{Key: "events", Label: "Ereignisse", Type: "text", Placeholder: "form.submitted, custom.order.*", Required: true,
				Help: "Kommagetrennt; „bereich.*“ für alle eines Bereichs. Die Daten stehen in {{trigger.event.data}}, siehe Ereignis-Log im Studio."},
			{Key: "allow_chain", Label: "Auch auf Ereignisse anderer Automatisierungen reagieren", Type: "bool", Default: "false",
				Help: "Aus = Ereignisse, die Flows auslösen, starten nichts (Schutz vor Schleifen). Maximal 3 Ebenen."},
		}},
	{Type: "trigger.webhook", Category: categoryTrigger, Label: "Webhook", Icon: "webhook",
		Description: "Startet bei POST /b/ai/webhook/{token}. Der JSON-Body steht als {{trigger.payload}} bereit; setzt der Flow die Variable „response“, kommt sie in der Antwort zurück.",
		Outputs:     []string{portMain}, Produces: []string{"payload", "body"},
		Params: []nodeParam{
			{Key: "webhook_token", Label: "Token", Type: "text", Required: true, Help: "Mindestens 32 Zeichen (A–Z, a–z, 0–9, - und _). Im Editor erzeugen lassen."},
		}},

	// --- Logic ------------------------------------------------------
	{Type: "logic.if", Category: categoryLogic, Label: "Wenn / Dann", Icon: "call_split",
		Description: "Verzweigt nach einer Bedingung in „wahr“ und „falsch“.",
		Outputs:     []string{portTrue, portFalse}, Produces: []string{"result"},
		Params: conditionParams()},
	{Type: "logic.filter", Category: categoryLogic, Label: "Filter", Icon: "filter_alt",
		Description: "Läuft nur weiter, wenn die Bedingung zutrifft; sonst endet dieser Zweig ohne Fehler.",
		Outputs:     []string{portMain}, Produces: []string{"result"},
		Params: conditionParams()},
	{Type: "logic.switch", Category: categoryLogic, Label: "Weiche", Icon: "alt_route",
		Description: "Vergleicht einen Wert mit bis zu vier Fällen und folgt dem passenden Ausgang (sonst „default“).",
		Outputs:     []string{"case1", "case2", "case3", "case4", "default"}, Produces: []string{"value", "matched"},
		Params: []nodeParam{
			{Key: "value", Label: "Wert", Type: "text", Required: true, Placeholder: "{{trigger.object.data.status}}"},
			{Key: "case1", Label: "Fall 1", Type: "text"},
			{Key: "case2", Label: "Fall 2", Type: "text"},
			{Key: "case3", Label: "Fall 3", Type: "text"},
			{Key: "case4", Label: "Fall 4", Type: "text"},
		}},
	{Type: "logic.set", Category: categoryLogic, Label: "Variablen setzen", Icon: "data_object",
		Description: "Setzt Variablen ({{vars.name}}), eine pro Zeile im Format name = Wert.",
		Outputs:     []string{portMain}, Produces: []string{"vars"},
		Params: []nodeParam{
			{Key: "assignments", Label: "Zuweisungen", Type: "textarea", Required: true, Placeholder: "titel = {{trigger.object.data.title}}\nstatus = neu"},
		}},
	{Type: "logic.for_each", Category: categoryLogic, Label: "Für jedes Element", Icon: "repeat",
		Description: "Führt den Ausgang „each“ für jedes Listenelement aus ({{item}}, {{index}}) und danach „done“.",
		Outputs:     []string{portEach, portDone}, Produces: []string{"count"},
		Params: []nodeParam{
			{Key: "list", Label: "Liste", Type: "text", Required: true, Placeholder: "{{nodes.liste.items}}", Help: "Ausdruck, der eine Liste liefert, oder kommagetrennter Text."},
			{Key: "max", Label: "Höchstens", Type: "number", Default: "50", Help: "Obergrenze 200."},
		}},
	{Type: "logic.wait", Category: categoryLogic, Label: "Warten", Icon: "hourglass_top",
		Description: "Pausiert den Lauf kurz (höchstens 30 Sekunden), z. B. für externe Systeme.",
		Outputs:     []string{portMain},
		Params: []nodeParam{
			{Key: "seconds", Label: "Sekunden", Type: "number", Default: "5"},
		}},
	{Type: "logic.stop", Category: categoryLogic, Label: "Beenden", Icon: "stop_circle",
		Description: "Beendet den Lauf mit Status und Meldung.",
		Outputs:     []string{},
		Params: []nodeParam{
			{Key: "status", Label: "Status", Type: "select", Options: []string{"ok", "error"}, OptionNames: []string{"Erfolg", "Fehler"}, Default: "ok"},
			{Key: "message", Label: "Meldung", Type: "text"},
		}},

	// --- Data (core content, rights of the flow owner) ----------------
	{Type: "object.get", Category: categoryData, Label: "Objekt laden", Icon: "deployed_code",
		Description: "Lädt ein Objekt mit allen Feldern.", Outputs: actionPorts,
		Produces: []string{"object.id", "object.key", "object.path", "object.class_key", "object.published", "object.data"},
		Params:   []nodeParam{{Key: "object_id", Label: "Objekt-ID", Type: "text", Required: true, Placeholder: "{{trigger.event.id}}"}}},
	{Type: "object.list", Category: categoryData, Label: "Objekte suchen", Icon: "manage_search",
		Description: "Listet Objekte einer Klasse (optional Suchtext, Status, Ordner).", Outputs: actionPorts,
		Produces: []string{"items", "total", "first"},
		Params: []nodeParam{
			{Key: "class_key", Label: "Klasse", Type: "class"},
			{Key: "query", Label: "Suchtext", Type: "text"},
			{Key: "published", Label: "Status", Type: "select", Options: publishedChoice, OptionNames: publishedChoiceNames},
			{Key: "parent_id", Label: "Ordner-ID", Type: "text"},
			{Key: "created_since_minutes", Label: "Angelegt in den letzten … Minuten", Type: "number"},
			{Key: "limit", Label: "Anzahl", Type: "number", Default: "20", Help: "Höchstens 100."},
		}},
	{Type: "object.create", Category: categoryData, Label: "Objekt anlegen", Icon: "add_box",
		Description: "Legt ein Objekt an (Felder als JSON).", Outputs: actionPorts,
		Produces: []string{"id", "key", "path"},
		Params: []nodeParam{
			{Key: "class_key", Label: "Klasse", Type: "class", Required: true},
			{Key: "key", Label: "Schlüssel", Type: "text", Required: true, Placeholder: "{{vars.slug}}"},
			{Key: "parent_id", Label: "Ordner-ID", Type: "text"},
			{Key: "folder_path", Label: "oder Ordnerpfad", Type: "text", Placeholder: "/import/2026", Help: "Wird bei Bedarf angelegt."},
			{Key: "data_json", Label: "Felder (JSON)", Type: "json", Placeholder: "{\"title\": \"{{trigger.payload.title}}\"}"},
			{Key: "published", Label: "Veröffentlichen", Type: "bool", Default: "false"},
		}},
	{Type: "object.update", Category: categoryData, Label: "Objekt ändern", Icon: "edit_note",
		Description: "Schreibt Felder eines Objekts. „Zusammenführen“ behält alle anderen Felder.", Outputs: actionPorts,
		Produces: []string{"id"},
		Params: []nodeParam{
			{Key: "object_id", Label: "Objekt-ID", Type: "text", Required: true, Placeholder: "{{trigger.event.id}}"},
			{Key: "data_json", Label: "Felder (JSON)", Type: "json", Required: true},
			{Key: "merge", Label: "Zusammenführen", Type: "bool", Default: "true"},
		}},
	{Type: "object.set_field", Category: categoryData, Label: "Objektfeld setzen", Icon: "edit",
		Description: "Setzt genau ein Feld eines Objekts (alle anderen bleiben).", Outputs: actionPorts,
		Produces: []string{"id"},
		Params: []nodeParam{
			{Key: "object_id", Label: "Objekt-ID", Type: "text", Required: true, Placeholder: "{{trigger.event.id}}"},
			{Key: "field", Label: "Feld", Type: "text", Required: true},
			{Key: "value", Label: "Wert", Type: "textarea", Placeholder: "{{nodes.ki.text}}"},
		}},
	{Type: "object.publish", Category: categoryData, Label: "Objekt veröffentlichen", Icon: "publish",
		Description: "Veröffentlicht ein Objekt oder zieht es zurück.", Outputs: actionPorts,
		Params: []nodeParam{
			{Key: "object_id", Label: "Objekt-ID", Type: "text", Required: true},
			{Key: "published", Label: "Veröffentlichen (aus = zurückziehen)", Type: "bool", Default: "true"},
		}},
	{Type: "object.delete", Category: categoryData, Label: "Objekt löschen", Icon: "delete",
		Description: "Verschiebt ein Objekt in den Papierkorb.", Outputs: actionPorts,
		Params: []nodeParam{{Key: "object_id", Label: "Objekt-ID", Type: "text", Required: true}}},
	{Type: "object.translate", Category: categoryAI, Label: "Objekt übersetzen", Icon: "translate",
		Description: "Übersetzt die Textfelder eines Objekts mit KI und speichert sie.", Outputs: actionPorts,
		Produces: []string{"changed"},
		Params:   []nodeParam{{Key: "object_id", Label: "Objekt-ID", Type: "text", Required: true}}},
	{Type: "document.get", Category: categoryData, Label: "Seite laden", Icon: "description",
		Description: "Lädt eine Seite mit Einstellungen und Editables.", Outputs: actionPorts,
		Produces: []string{"document.id", "document.path", "document.language", "document.seo_title", "editables", "text"},
		Params:   []nodeParam{{Key: "document_id", Label: "Seiten-ID", Type: "text", Required: true}}},
	{Type: "document.list", Category: categoryData, Label: "Seiten suchen", Icon: "find_in_page",
		Description: "Listet Seiten nach Typ, Pfad, Sprache und Status.", Outputs: actionPorts,
		Produces: []string{"items", "total", "first"},
		Params: []nodeParam{
			{Key: "type", Label: "Typ", Type: "select", Options: []string{"", bundle.DocumentTypeDocument, bundle.DocumentTypeSnippet, bundle.DocumentTypeLink, bundle.DocumentTypeFolder, bundle.DocumentTypeEmail}, OptionNames: []string{"alle", "Seite", "Snippet", "Link", "Ordner", "E-Mail"}},
			{Key: "path_prefix", Label: "Pfad beginnt mit", Type: "text"},
			{Key: "language", Label: "Sprache", Type: "language"},
			{Key: "published", Label: "Status", Type: "select", Options: publishedChoice, OptionNames: publishedChoiceNames},
			{Key: "query", Label: "Suchtext", Type: "text"},
			{Key: "updated_since_minutes", Label: "Geändert in den letzten … Minuten", Type: "number"},
			{Key: "limit", Label: "Anzahl", Type: "number", Default: "20"},
		}},
	{Type: "document.create", Category: categoryData, Label: "Seite anlegen", Icon: "note_add",
		Description: "Legt eine Seite an, optional mit Inhalten (Editables-JSON) und veröffentlicht.", Outputs: actionPorts,
		Produces: []string{"id", "key", "path"},
		Params: []nodeParam{
			{Key: "key", Label: "Schlüssel", Type: "text", Required: true},
			{Key: "parent_id", Label: "Eltern-ID", Type: "text"},
			{Key: "type", Label: "Typ", Type: "select", Options: []string{bundle.DocumentTypeDocument, bundle.DocumentTypeSnippet, bundle.DocumentTypeLink, bundle.DocumentTypeFolder, bundle.DocumentTypeEmail}, OptionNames: []string{"Seite", "Snippet", "Link", "Ordner", "E-Mail"}, Default: bundle.DocumentTypeDocument},
			{Key: "template", Label: "Template", Type: "text"},
			{Key: "language", Label: "Sprache", Type: "language"},
			{Key: "seo_title", Label: "SEO-Titel", Type: "text"},
			{Key: "nav_name", Label: "Navigationsname", Type: "text"},
			{Key: "editables_json", Label: "Inhalte (JSON)", Type: "json", Placeholder: "[{\"name\":\"headline\",\"type\":\"input\",\"data\":{\"text\":\"…\"}}]"},
			{Key: "published", Label: "Veröffentlichen", Type: "bool", Default: "false"},
		}},
	{Type: "document.update", Category: categoryData, Label: "Seite ändern", Icon: "edit_document",
		Description: "Speichert Inhalte (Entwurf oder veröffentlicht) oder SEO-Titel/Navigationsname.", Outputs: actionPorts,
		Params: []nodeParam{
			{Key: "document_id", Label: "Seiten-ID", Type: "text", Required: true},
			{Key: "editables_json", Label: "Inhalte (JSON)", Type: "json"},
			{Key: "seo_title", Label: "SEO-Titel", Type: "text"},
			{Key: "nav_name", Label: "Navigationsname", Type: "text"},
			{Key: "published", Label: "Inhalte direkt veröffentlichen", Type: "bool", Default: "false"},
		}},
	{Type: "document.publish", Category: categoryData, Label: "Seite veröffentlichen", Icon: "publish",
		Description: "Veröffentlicht den aktuellen Entwurf oder zieht die Seite zurück.", Outputs: actionPorts,
		Params: []nodeParam{
			{Key: "document_id", Label: "Seiten-ID", Type: "text", Required: true},
			{Key: "published", Label: "Veröffentlichen (aus = zurückziehen)", Type: "bool", Default: "true"},
		}},
	{Type: "document.delete", Category: categoryData, Label: "Seite löschen", Icon: "delete",
		Description: "Verschiebt eine Seite in den Papierkorb.", Outputs: actionPorts,
		Params: []nodeParam{{Key: "document_id", Label: "Seiten-ID", Type: "text", Required: true}}},
	{Type: "document.translate", Category: categoryAI, Label: "Seite übersetzen", Icon: "g_translate",
		Description: "Übersetzt die Text-Editables einer Seite mit KI und speichert sie als Entwurf in der Zielseite (z. B. der Sprachversion).", Outputs: actionPorts,
		Produces: []string{"changed", "target_language"},
		Params: []nodeParam{
			{Key: "document_id", Label: "Quellseite-ID", Type: "text", Required: true},
			{Key: "target_language", Label: "Zielsprache", Type: "language", Help: "Leer = nächste installierte Sprache."},
			{Key: "target_document_id", Label: "Zielseite-ID", Type: "text", Help: "Seite, in die der Entwurf gespeichert wird. Leer = nur übersetzen (Ausgabe), nichts speichern."},
		}},
	{Type: "folder.ensure", Category: categoryData, Label: "Objektordner sicherstellen", Icon: "create_new_folder",
		Description: "Legt einen Objektordner-Pfad an, falls er fehlt, und liefert seine ID.", Outputs: actionPorts,
		Produces: []string{"id"},
		Params:   []nodeParam{{Key: "path", Label: "Pfad", Type: "text", Required: true, Placeholder: "/import/{{now.year}}"}}},

	// --- AI ---------------------------------------------------------
	{Type: "ai.text", Category: categoryAI, Label: "KI: Text erzeugen", Icon: "auto_awesome",
		Description: "Erzeugt Text aus einem Prompt. Ergebnis in {{nodes.<id>.text}}.", Outputs: actionPorts,
		Produces: []string{"text", "html"},
		Params: []nodeParam{
			{Key: "prompt", Label: "Prompt", Type: "textarea", Required: true},
			{Key: "system", Label: "Rolle / Systemanweisung", Type: "textarea", Placeholder: "Du bist ein deutscher Redaktionsassistent."},
			{Key: "task", Label: "Anbieter-Aufgabe", Type: "select", Options: []string{"automate", "generate", "rewrite", "translate", "check", "default"}, OptionNames: []string{"Automatisierung", "Generierung", "Umschreiben", "Übersetzung", "Prüfung", "Standard"}, Default: "automate"},
			{Key: "max_tokens", Label: "Max. Länge (Tokens)", Type: "number", Default: "800"},
		}},
	{Type: "ai.summarize", Category: categoryAI, Label: "KI: Zusammenfassen", Icon: "summarize",
		Description: "Fasst Text zusammen (z. B. für Teaser oder Meta-Beschreibung).", Outputs: actionPorts,
		Produces: []string{"text"},
		Params: []nodeParam{
			{Key: "input", Label: "Text", Type: "textarea", Required: true},
			{Key: "length", Label: "Länge", Type: "select", Options: []string{"short", "medium", "long", "meta"}, OptionNames: []string{"kurz (1–2 Sätze)", "mittel (ein Absatz)", "lang", "Meta-Beschreibung (≤155 Zeichen)"}, Default: "short"},
		}},
	{Type: "ai.classify", Category: categoryAI, Label: "KI: Klassifizieren", Icon: "label",
		Description: "Ordnet Text genau einer Kategorie zu – ideal vor einer Weiche.", Outputs: actionPorts,
		Produces: []string{"category"},
		Params: []nodeParam{
			{Key: "input", Label: "Text", Type: "textarea", Required: true},
			{Key: "categories", Label: "Kategorien", Type: "text", Required: true, Placeholder: "lob, frage, beschwerde, spam"},
			{Key: "instructions", Label: "Hinweise", Type: "textarea"},
		}},
	{Type: "ai.extract", Category: categoryAI, Label: "KI: Daten extrahieren", Icon: "data_array",
		Description: "Liest strukturierte Felder (JSON) aus freiem Text, z. B. Name, E-Mail, Datum.", Outputs: actionPorts,
		Produces: []string{"data"},
		Params: []nodeParam{
			{Key: "input", Label: "Text", Type: "textarea", Required: true},
			{Key: "fields", Label: "Felder", Type: "text", Required: true, Placeholder: "name, email, datum, betrag"},
			{Key: "instructions", Label: "Hinweise", Type: "textarea"},
		}},
	{Type: "ai.translate", Category: categoryAI, Label: "KI: Text übersetzen", Icon: "translate",
		Description: "Übersetzt einen Text in eine Zielsprache.", Outputs: actionPorts,
		Produces: []string{"text"},
		Params: []nodeParam{
			{Key: "input", Label: "Text", Type: "textarea", Required: true},
			{Key: "target_language", Label: "Zielsprache", Type: "language", Required: true},
		}},
	{Type: "ai.site_check", Category: categoryAI, Label: "Website-Prüfung", Icon: "fact_check",
		Description: "Prüft alle sichtbaren Seiten (SEO, Inhalte) und liefert die Befunde.", Outputs: actionPorts,
		Params: []nodeParam{}, Produces: []string{"scanned", "count", "findings", "summary"}},

	// --- Output / integration -----------------------------------------
	{Type: "mail.send", Category: categoryOutput, Label: "E-Mail senden", Icon: "mail",
		Description: "Sendet ein E-Mail-Dokument des CMS an Empfänger. Daten-JSON steht im Template bereit.", Outputs: actionPorts,
		Params: []nodeParam{
			{Key: "document_id", Label: "E-Mail-Dokument-ID", Type: "text", Required: true},
			{Key: "recipients", Label: "Empfänger", Type: "text", Required: true, Placeholder: "info@example.com, {{trigger.object.data.email}}"},
			{Key: "subject", Label: "Betreff (optional)", Type: "text"},
			{Key: "data_json", Label: "Template-Daten (JSON)", Type: "json"},
		}},
	{Type: "http.request", Category: categoryOutput, Label: "HTTP-Anfrage", Icon: "public",
		Description: "Ruft eine externe API auf (z. B. Slack, Teams, CRM). Antwort in {{nodes.<id>.json}}.", Outputs: actionPorts,
		Produces: []string{"status", "body", "json"},
		Params: []nodeParam{
			{Key: "method", Label: "Methode", Type: "select", Options: []string{"GET", "POST", "PUT", "PATCH", "DELETE"}, Default: "POST"},
			{Key: "url", Label: "URL", Type: "text", Required: true, Placeholder: "https://hooks.slack.com/services/…"},
			{Key: "headers", Label: "Header", Type: "textarea", Placeholder: "Content-Type: application/json"},
			{Key: "body", Label: "Body", Type: "code", Placeholder: "{\"text\": \"Neues Objekt: {{trigger.object.key}}\"}"},
			{Key: "allow_private", Label: "Interne Ziele erlauben (nur Admins)", Type: "bool", Default: "false"},
		}},
	{Type: "util.log", Category: categoryOutput, Label: "Protokoll", Icon: "notes",
		Description: "Schreibt eine Meldung ins Lauf-Protokoll.", Outputs: []string{portMain},
		Params: []nodeParam{{Key: "message", Label: "Meldung", Type: "textarea", Required: true}}},
}

func conditionParams() []nodeParam {
	return []nodeParam{
		{Key: "left", Label: "Wert", Type: "text", Required: true, Placeholder: "{{trigger.object.data.price}}"},
		{Key: "operator", Label: "Vergleich", Type: "select", Options: conditionOperators, OptionNames: conditionOperatorNames, Default: "equals"},
		{Key: "right", Label: "Vergleichswert", Type: "text"},
		{Key: "ignore_case", Label: "Groß/klein ignorieren", Type: "bool", Default: "true"},
	}
}

var flowNodeIndex = func() map[string]*nodeType {
	index := make(map[string]*nodeType, len(flowNodeTypes))
	for i := range flowNodeTypes {
		index[flowNodeTypes[i].Type] = &flowNodeTypes[i]
	}
	return index
}()

func lookupNodeType(t string) (*nodeType, bool) {
	nt, ok := flowNodeIndex[t]
	return nt, ok
}

func isTriggerType(t string) bool {
	nt, ok := lookupNodeType(t)
	return ok && nt.Category == categoryTrigger
}

func nodeHasPort(t, port string) bool {
	nt, ok := lookupNodeType(t)
	if !ok {
		return false
	}
	for _, p := range nt.Outputs {
		if p == port {
			return true
		}
	}
	return false
}

package automation

import (
	"github.com/TonkaGo/TonkaGoCore/bundle"
)

// Node catalog of the automation editor. It is the single source of
// truth for the editor UI (palette, inspector forms, ports), the graph
// validation, the AI flow draft prompt and the documentation
// (docs/automations.md lists the same types).

// Node categories (palette groups).
const (
	CategoryTrigger = "trigger"
	CategoryLogic   = "logic"
	CategoryData    = "data"
	CategoryAI      = "ai"
	CategoryOutput  = "output"
)

// Ports. Action nodes have a main output and an optional error output
// (followed when the node fails); IF splits into true/false, the loop
// into each/done.
const (
	PortMain  = "main"
	PortError = "error"
	PortTrue  = "true"
	PortFalse = "false"
	PortEach  = "each"
	PortDone  = "done"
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

// NodeType describes one node kind of the palette.
type NodeType struct {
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
var conditionOperatorNames = []string{"equals", "does not equal", "contains", "does not contain", "starts with", "ends with", "greater than", "greater than or equal", "less than", "less than or equal", "is empty", "is not empty", "matches regex", "is true"}

var elementKinds = []string{"object", "document", "asset"}
var elementKindNames = []string{"Object", "Page / document", "Asset"}

var publishedChoice = []string{"", "true", "false"}
var publishedChoiceNames = []string{"any", "published only", "unpublished only"}

var actionPorts = []string{PortMain, PortError}

// NodeTypes is the full catalog in palette order.
var NodeTypes = []NodeType{
	// --- Triggers ---------------------------------------------------
	{Type: "trigger.manual", Category: CategoryTrigger, Label: "Manual", Icon: "play_arrow",
		Description: "Starts only when you click “Test run” or “Run”. Optional test data is available as {{trigger.payload}}.",
		Outputs:     []string{PortMain}, Params: []nodeParam{}, Produces: []string{"payload"}},
	{Type: "trigger.schedule", Category: CategoryTrigger, Label: "Schedule", Icon: "schedule",
		Description: "Runs regularly: at an interval, daily or on certain weekdays at the chosen time.",
		Outputs:     []string{PortMain}, Produces: []string{"scheduled_at"},
		Params: []nodeParam{
			{Key: "mode", Label: "Frequency", Type: "select", Options: []string{"interval", "daily", "weekly"}, OptionNames: []string{"Interval", "Daily", "Weekly"}, Default: "interval"},
			{Key: "every_minutes", Label: "Every … minutes", Type: "number", Default: "60", Help: "Interval only (at least 1)."},
			{Key: "time", Label: "Time", Type: "text", Placeholder: "07:30", Help: "HH:MM, for daily or weekly."},
			{Key: "weekdays", Label: "Weekdays", Type: "text", Placeholder: "1,2,3,4,5", Help: "1=Mon … 7=Sun, for weekly."},
			{Key: "timezone", Label: "Time zone", Type: "text", Placeholder: "Europe/Zurich", Help: "Empty = server time."},
		}},
	{Type: "trigger.element", Category: CategoryTrigger, Label: "Element event", Icon: "notifications_active",
		Description: "Reacts immediately when an object, page or asset is created, saved, published, moved, renamed or deleted in the CMS.",
		Outputs:     []string{PortMain}, Produces: []string{"event.kind", "event.action", "event.id", "event.path", "object", "document", "asset", "changed"},
		Params: []nodeParam{
			{Key: "kind", Label: "Element type", Type: "select", Options: elementKinds, OptionNames: elementKindNames, Default: "object", Required: true},
			{Key: "actions", Label: "Events", Type: "text", Default: "create", Required: true,
				Help: "Comma-separated: create, save, publish, unpublish, delete, move, rename."},
			{Key: "class_key", Label: "Class", Type: "class", Help: "Only objects of this class (empty = all)."},
			{Key: "path_prefix", Label: "Path starts with", Type: "text", Placeholder: "/products"},
			{Key: "watch_fields", Label: "Only when fields change", Type: "text", Placeholder: "price,status",
				Help: "Objects only: triggers only when one of these field values has changed since the last run. Changed fields are in {{trigger.changed}}."},
			{Key: "allow_chain", Label: "Also react to changes made by other automations", Type: "bool", Default: "false",
				Help: "Off = changes made by flows trigger nothing (loop protection). A flow never triggers itself; 3 levels at most."},
		}},
	{Type: "trigger.event", Category: CategoryTrigger, Label: "Event", Icon: "bolt",
		Description: "Reacts to events of the event bus: forms (form.submitted), newsletter (newsletter.campaign.completed, newsletter.confirmed), mails (mail.sent, mail.failed), 404 (page.not_found), searches without results (search.no_results), failed jobs (job.failed), element events (e.g. document.publish) and your own events from controllers (custom.*) or bundles. Security events are excluded.",
		Outputs:     []string{PortMain}, Produces: []string{"event.name", "event.data", "event.kind", "event.id", "event.path", "object", "document", "asset"},
		Params: []nodeParam{
			{Key: "events", Label: "Events", Type: "text", Placeholder: "form.submitted, custom.order.*", Required: true,
				Help: "Comma-separated; “area.*” for all events of an area. The data is in {{trigger.event.data}}, see the event log in the Studio."},
			{Key: "allow_chain", Label: "Also react to events of other automations", Type: "bool", Default: "false",
				Help: "Off = events caused by flows start nothing (loop protection). 3 levels at most."},
		}},
	{Type: "trigger.webhook", Category: CategoryTrigger, Label: "Webhook", Icon: "webhook",
		Description: "Starts on POST /b/ai/webhook/{token}. The JSON body is available as {{trigger.payload}}; if the flow sets the variable “response”, it is returned in the reply.",
		Outputs:     []string{PortMain}, Produces: []string{"payload", "body"},
		Params: []nodeParam{
			{Key: "webhook_token", Label: "Token", Type: "text", Required: true, Help: "At least 32 characters (A–Z, a–z, 0–9, - and _). Generate it in the editor."},
		}},

	// --- Logic ------------------------------------------------------
	{Type: "logic.if", Category: CategoryLogic, Label: "If / then", Icon: "call_split",
		Description: "Branches into “true” and “false” based on a condition.",
		Outputs:     []string{PortTrue, PortFalse}, Produces: []string{"result"},
		Params: conditionParams()},
	{Type: "logic.filter", Category: CategoryLogic, Label: "Filter", Icon: "filter_alt",
		Description: "Continues only if the condition is met; otherwise this branch ends without an error.",
		Outputs:     []string{PortMain}, Produces: []string{"result"},
		Params: conditionParams()},
	{Type: "logic.switch", Category: CategoryLogic, Label: "Switch", Icon: "alt_route",
		Description: "Compares a value with up to four cases and follows the matching output (otherwise “default”).",
		Outputs:     []string{"case1", "case2", "case3", "case4", "default"}, Produces: []string{"value", "matched"},
		Params: []nodeParam{
			{Key: "value", Label: "Value", Type: "text", Required: true, Placeholder: "{{trigger.object.data.status}}"},
			{Key: "case1", Label: "Case 1", Type: "text"},
			{Key: "case2", Label: "Case 2", Type: "text"},
			{Key: "case3", Label: "Case 3", Type: "text"},
			{Key: "case4", Label: "Case 4", Type: "text"},
		}},
	{Type: "logic.set", Category: CategoryLogic, Label: "Set variables", Icon: "data_object",
		Description: "Sets variables ({{vars.name}}), one per line in the format name = value.",
		Outputs:     []string{PortMain}, Produces: []string{"vars"},
		Params: []nodeParam{
			{Key: "assignments", Label: "Assignments", Type: "textarea", Required: true, Placeholder: "title = {{trigger.object.data.title}}\nstatus = new"},
		}},
	{Type: "logic.for_each", Category: CategoryLogic, Label: "For each item", Icon: "repeat",
		Description: "Runs the output “each” for every list item ({{item}}, {{index}}) and then “done”.",
		Outputs:     []string{PortEach, PortDone}, Produces: []string{"count"},
		Params: []nodeParam{
			{Key: "list", Label: "List", Type: "text", Required: true, Placeholder: "{{nodes.list.items}}", Help: "Expression that returns a list, or comma-separated text."},
			{Key: "max", Label: "At most", Type: "number", Default: "50", Help: "Upper limit 200."},
		}},
	{Type: "logic.wait", Category: CategoryLogic, Label: "Wait", Icon: "hourglass_top",
		Description: "Pauses the run briefly (30 seconds at most), e.g. for external systems.",
		Outputs:     []string{PortMain},
		Params: []nodeParam{
			{Key: "seconds", Label: "Seconds", Type: "number", Default: "5"},
		}},
	{Type: "logic.stop", Category: CategoryLogic, Label: "Stop", Icon: "stop_circle",
		Description: "Ends the run with a status and message.",
		Outputs:     []string{},
		Params: []nodeParam{
			{Key: "status", Label: "Status", Type: "select", Options: []string{"ok", "error"}, OptionNames: []string{"Success", "Error"}, Default: "ok"},
			{Key: "message", Label: "Message", Type: "text"},
		}},

	// --- Data (core content, rights of the flow owner) ----------------
	{Type: "object.get", Category: CategoryData, Label: "Load object", Icon: "deployed_code",
		Description: "Loads an object with all fields.", Outputs: actionPorts,
		Produces: []string{"object.id", "object.key", "object.path", "object.class_key", "object.published", "object.data"},
		Params:   []nodeParam{{Key: "object_id", Label: "Object ID", Type: "text", Required: true, Placeholder: "{{trigger.event.id}}"}}},
	{Type: "object.list", Category: CategoryData, Label: "Search objects", Icon: "manage_search",
		Description: "Lists objects of a class (optional search text, status, folder).", Outputs: actionPorts,
		Produces: []string{"items", "total", "first"},
		Params: []nodeParam{
			{Key: "class_key", Label: "Class", Type: "class"},
			{Key: "query", Label: "Search text", Type: "text"},
			{Key: "published", Label: "Status", Type: "select", Options: publishedChoice, OptionNames: publishedChoiceNames},
			{Key: "parent_id", Label: "Folder ID", Type: "text"},
			{Key: "created_since_minutes", Label: "Created in the last … minutes", Type: "number"},
			{Key: "limit", Label: "Number", Type: "number", Default: "20", Help: "100 at most."},
		}},
	{Type: "object.create", Category: CategoryData, Label: "Create object", Icon: "add_box",
		Description: "Creates an object (fields as JSON).", Outputs: actionPorts,
		Produces: []string{"id", "key", "path"},
		Params: []nodeParam{
			{Key: "class_key", Label: "Class", Type: "class", Required: true},
			{Key: "key", Label: "Key", Type: "text", Required: true, Placeholder: "{{vars.slug}}"},
			{Key: "parent_id", Label: "Folder ID", Type: "text"},
			{Key: "folder_path", Label: "or folder path", Type: "text", Placeholder: "/import/2026", Help: "Created if needed."},
			{Key: "data_json", Label: "Fields (JSON)", Type: "json", Placeholder: "{\"title\": \"{{trigger.payload.title}}\"}"},
			{Key: "published", Label: "Publish", Type: "bool", Default: "false"},
			allowAIParam,
		}},
	{Type: "object.update", Category: CategoryData, Label: "Update object", Icon: "edit_note",
		Description: "Writes fields of an object. “Merge” keeps all other fields.", Outputs: actionPorts,
		Produces: []string{"id"},
		Params: []nodeParam{
			{Key: "object_id", Label: "Object ID", Type: "text", Required: true, Placeholder: "{{trigger.event.id}}"},
			{Key: "data_json", Label: "Fields (JSON)", Type: "json", Required: true},
			{Key: "merge", Label: "Merge", Type: "bool", Default: "true"},
		}},
	{Type: "object.set_field", Category: CategoryData, Label: "Set object field", Icon: "edit",
		Description: "Sets exactly one field of an object (all others stay).", Outputs: actionPorts,
		Produces: []string{"id"},
		Params: []nodeParam{
			{Key: "object_id", Label: "Object ID", Type: "text", Required: true, Placeholder: "{{trigger.event.id}}"},
			{Key: "field", Label: "Field", Type: "text", Required: true},
			{Key: "value", Label: "Value", Type: "textarea", Placeholder: "{{nodes.ai.text}}"},
		}},
	{Type: "object.publish", Category: CategoryData, Label: "Publish object", Icon: "publish",
		Description: "Publishes or unpublishes an object.", Outputs: actionPorts,
		Params: []nodeParam{
			{Key: "object_id", Label: "Object ID", Type: "text", Required: true},
			{Key: "published", Label: "Publish (off = unpublish)", Type: "bool", Default: "true"},
			allowAIParam,
		}},
	{Type: "object.delete", Category: CategoryData, Label: "Delete object", Icon: "delete",
		Description: "Moves an object to the trash.", Outputs: actionPorts,
		Params: []nodeParam{{Key: "object_id", Label: "Object ID", Type: "text", Required: true}, allowAIParam}},
	{Type: "object.translate", Category: CategoryAI, Label: "Translate object", Icon: "translate",
		Description: "Fills the missing translations of the text fields of an object with AI and saves them.", Outputs: actionPorts,
		Produces: []string{"changed"},
		Params:   []nodeParam{{Key: "object_id", Label: "Object ID", Type: "text", Required: true}}},
	{Type: "document.get", Category: CategoryData, Label: "Load page", Icon: "description",
		Description: "Loads a page with settings and editables.", Outputs: actionPorts,
		Produces: []string{"document.id", "document.path", "document.language", "document.seo_title", "editables", "text"},
		Params:   []nodeParam{{Key: "document_id", Label: "Page ID", Type: "text", Required: true}}},
	{Type: "document.list", Category: CategoryData, Label: "Search pages", Icon: "find_in_page",
		Description: "Lists pages by type, path, language and status.", Outputs: actionPorts,
		Produces: []string{"items", "total", "first"},
		Params: []nodeParam{
			{Key: "type", Label: "Type", Type: "select", Options: []string{"", bundle.DocumentTypeDocument, bundle.DocumentTypeSnippet, bundle.DocumentTypeLink, bundle.DocumentTypeFolder, bundle.DocumentTypeEmail}, OptionNames: []string{"all", "Page", "Snippet", "Link", "Folder", "Email"}},
			{Key: "path_prefix", Label: "Path starts with", Type: "text"},
			{Key: "language", Label: "Language", Type: "language"},
			{Key: "published", Label: "Status", Type: "select", Options: publishedChoice, OptionNames: publishedChoiceNames},
			{Key: "query", Label: "Search text", Type: "text"},
			{Key: "updated_since_minutes", Label: "Changed in the last … minutes", Type: "number"},
			{Key: "limit", Label: "Number", Type: "number", Default: "20"},
		}},
	{Type: "document.create", Category: CategoryData, Label: "Create page", Icon: "note_add",
		Description: "Creates a page, optionally with content (editables JSON) and published.", Outputs: actionPorts,
		Produces: []string{"id", "key", "path"},
		Params: []nodeParam{
			{Key: "key", Label: "Key", Type: "text", Required: true},
			{Key: "parent_id", Label: "Parent ID", Type: "text"},
			{Key: "type", Label: "Type", Type: "select", Options: []string{bundle.DocumentTypeDocument, bundle.DocumentTypeSnippet, bundle.DocumentTypeLink, bundle.DocumentTypeFolder, bundle.DocumentTypeEmail}, OptionNames: []string{"Page", "Snippet", "Link", "Folder", "Email"}, Default: bundle.DocumentTypeDocument},
			{Key: "template", Label: "Template", Type: "text"},
			{Key: "language", Label: "Language", Type: "language"},
			{Key: "seo_title", Label: "SEO title", Type: "text"},
			{Key: "nav_name", Label: "Navigation name", Type: "text"},
			{Key: "editables_json", Label: "Content (JSON)", Type: "json", Placeholder: "[{\"name\":\"headline\",\"type\":\"input\",\"data\":{\"text\":\"…\"}}]"},
			{Key: "published", Label: "Publish", Type: "bool", Default: "false"},
			allowAIParam,
		}},
	{Type: "document.update", Category: CategoryData, Label: "Update page", Icon: "edit_document",
		Description: "Saves content (draft or published) or SEO title/navigation name.", Outputs: actionPorts,
		Params: []nodeParam{
			{Key: "document_id", Label: "Page ID", Type: "text", Required: true},
			{Key: "editables_json", Label: "Content (JSON)", Type: "json"},
			{Key: "seo_title", Label: "SEO title", Type: "text"},
			{Key: "nav_name", Label: "Navigation name", Type: "text"},
			{Key: "published", Label: "Publish content directly", Type: "bool", Default: "false"},
			allowAIParam,
		}},
	{Type: "document.publish", Category: CategoryData, Label: "Publish page", Icon: "publish",
		Description: "Publishes the current draft or unpublishes the page.", Outputs: actionPorts,
		Params: []nodeParam{
			{Key: "document_id", Label: "Page ID", Type: "text", Required: true},
			{Key: "published", Label: "Publish (off = unpublish)", Type: "bool", Default: "true"},
			allowAIParam,
		}},
	{Type: "document.delete", Category: CategoryData, Label: "Delete page", Icon: "delete",
		Description: "Moves a page to the trash.", Outputs: actionPorts,
		Params: []nodeParam{{Key: "document_id", Label: "Page ID", Type: "text", Required: true}, allowAIParam}},
	{Type: "document.translate", Category: CategoryAI, Label: "Translate page", Icon: "g_translate",
		Description: "Translates the text editables of a page with AI and saves them as a draft in the target page (e.g. the language version).", Outputs: actionPorts,
		Produces: []string{"changed", "target_language"},
		Params: []nodeParam{
			{Key: "document_id", Label: "Source page ID", Type: "text", Required: true},
			{Key: "target_language", Label: "Target language", Type: "language", Help: "Empty = next installed language."},
			{Key: "target_document_id", Label: "Target page ID", Type: "text", Help: "Page in which the draft is saved. Empty = only translate (output), save nothing."},
		}},
	{Type: "folder.ensure", Category: CategoryData, Label: "Ensure object folder", Icon: "create_new_folder",
		Description: "Creates an object folder path if it is missing and returns its ID.", Outputs: actionPorts,
		Produces: []string{"id"},
		Params:   []nodeParam{{Key: "path", Label: "Path", Type: "text", Required: true, Placeholder: "/import/{{now.year}}"}}},

	// --- AI ---------------------------------------------------------
	{Type: "ai.text", Category: CategoryAI, Label: "AI: generate text", Icon: "auto_awesome",
		Description: "Generates text from a prompt. Result in {{nodes.<id>.text}}.", Outputs: actionPorts,
		Produces: []string{"text", "html"},
		Params: []nodeParam{
			{Key: "prompt", Label: "Prompt", Type: "textarea", Required: true},
			{Key: "system", Label: "Role / system instruction", Type: "textarea", Placeholder: "You are an editorial assistant."},
			{Key: "task", Label: "Provider task", Type: "select", Options: []string{"automate", "generate", "rewrite", "translate", "check", "default"}, OptionNames: []string{"Automation", "Generation", "Rewriting", "Translation", "Check", "Default"}, Default: "automate"},
			{Key: "max_tokens", Label: "Max. length (tokens)", Type: "number", Default: "800"},
		}},
	{Type: "ai.summarize", Category: CategoryAI, Label: "AI: summarize", Icon: "summarize",
		Description: "Summarizes text (e.g. for a teaser or meta description).", Outputs: actionPorts,
		Produces: []string{"text"},
		Params: []nodeParam{
			{Key: "input", Label: "Text", Type: "textarea", Required: true},
			{Key: "length", Label: "Length", Type: "select", Options: []string{"short", "medium", "long", "meta"}, OptionNames: []string{"short (1–2 sentences)", "medium (one paragraph)", "long", "Meta description (≤155 characters)"}, Default: "short"},
		}},
	{Type: "ai.classify", Category: CategoryAI, Label: "AI: classify", Icon: "label",
		Description: "Assigns text to exactly one category, ideal before a switch.", Outputs: actionPorts,
		Produces: []string{"category"},
		Params: []nodeParam{
			{Key: "input", Label: "Text", Type: "textarea", Required: true},
			{Key: "categories", Label: "Categories", Type: "text", Required: true, Placeholder: "question, complaint, praise, spam"},
			{Key: "instructions", Label: "Instructions", Type: "textarea"},
		}},
	{Type: "ai.extract", Category: CategoryAI, Label: "AI: extract data", Icon: "data_array",
		Description: "Reads structured fields (JSON) from free text, e.g. name, email, date.", Outputs: actionPorts,
		Produces: []string{"data"},
		Params: []nodeParam{
			{Key: "input", Label: "Text", Type: "textarea", Required: true},
			{Key: "fields", Label: "Fields", Type: "text", Required: true, Placeholder: "name, email, date, amount"},
			{Key: "instructions", Label: "Instructions", Type: "textarea"},
		}},
	{Type: "ai.translate", Category: CategoryAI, Label: "AI: translate text", Icon: "translate",
		Description: "Translates a text into a target language.", Outputs: actionPorts,
		Produces: []string{"text"},
		Params: []nodeParam{
			{Key: "input", Label: "Text", Type: "textarea", Required: true},
			{Key: "target_language", Label: "Target language", Type: "language", Required: true},
		}},
	{Type: "ai.site_check", Category: CategoryAI, Label: "Website check", Icon: "fact_check",
		Description: "Checks all visible pages (SEO, content) and returns the findings.", Outputs: actionPorts,
		Params: []nodeParam{}, Produces: []string{"scanned", "count", "findings", "summary"}},

	// --- Output / integration -----------------------------------------
	{Type: "mail.send", Category: CategoryOutput, Label: "Send email", Icon: "mail",
		Description: "Sends an email document of the CMS to recipients. The data JSON is available in the template.", Outputs: actionPorts,
		Params: []nodeParam{
			{Key: "document_id", Label: "Email document ID", Type: "text", Required: true},
			{Key: "recipients", Label: "Recipients", Type: "text", Required: true, Placeholder: "info@example.com, {{trigger.object.data.email}}"},
			{Key: "subject", Label: "Subject (optional)", Type: "text"},
			{Key: "data_json", Label: "Template data (JSON)", Type: "json"},
			allowAIParam,
		}},
	{Type: "http.request", Category: CategoryOutput, Label: "HTTP request", Icon: "public",
		Description: "Calls an external API (e.g. Slack, Teams, CRM). Response in {{nodes.<id>.json}}.", Outputs: actionPorts,
		Produces: []string{"status", "body", "json"},
		Params: []nodeParam{
			{Key: "method", Label: "Method", Type: "select", Options: []string{"GET", "POST", "PUT", "PATCH", "DELETE"}, Default: "POST"},
			{Key: "url", Label: "URL", Type: "text", Required: true, Placeholder: "https://hooks.slack.com/services/…"},
			{Key: "headers", Label: "Headers", Type: "textarea", Placeholder: "Content-Type: application/json"},
			{Key: "body", Label: "Body", Type: "code", Placeholder: "{\"text\": \"New object: {{trigger.object.key}}\"}"},
			{Key: "allow_private", Label: "Allow internal destinations (admins only)", Type: "bool", Default: "false"},
			allowAIParam,
		}},
	{Type: "util.log", Category: CategoryOutput, Label: "Log", Icon: "notes",
		Description: "Writes a message to the run log.", Outputs: []string{PortMain},
		Params: []nodeParam{{Key: "message", Label: "Message", Type: "textarea", Required: true}}},
}

// AllowAIKey is the switch that lets a node act without a review after
// an AI step of the same run.
const AllowAIKey = "allow_ai"

var allowAIParam = nodeParam{Key: AllowAIKey, Label: "Run after AI steps without approval", Type: "bool", Default: "false",
	Help: "Texts from pages, forms or webhooks can influence an AI. Without this switch the step stops once an AI has answered in the run."}

// UsesAI reports whether the node type hands content to a language model.
func UsesAI(nodeType string) bool {
	switch nodeType {
	case "ai.text", "ai.summarize", "ai.classify", "ai.extract", "ai.translate", "object.translate", "document.translate":
		return true
	}
	return false
}

// ActsOutside reports whether a node with these resolved params has an
// effect no editor reviews first: it publishes, changes live page
// settings, deletes, sends mail or calls another system. Drafts do not.
func ActsOutside(nodeType string, params map[string]string) bool {
	switch nodeType {
	case "object.publish", "object.delete", "document.publish", "document.delete", "mail.send", "http.request":
		return true
	case "object.create", "document.create":
		return params["published"] == "true"
	case "document.update":
		return params["published"] == "true" || params["seo_title"] != "" || params["nav_name"] != ""
	}
	return false
}

func conditionParams() []nodeParam {
	return []nodeParam{
		{Key: "left", Label: "Value", Type: "text", Required: true, Placeholder: "{{trigger.object.data.price}}"},
		{Key: "operator", Label: "Comparison", Type: "select", Options: conditionOperators, OptionNames: conditionOperatorNames, Default: "equals"},
		{Key: "right", Label: "Comparison value", Type: "text"},
		{Key: "ignore_case", Label: "Ignore case", Type: "bool", Default: "true"},
	}
}

var flowNodeIndex = func() map[string]*NodeType {
	index := make(map[string]*NodeType, len(NodeTypes))
	for i := range NodeTypes {
		index[NodeTypes[i].Type] = &NodeTypes[i]
	}
	return index
}()

func LookupNodeType(t string) (*NodeType, bool) {
	nt, ok := flowNodeIndex[t]
	return nt, ok
}

func isTriggerType(t string) bool {
	nt, ok := LookupNodeType(t)
	return ok && nt.Category == CategoryTrigger
}

func nodeHasPort(t, port string) bool {
	nt, ok := LookupNodeType(t)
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

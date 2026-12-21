package tonkagoai

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/tonkago/tonkago/i18n"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/TonkaGo/TonkaGoAI/internal/automation"
	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
	"github.com/TonkaGo/TonkaGoAI/internal/textutil"
	"github.com/tonkago/tonkago/bundle"
)

// Automations API (behind the plugin guard: session, CSRF, ai.manage):
//
//	GET  /automations/catalog        node catalog, classes, languages, templates
//	GET  /automations/list           all flows
//	GET  /automations/{id}           one flow
//	POST /automations/save           create or update (body: flow with graph); an
//	                                 incomplete flow is stored as a paused draft,
//	                                 422 when it is to be enabled
//	POST /automations/{id}/delete
//	POST /automations/{id}/duplicate
//	POST /automations/{id}/enable    {"enabled": bool}; 422 for a draft
//	POST /automations/{id}/run       {"payload": any, "element": {"kind","id"}, "graph": unsaved graph}
//	POST /automations/run            test run of an unsaved flow (id 0)
//	GET  /automations/{id}/runs      run log (newest first)
//	POST /automations/ai-draft       {"prompt": "..."} -> generated, unsaved flow
//
// The public webhook lives outside the session (PublicRoutes).

var errFlowNotFound = errors.New("Flow nicht gefunden")

// ownsFlow reports whether a user may see and change a flow. A flow runs
// with the rights of its owner and its graph holds the webhook secret,
// so nobody but the owner and administrators gets at it.
func ownsFlow(access bundle.Access, flow *automationFlow) bool {
	return access.IsAdmin() || (flow.OwnerID > 0 && flow.OwnerID == access.UserID())
}

// ownFlow loads a flow of the user. A flow of somebody else is answered
// like a missing one.
func (b *aiBundle) ownFlow(ctx context.Context, access bundle.Access, id int64) (*automationFlow, error) {
	flow, err := b.getFlow(ctx, id)
	if err != nil || !ownsFlow(access, flow) {
		return nil, errFlowNotFound
	}
	return flow, nil
}

func (b *aiBundle) serveAutomations(w http.ResponseWriter, r *http.Request) {
	if _, err := b.Store(); err != nil {
		http.Error(w, bundle.Translator(r)("Database unavailable."), http.StatusInternalServerError)
		return
	}
	access, err := b.requestAccess(r)
	if err != nil {
		http.Error(w, bundle.Translator(r)("Access denied."), http.StatusForbidden)
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/admin/plugins/ai/automations"), "/")
	segments := strings.Split(path, "/")
	ctx := r.Context()
	switch {
	case r.Method == http.MethodGet && path == "catalog":
		b.serveCatalog(w, r)
	case r.Method == http.MethodGet && (path == "" || path == "list"):
		flows, err := b.listFlows(ctx)
		if err != nil {
			http.Error(w, bundle.Translator(r)(failureLabel(r.Context(), err, operationFailed)), http.StatusInternalServerError)
			return
		}
		flows = slices.DeleteFunc(flows, func(flow automationFlow) bool { return !ownsFlow(access, &flow) })
		writeJSON(w, http.StatusOK, flows)
	case r.Method == http.MethodPost && (path == "save" || path == "create"):
		b.serveSaveFlow(w, r)
	case r.Method == http.MethodPost && path == "run":
		b.serveRunFlow(w, r, 0)
	case r.Method == http.MethodPost && path == "ai-draft":
		b.serveAIDraft(w, r)
	case len(segments) >= 1 && segments[0] != "":
		id, err := strconv.ParseInt(segments[0], 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, bundle.Translator(r)("Not found."), http.StatusNotFound)
			return
		}
		action := ""
		if len(segments) > 1 {
			action = segments[1]
		}
		flow, err := b.ownFlow(ctx, access, id)
		if err != nil {
			http.Error(w, bundle.Translator(r)("Not found."), http.StatusNotFound)
			return
		}
		switch {
		case r.Method == http.MethodGet && action == "":
			writeJSON(w, http.StatusOK, flow)
		case r.Method == http.MethodGet && action == "runs":
			runs, err := b.listRuns(ctx, id, 50)
			if err != nil {
				http.Error(w, bundle.Translator(r)(failureLabel(r.Context(), err, operationFailed)), http.StatusInternalServerError)
				return
			}
			for i := range runs {
				if runs[i].Status == "error" || runs[i].Status == "warning" {
					runs[i].Message = bundle.Translator(r)(operationFailed)
				}
				for j := range runs[i].Steps {
					if runs[i].Steps[j].Status == "error" {
						runs[i].Steps[j].Message = bundle.Translator(r)(operationFailed)
					}
				}
			}
			writeJSON(w, http.StatusOK, runs)
		case r.Method == http.MethodPost && action == "run":
			b.serveRunFlow(w, r, id)
		case r.Method == http.MethodPost && action == "delete":
			if err := b.deleteFlow(ctx, id); err != nil {
				http.Error(w, bundle.Translator(r)("Not found."), http.StatusNotFound)
				return
			}
			b.reloadTriggers(ctx)
			writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
		case r.Method == http.MethodPost && action == "enable":
			var body struct {
				Enabled bool `json:"enabled"`
			}
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
				http.Error(w, bundle.Translator(r)("Invalid JSON."), http.StatusBadRequest)
				return
			}
			if body.Enabled && flow.Issue != "" {
				http.Error(w, i18n.Format(bundle.Translator(r)("Cannot activate draft. Pending: {reason}"), map[string]any{"reason": flow.Issue}), http.StatusUnprocessableEntity)
				return
			}
			if err := b.setFlowEnabled(ctx, id, body.Enabled); err != nil {
				http.Error(w, bundle.Translator(r)("Not found."), http.StatusNotFound)
				return
			}
			b.reloadTriggers(ctx)
			writeJSON(w, http.StatusOK, map[string]any{"id": id, "enabled": body.Enabled})
		case r.Method == http.MethodPost && action == "duplicate":
			if access.UserID() == 0 {
				http.Error(w, bundle.Translator(r)("Access denied."), http.StatusForbidden)
				return
			}
			copyFlow := *flow
			copyFlow.ID = 0
			copyFlow.Name = textutil.TruncateRunes(flow.Name+" (Kopie)", 120)
			copyFlow.Enabled = false
			copyFlow.OwnerID = access.UserID()
			if t := copyFlow.Graph.Trigger(); t != nil && t.Type == "trigger.webhook" {
				t.Params["webhook_token"] = automation.NewWebhookToken()
			}
			newID, err := b.saveFlow(ctx, &copyFlow)
			if err != nil {
				http.Error(w, bundle.Translator(r)(failureLabel(r.Context(), err, operationFailed)), http.StatusInternalServerError)
				return
			}
			copyFlow.ID = newID
			writeJSON(w, http.StatusCreated, copyFlow)
		default:
			http.Error(w, bundle.Translator(r)("Not found."), http.StatusNotFound)
		}
	default:
		http.Error(w, bundle.Translator(r)("Not found."), http.StatusNotFound)
	}
}

// webhookTokenInUse reports whether another flow already answers the
// webhook address of this one: a shared secret could not be revoked by
// renewing it in one of the two.
func (b *aiBundle) webhookTokenInUse(ctx context.Context, flow *automationFlow) (bool, error) {
	trigger := flow.Graph.Trigger()
	if trigger == nil || trigger.Type != "trigger.webhook" || trigger.Params["webhook_token"] == "" {
		return false, nil
	}
	flows, err := b.listFlows(ctx)
	if err != nil {
		return false, err
	}
	for i := range flows {
		other := flows[i].Graph.Trigger()
		if flows[i].ID != flow.ID && other != nil && other.Type == "trigger.webhook" &&
			other.Params["webhook_token"] == trigger.Params["webhook_token"] {
			return true, nil
		}
	}
	return false, nil
}

func (b *aiBundle) reloadTriggers(ctx context.Context) {
	if flows, err := b.listFlows(ctx); err == nil {
		b.refreshTriggers(flows)
	}
}

func (b *aiBundle) serveSaveFlow(w http.ResponseWriter, r *http.Request) {
	var flow automationFlow
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&flow); err != nil {
		http.Error(w, bundle.Translator(r)("Invalid JSON."), http.StatusBadRequest)
		return
	}
	flow.Name = strings.TrimSpace(flow.Name)
	if flow.Name == "" || len(flow.Name) > 120 {
		http.Error(w, bundle.Translator(r)("Name missing or too long."), http.StatusBadRequest)
		return
	}
	if len(flow.Description) > 2000 {
		http.Error(w, bundle.Translator(r)("Description too long."), http.StatusBadRequest)
		return
	}
	if flow.Graph == nil {
		// v1 clients still send trigger_type + steps.
		flow.Graph = automation.LegacyGraph(flow.TriggerType, flow.TriggerData, flow.Steps)
	}
	if msg := automation.ValidateStructure(flow.Graph); msg != "" {
		http.Error(w, msg, http.StatusBadRequest)
		return
	}
	// Incomplete flows are kept as drafts, but never active.
	if msg := automation.ValidateGraph(flow.Graph); msg != "" && flow.Enabled {
		http.Error(w, msg, http.StatusUnprocessableEntity)
		return
	}
	if flow.Graph.Nodes == nil {
		flow.Graph.Nodes = []automation.Node{}
	}
	access, err := b.requestAccess(r)
	if err != nil || access.UserID() == 0 {
		http.Error(w, bundle.Translator(r)("Access denied."), http.StatusForbidden)
		return
	}
	if flow.ID > 0 {
		if _, err := b.ownFlow(r.Context(), access, flow.ID); err != nil {
			http.Error(w, bundle.Translator(r)("Not found."), http.StatusNotFound)
			return
		}
	}
	if used, err := b.webhookTokenInUse(r.Context(), &flow); err != nil {
		http.Error(w, bundle.Translator(r)("Database unavailable."), http.StatusInternalServerError)
		return
	} else if used {
		http.Error(w, bundle.Translator(r)("Another flow uses this webhook URL. Generate a new token in the webhook node."), http.StatusConflict)
		return
	}
	// The saving user becomes the owner: triggered runs use their rights.
	flow.OwnerID = access.UserID()
	id, err := b.saveFlow(r.Context(), &flow)
	if errors.Is(err, errFlowNotFound) {
		http.Error(w, bundle.Translator(r)("Not found."), http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, bundle.Translator(r)(failureLabel(r.Context(), err, operationFailed)), http.StatusInternalServerError)
		return
	}
	b.reloadTriggers(r.Context())
	saved, err := b.getFlow(r.Context(), id)
	if err != nil {
		http.Error(w, bundle.Translator(r)(failureLabel(r.Context(), err, operationFailed)), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type runRequest struct {
	Payload any               `json:"payload"`
	Graph   *automation.Graph `json:"graph"`
	Name    string            `json:"name"`
	Element *struct {
		Kind string `json:"kind"`
		ID   int64  `json:"id"`
	} `json:"element"`
}

// serveRunFlow runs a flow now with the rights of the clicking user.
// With a graph in the body the unsaved editor state is run (test run);
// the run is still logged under the flow when it exists.
func (b *aiBundle) serveRunFlow(w http.ResponseWriter, r *http.Request, id int64) {
	var req runRequest
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			http.Error(w, bundle.Translator(r)("Invalid JSON."), http.StatusBadRequest)
			return
		}
	}
	access, err := b.requestAccess(r)
	if err != nil {
		http.Error(w, bundle.Translator(r)("Access denied."), http.StatusForbidden)
		return
	}
	flow := &automationFlow{ID: 0, Name: textutil.FirstNonEmpty(req.Name, "Testlauf")}
	if id > 0 {
		stored, err := b.ownFlow(r.Context(), access, id)
		if err != nil {
			http.Error(w, bundle.Translator(r)("Not found."), http.StatusNotFound)
			return
		}
		flow = stored
	}
	if req.Graph != nil {
		if msg := automation.ValidateGraph(req.Graph); msg != "" {
			http.Error(w, msg, http.StatusBadRequest)
			return
		}
		flow.Graph = req.Graph
	}
	if flow.Graph == nil {
		http.Error(w, bundle.Translator(r)("The flow has no nodes."), http.StatusBadRequest)
		return
	}
	trigger := map[string]any{"payload": req.Payload, "test": true}
	if root := flow.Graph.Trigger(); root != nil && root.Type == "trigger.event" {
		// Event trigger: the test payload stands for the event data.
		data, _ := req.Payload.(map[string]any)
		if data == nil {
			data = map[string]any{}
		}
		name := strings.TrimSpace(strings.Split(root.Params["events"], ",")[0])
		trigger = map[string]any{"test": true, "event": map[string]any{"name": name, "data": data, "by_automation": false}}
	}
	if req.Element != nil && req.Element.ID > 0 {
		trigger = b.testElementTrigger(r.Context(), access, req.Element.Kind, req.Element.ID)
	}
	result := b.runGraph(r.Context(), flow, access, "manual", trigger, 0)
	writeJSON(w, http.StatusOK, result)
}

// testElementTrigger builds trigger data like an element event, for a
// test run with an existing element.
func (b *aiBundle) testElementTrigger(ctx context.Context, access bundle.Access, kind string, id int64) map[string]any {
	event := map[string]any{"kind": kind, "action": "test", "id": float64(id), "path": "", "by_automation": false}
	data := map[string]any{"event": event, "test": true}
	if b.host == nil {
		return data
	}
	switch kind {
	case "object":
		if obj, err := b.host.GetObject(ctx, access, id); err == nil && obj != nil {
			event["path"] = obj.Path
			data["object"] = objectMap(obj)
			data["changed"] = []any{}
		}
	case "document":
		if doc, err := b.host.GetDocument(ctx, access, id); err == nil && doc != nil {
			event["path"] = doc.Path
			data["document"] = documentMap(doc)
		}
	case "asset":
		if asset, err := b.host.GetAsset(ctx, access, id); err == nil && asset != nil {
			event["path"] = asset.Path
			data["asset"] = assetMap(asset)
		}
	}
	return data
}

// serveCatalog returns everything the editor needs to render forms.
func (b *aiBundle) serveCatalog(w http.ResponseWriter, r *http.Request) {
	type option struct {
		Key  string `json:"key"`
		Name string `json:"name"`
	}
	classes := []option{}
	languages := []option{}
	if b.host != nil {
		if list, err := b.host.Classes(r.Context()); err == nil {
			for _, c := range list {
				classes = append(classes, option{Key: c.Key, Name: c.Name})
			}
		}
		if list, err := b.host.Languages(r.Context()); err == nil {
			for _, l := range list {
				languages = append(languages, option{Key: l.Code, Name: l.Name})
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"nodes":     automation.NodeTypes,
		"classes":   classes,
		"languages": languages,
		"templates": automation.Templates(),
		"categories": []option{
			{Key: automation.CategoryTrigger, Name: "Auslöser"}, {Key: automation.CategoryLogic, Name: "Logik"},
			{Key: automation.CategoryData, Name: "Inhalte"}, {Key: automation.CategoryAI, Name: "KI"}, {Key: automation.CategoryOutput, Name: "Ausgabe"},
		},
		"webhook_base": "/b/ai/webhook/",
	})
}

// --- security ----------------------------------------------------------------

// flowAccess resolves the rights a triggered flow runs with: those of
// its owner, re-read on every run (a revoked role or a disabled user
// stops the flow). The owner must still hold ai.automations (or
// ai.manage).
func (b *aiBundle) flowAccess(ctx context.Context, flow *automationFlow) (bundle.Access, error) {
	if b.host == nil {
		return bundle.Access{}, errNoHost
	}
	if flow.OwnerID <= 0 {
		return bundle.Access{}, fmt.Errorf("Flow hat keinen Besitzer – bitte einmal neu speichern")
	}
	access, err := b.host.UserAccess(ctx, flow.OwnerID)
	if err != nil {
		return bundle.Access{}, fmt.Errorf("Besitzer des Flows ist nicht mehr aktiv")
	}
	if !permissions.Has(access, permissions.Automations) {
		return bundle.Access{}, fmt.Errorf("Besitzer des Flows hat das Recht „KI-Automationen“ nicht mehr")
	}
	return access.ForSitePermission(permissions.Automations, permissions.Manage), nil
}

// recordFlowError stores a run that could not start.
func (b *aiBundle) recordFlowError(ctx context.Context, flow *automationFlow, err error) string {
	message := failureLabel(ctx, err, operationFailed)
	_, _ = b.db.Exec(ctx, `UPDATE ai_flows SET last_run_at=now(), last_status='error', last_message=$1, updated_at=now() WHERE id=$2`,
		message, flow.ID)
	return message
}

// --- webhook -------------------------------------------------------------

// serveWebhook runs the enabled webhook flow whose token matches the
// path (POST /b/ai/webhook/{token}, constant-time compare). The JSON
// body is {{trigger.payload}}, the raw body {{trigger.body}}. The flow
// runs with its owner's rights; if it sets the variable "response",
// that value is returned.
func (b *aiBundle) serveWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, bundle.Translator(r)("Method not allowed."), http.StatusMethodNotAllowed)
		return
	}
	token := ""
	if idx := strings.LastIndex(r.URL.Path, "/webhook/"); idx >= 0 {
		token = r.URL.Path[idx+len("/webhook/"):]
	}
	token = strings.Trim(token, "/")
	if len(token) < automation.MinWebhookTokenLength || len(token) > 128 {
		http.Error(w, bundle.Translator(r)("Not found."), http.StatusNotFound)
		return
	}
	if _, err := b.Store(); err != nil {
		http.Error(w, bundle.Translator(r)("Database unavailable."), http.StatusInternalServerError)
		return
	}
	var raw []byte
	if r.Body != nil {
		raw, _ = io.ReadAll(io.LimitReader(r.Body, 256*1024))
	}
	flows, err := b.listFlows(r.Context())
	if err != nil {
		http.Error(w, bundle.Translator(r)("Database unavailable."), http.StatusInternalServerError)
		return
	}
	for i := range flows {
		flow := &flows[i]
		trigger := flow.Graph.Trigger()
		if !flow.Enabled || trigger == nil || trigger.Type != "trigger.webhook" {
			continue
		}
		want := trigger.Params["webhook_token"]
		if len(want) < automation.MinWebhookTokenLength || subtle.ConstantTimeCompare([]byte(want), []byte(token)) != 1 {
			continue
		}
		access, err := b.flowAccess(r.Context(), flow)
		if err != nil {
			b.recordFlowError(r.Context(), flow, err)
			http.Error(w, bundle.Translator(r)("Flow unavailable."), http.StatusServiceUnavailable)
			return
		}
		var payload any
		if json.Unmarshal(raw, &payload) != nil {
			payload = nil
		}
		result := b.runGraph(r.Context(), flow, access, "webhook", map[string]any{"payload": payload, "body": string(raw)}, 0)
		status := http.StatusOK
		if result.Status == "error" {
			status = http.StatusUnprocessableEntity
		}
		writeJSON(w, status, map[string]any{"flow": flow.Name, "run_id": result.RunID, "status": result.Status,
			"message": result.Message, "response": result.Response})
		return
	}
	http.Error(w, bundle.Translator(r)("Not found."), http.StatusNotFound)
}

// --- helpers --------------------------------------------------------------

// parseEditableParams decodes editables_json: a JSON array of
// {name, type, data} objects as used by the document API.
func parseEditableParams(raw string) ([]bundle.Editable, error) {
	var parsed []struct {
		Name string         `json:"name"`
		Type string         `json:"type"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, fmt.Errorf("editables_json ungültig: %w", err)
	}
	out := make([]bundle.Editable, 0, len(parsed))
	for _, e := range parsed {
		if e.Name == "" {
			continue
		}
		data := e.Data
		if data == nil {
			data = map[string]any{}
		}
		out = append(out, bundle.Editable{Name: e.Name, Type: e.Type, Data: data})
	}
	return out, nil
}

func truncate(s string, n int) string {
	s = textutil.HTMLToText(s)
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

func splitRecipients(s string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// --- HTTP node ---------------------------------------------------------------

var allowedHTTPMethods = map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true}

// executeHTTPNode performs one outbound call (n8n HTTP Request node).
// Internal targets are refused at connect time on the resolved address
// (no DNS-rebinding bypass) unless allow_private is set by an admin:
// automations must not become an SSRF pivot into the CMS network.
func (b *aiBundle) executeHTTPNode(ctx context.Context, access bundle.Access, p map[string]string) (map[string]any, error) {
	target := strings.TrimSpace(p["url"])
	parsed, err := url.Parse(target)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("URL muss mit http:// oder https:// beginnen")
	}
	method := strings.ToUpper(textutil.FirstNonEmpty(p["method"], http.MethodGet))
	if !allowedHTTPMethods[method] {
		return nil, fmt.Errorf("Methode %s nicht erlaubt", method)
	}
	allowPrivate := p["allow_private"] == "true"
	if allowPrivate && !access.IsAdmin() {
		return nil, fmt.Errorf("interne Ziele dürfen nur Admins erlauben")
	}
	if !allowPrivate && isBlockedHost(parsed.Hostname()) {
		return nil, fmt.Errorf("Ziel %q ist nicht öffentlich", parsed.Hostname())
	}
	var body io.Reader
	if payload := p["body"]; payload != "" && method != http.MethodGet {
		body = strings.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	headerCount := 0
	for _, line := range strings.Split(p["headers"], "\n") {
		name, value, ok := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		if !ok || name == "" {
			continue
		}
		headerCount++
		if headerCount > 30 {
			return nil, fmt.Errorf("zu viele Header")
		}
		req.Header.Set(name, strings.TrimSpace(value))
	}
	if body != nil && req.Header.Get("Content-Type") == "" {
		trimmed := strings.TrimSpace(p["body"])
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			req.Header.Set("Content-Type", "application/json")
		}
	}
	req.Header.Set("User-Agent", "TonkaGoAI-Automation/1.0")
	client := safeHTTPClient(allowPrivate)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	out := map[string]any{"status": float64(resp.StatusCode), "body": string(raw),
		"message": fmt.Sprintf("%s %s → %d", method, parsed.Host, resp.StatusCode)}
	var parsedBody any
	if json.Unmarshal(raw, &parsedBody) == nil {
		out["json"] = parsedBody
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return out, fmt.Errorf("HTTP-Status %d", resp.StatusCode)
	}
	return out, nil
}

func safeHTTPClient(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	if !allowPrivate {
		dialer.Control = func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			if ip := net.ParseIP(host); ip == nil || blockedIP(ip) {
				return fmt.Errorf("Ziel %s ist nicht öffentlich", host)
			}
			return nil
		}
	}
	return &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			DialContext:         dialer.DialContext,
			Proxy:               nil,
			TLSHandshakeTimeout: 10 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("zu viele Weiterleitungen")
			}
			if !allowPrivate && isBlockedHost(req.URL.Hostname()) {
				return fmt.Errorf("Weiterleitung auf internes Ziel %q", req.URL.Hostname())
			}
			return nil
		},
	}
}

// blockedNets are special ranges the net package does not classify.
var blockedNets = func() []*net.IPNet {
	var nets []*net.IPNet
	for _, cidr := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4",
		"64:ff9b:1::/48", // local NAT64
		"2001::/32",      // Teredo
		"fec0::/10",      // old site-local addresses
	} {
		_, block, err := net.ParseCIDR(cidr)
		if err != nil {
			panic(err)
		}
		nets = append(nets, block)
	}
	return nets
}()

// embeddedIPv4 returns the IPv4 address an address stands for: mapped
// (::ffff:a.b.c.d), compatible (::a.b.c.d), NAT64 (64:ff9b::/96) and
// 6to4 (2002::/16). A translating network routes them to that address.
func embeddedIPv4(ip net.IP) net.IP {
	if v4 := ip.To4(); v4 != nil {
		return v4
	}
	v6 := ip.To16()
	switch {
	case v6 == nil:
		return nil
	case bytes.Equal(v6[:12], make([]byte, 12)),
		bytes.Equal(v6[:12], []byte{0, 0x64, 0xff, 0x9b, 0, 0, 0, 0, 0, 0, 0, 0}):
		return v6[12:16]
	case v6[0] == 0x20 && v6[1] == 0x02:
		return v6[2:6]
	}
	return nil
}

func blockedIP(ip net.IP) bool {
	if v4 := embeddedIPv4(ip); v4 != nil {
		ip = v4
	}
	for _, block := range blockedNets {
		if block.Contains(ip) {
			return true
		}
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast()
}

func isBlockedHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return blockedIP(ip)
	}
	return false
}

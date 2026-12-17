package tonkagoai

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/tonkago/tonkago/bundle"
	"github.com/tonkago/tonkago/site"
)

// Automations (roadmap section 5): simple n8n-style flows stored in
// the bundle-owned ai_flows table. A flow has one trigger (schedule,
// new object of a class, document published) and a linear list of
// steps (AI text, site check report, mail). The Worker polls the
// table and executes due flows; everything stays inside the bundle
// and uses only the documented host surface.

const (
	triggerSchedule     = "schedule"
	triggerNewObject    = "new_object"
	triggerDocPublished = "document_published"
	triggerManual       = "manual"
	triggerWebhook      = "webhook"

	stepAIText        = "ai_text"
	stepSiteCheck     = "site_check"
	stepMail          = "mail"
	stepTranslate     = "translate_object"
	stepTranslatePage = "translate_page"
	stepCreateObject  = "create_object"
	stepUpdateObject  = "update_object"
	stepPublishObject = "publish_object"
	stepDeleteObject  = "delete_object"
	stepHTTPRequest   = "http_request"
	stepLog           = "log"
	stepCreateDoc     = "create_document"
	stepUpdateDoc     = "update_document"
	stepPublishDoc    = "publish_document"
	stepDeleteDoc     = "delete_document"
)

type automationStep struct {
	Type   string            `json:"type"`
	Params map[string]string `json:"params,omitempty"`
	// ContinueOnError keeps the flow running when this step fails
	// (n8n "always output data" behaviour for single nodes).
	ContinueOnError bool `json:"continue_on_error,omitempty"`
}

type automationFlow struct {
	ID          int64            `json:"id"`
	Name        string           `json:"name"`
	Enabled     bool             `json:"enabled"`
	TriggerType string           `json:"trigger_type"`
	TriggerData map[string]any   `json:"trigger_data,omitempty"`
	Steps       []automationStep `json:"steps"`
	LastRunAt   *time.Time       `json:"last_run_at,omitempty"`
	LastStatus  string           `json:"last_status,omitempty"`
	LastMessage string           `json:"last_message,omitempty"`
	NextRunAt   *time.Time       `json:"next_run_at,omitempty"`
	// OwnerID is the studio user whose rights the flow runs with (set
	// from the saving user, never from the request body).
	OwnerID int64 `json:"owner_id,omitempty"`
}

type flowRun struct {
	FlowID  int64
	Name    string
	Steps   []automationStep
	Trigger map[string]any
}

// serveAutomations handles the /automations API:
// GET list, POST create, POST /automations/{id}/run.
func (b *aiBundle) serveAutomations(w http.ResponseWriter, r *http.Request) {
	if _, err := b.Store(); err != nil {
		http.Error(w, "database unavailable", http.StatusInternalServerError)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/admin/plugins/ai/automations")
	switch {
	case r.Method == http.MethodGet && (path == "" || path == "/list"):
		flows, err := b.listFlows(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, flows)
	case r.Method == http.MethodPost && (path == "" || path == "/create"):
		var flow automationFlow
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&flow); err != nil {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		if msg := validateFlow(&flow); msg != "" {
			http.Error(w, msg, http.StatusBadRequest)
			return
		}
		access, err := b.requestAccess(r)
		if err != nil || access.UserID() == 0 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		flow.OwnerID = access.UserID()
		id, err := b.saveFlow(r.Context(), &flow)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		flow.ID = id
		writeJSON(w, http.StatusCreated, flow)
	case r.Method == http.MethodPost && strings.HasSuffix(path, "/run"):
		var id int64
		trimmed := strings.TrimSuffix(path, "/run")
		if _, err := fmt.Sscan(strings.Trim(trimmed, "/"), &id); err != nil || id <= 0 {
			http.Error(w, "invalid flow id", http.StatusBadRequest)
			return
		}
		flow, err := b.getFlow(r.Context(), id)
		if err != nil {
			http.Error(w, "flow not found", http.StatusNotFound)
			return
		}
		// A manual run executes with the rights of the clicking user.
		access, err := b.requestAccess(r)
		if err != nil {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		msg := b.runFlow(r.Context(), flow, access)
		writeJSON(w, http.StatusOK, map[string]string{"message": "Flow „" + flow.Name + "“ ausgeführt: " + msg})
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}

// forbiddenAutomationTokens lists substrings that must never appear
// in a step type or parameter key: automations may not touch user
// accounts, login data, passwords or roles — connecting the bundle
// to the identity surface is strictly forbidden, no matter how a
// step is named.
var forbiddenAutomationTokens = []string{
	"user", "password", "passwd", "pwd", "credential", "login",
	"role", "permission", "auth", "session", "token_", "api_key", "apikey", "secret",
}

func automationForbidden(s string) bool {
	lower := strings.ToLower(s)
	for _, token := range forbiddenAutomationTokens {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

func validateFlow(flow *automationFlow) string {
	if strings.TrimSpace(flow.Name) == "" {
		return "name is required"
	}
	switch flow.TriggerType {
	case triggerSchedule, triggerNewObject, triggerDocPublished, triggerManual, triggerWebhook:
	default:
		return "unknown trigger: " + flow.TriggerType
	}
	if flow.TriggerType == triggerSchedule {
		if _, ok := flow.TriggerData["every_minutes"].(float64); !ok {
			if _, ok2 := flow.TriggerData["every_minutes"].(int); !ok2 {
				return "schedule trigger needs every_minutes"
			}
		}
	}
	if flow.TriggerType == triggerWebhook {
		token, _ := flow.TriggerData["webhook_token"].(string)
		if len(token) < minWebhookTokenLength {
			return "webhook trigger needs a webhook_token with at least 32 characters"
		}
		for _, r := range token {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return "webhook_token may only contain letters, digits, '-' and '_'"
			}
		}
	}
	if len(flow.Steps) == 0 || len(flow.Steps) > 12 {
		return "flow needs 1..12 steps"
	}
	for _, s := range flow.Steps {
		if automationForbidden(s.Type) {
			return "step type touches protected areas (users/passwords/roles are forbidden in automations): " + s.Type
		}
		for key := range s.Params {
			if automationForbidden(key) {
				return "step parameter touches protected areas (users/passwords/roles are forbidden in automations): " + key
			}
		}
	}
	for _, s := range flow.Steps {
		switch s.Type {
		case stepAIText, stepSiteCheck, stepMail, stepTranslate, stepTranslatePage,
			stepCreateObject, stepUpdateObject, stepPublishObject, stepDeleteObject,
			stepHTTPRequest, stepLog, stepCreateDoc, stepUpdateDoc, stepPublishDoc, stepDeleteDoc:
		default:
			return "unknown step type: " + s.Type
		}
	}
	return ""
}

func (b *aiBundle) listFlows(ctx context.Context) ([]automationFlow, error) {
	rows, err := b.db.Query(ctx, `
		SELECT id, name, enabled, trigger_type, trigger_data, steps, last_run_at, last_status, last_message, next_run_at, COALESCE(owner_user_id, 0)
		FROM ai_flows ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []automationFlow
	for rows.Next() {
		var f automationFlow
		var triggerRaw, stepsRaw []byte
		if err := rows.Scan(&f.ID, &f.Name, &f.Enabled, &f.TriggerType, &triggerRaw, &stepsRaw, &f.LastRunAt, &f.LastStatus, &f.LastMessage, &f.NextRunAt, &f.OwnerID); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(triggerRaw, &f.TriggerData)
		_ = json.Unmarshal(stepsRaw, &f.Steps)
		out = append(out, f)
	}
	if out == nil {
		out = []automationFlow{}
	}
	return out, rows.Err()
}

func (b *aiBundle) getFlow(ctx context.Context, id int64) (*automationFlow, error) {
	var f automationFlow
	var triggerRaw, stepsRaw []byte
	err := b.db.QueryRow(ctx, `
		SELECT id, name, enabled, trigger_type, trigger_data, steps, last_run_at, last_status, last_message, next_run_at, COALESCE(owner_user_id, 0)
		FROM ai_flows WHERE id = $1`, id).Scan(
		&f.ID, &f.Name, &f.Enabled, &f.TriggerType, &triggerRaw, &stepsRaw, &f.LastRunAt, &f.LastStatus, &f.LastMessage, &f.NextRunAt, &f.OwnerID)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(triggerRaw, &f.TriggerData)
	_ = json.Unmarshal(stepsRaw, &f.Steps)
	return &f, nil
}

func (b *aiBundle) saveFlow(ctx context.Context, flow *automationFlow) (int64, error) {
	triggerRaw, _ := json.Marshal(flow.TriggerData)
	stepsRaw, _ := json.Marshal(flow.Steps)
	if flow.ID > 0 {
		_, err := b.db.Exec(ctx, `
			UPDATE ai_flows SET name=$1, enabled=$2, trigger_type=$3, trigger_data=$4, steps=$5, owner_user_id=$6, updated_at=now()
			WHERE id=$7`, flow.Name, flow.Enabled, flow.TriggerType, triggerRaw, stepsRaw, flow.OwnerID, flow.ID)
		return flow.ID, err
	}
	var id int64
	err := b.db.QueryRow(ctx, `
		INSERT INTO ai_flows (name, enabled, trigger_type, trigger_data, steps, owner_user_id)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		flow.Name, flow.Enabled, flow.TriggerType, triggerRaw, stepsRaw, flow.OwnerID).Scan(&id)
	return id, err
}

// minWebhookTokenLength is the shortest accepted webhook token.
// Shorter tokens are refused both here and at flow creation
// (validateFlow), so a webhook flow can never be triggered with a
// guessable secret.
const minWebhookTokenLength = 32

// serveWebhook executes a flow whose trigger is a webhook. It is
// mounted as a public route (POST /b/ai/webhook/{token}) outside the
// admin session: the token in the path must match
// trigger_data.webhook_token of an enabled webhook flow (>= 32
// characters, constant-time compare). The request body is handed to
// the flow as the {{payload}} variable for {{key}} substitutions in
// step params (see executeFlowPayload).
func (b *aiBundle) serveWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	token := ""
	if idx := strings.LastIndex(r.URL.Path, "/webhook/"); idx >= 0 {
		token = r.URL.Path[idx+len("/webhook/"):]
	}
	token = strings.Trim(token, "/")
	if len(token) < minWebhookTokenLength || len(token) > 128 {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if _, err := b.Store(); err != nil {
		http.Error(w, "database unavailable", http.StatusInternalServerError)
		return
	}
	var payload []byte
	if r.Body != nil {
		payload, _ = io.ReadAll(io.LimitReader(r.Body, 256*1024))
	}
	flows, err := b.listFlows(r.Context())
	if err != nil {
		http.Error(w, "database unavailable", http.StatusInternalServerError)
		return
	}
	for i := range flows {
		flow := &flows[i]
		if !flow.Enabled || flow.TriggerType != triggerWebhook {
			continue
		}
		want, _ := flow.TriggerData["webhook_token"].(string)
		if want == "" {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(token)) != 1 {
			continue
		}
		msg := b.executeFlowPayload(r.Context(), flow, string(payload))
		writeJSON(w, http.StatusOK, map[string]string{"flow": flow.Name, "message": msg})
		return
	}
	http.Error(w, "not found", http.StatusNotFound)
}

// executeFlowPayload runs a flow with {{key}} substitution from the
// webhook JSON payload (flat keys only).
func (b *aiBundle) executeFlowPayload(ctx context.Context, flow *automationFlow, payload string) string {
	access, err := b.flowAccess(ctx, flow)
	if err != nil {
		return b.recordFlowError(ctx, flow, err)
	}
	var data map[string]any
	_ = json.Unmarshal([]byte(payload), &data)
	substitute := func(step automationStep) automationStep {
		out := step
		out.Params = make(map[string]string, len(step.Params))
		for k, v := range step.Params {
			out.Params[k] = v
			for key, value := range data {
				out.Params[k] = strings.ReplaceAll(out.Params[k], "{{"+key+"}}", fmt.Sprint(value))
			}
			out.Params[k] = strings.ReplaceAll(out.Params[k], "{{payload}}", payload)
		}
		return out
	}
	var notes []string
	status := "ok"
	for _, step := range flow.Steps {
		note, err := b.executeStep(ctx, access, substitute(step))
		if err != nil {
			status = "error"
			notes = append(notes, step.Type+": "+err.Error())
			if !step.ContinueOnError {
				break
			}
			continue
		}
		if note != "" {
			notes = append(notes, step.Type+": "+note)
		}
	}
	message := strings.Join(notes, " · ")
	if len(message) > 500 {
		message = message[:500]
	}
	now := time.Now()
	_, _ = b.db.Exec(ctx, `
		UPDATE ai_flows SET last_run_at=$1, last_status=$2, last_message=$3, updated_at=now()
		WHERE id=$4`, now, status, message, flow.ID)
	return message
}

// flowAccess resolves the rights a triggered flow runs with: those of
// its owner, re-read on every run (a revoked role or a disabled user
// stops the flow). The owner must still hold ai.manage.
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
	if !access.Has("ai.manage") {
		return bundle.Access{}, fmt.Errorf("Besitzer des Flows hat das Recht ai.manage nicht mehr")
	}
	return access, nil
}

// recordFlowError stores a run that could not start.
func (b *aiBundle) recordFlowError(ctx context.Context, flow *automationFlow, err error) string {
	message := err.Error()
	next := nextScheduleRun(flow, time.Now())
	_, _ = b.db.Exec(ctx, `
		UPDATE ai_flows SET last_run_at=now(), last_status='error', last_message=$1, next_run_at=$2, updated_at=now()
		WHERE id=$3`, message, next, flow.ID)
	return message
}

// executeFlow runs a triggered flow with the rights of its owner.
func (b *aiBundle) executeFlow(ctx context.Context, flow *automationFlow) string {
	access, err := b.flowAccess(ctx, flow)
	if err != nil {
		return b.recordFlowError(ctx, flow, err)
	}
	return b.runFlow(ctx, flow, access)
}

// runFlow runs the steps of one flow and records the outcome.
func (b *aiBundle) runFlow(ctx context.Context, flow *automationFlow, access bundle.Access) string {
	var notes []string
	status := "ok"
	for _, step := range flow.Steps {
		note, err := b.executeStep(ctx, access, step)
		if err != nil {
			status = "error"
			notes = append(notes, step.Type+": "+err.Error())
			if !step.ContinueOnError {
				break
			}
			continue
		}
		if note != "" {
			notes = append(notes, step.Type+": "+note)
		}
	}
	message := strings.Join(notes, " · ")
	if len(message) > 500 {
		message = message[:500]
	}
	now := time.Now()
	next := nextScheduleRun(flow, now)
	_, _ = b.db.Exec(ctx, `
		UPDATE ai_flows SET last_run_at=$1, last_status=$2, last_message=$3, next_run_at=$4, updated_at=now()
		WHERE id=$5`, now, status, message, next, flow.ID)
	return message
}

func nextScheduleRun(flow *automationFlow, from time.Time) *time.Time {
	if flow.TriggerType != triggerSchedule {
		return nil
	}
	minutes := 60.0
	if v, ok := flow.TriggerData["every_minutes"].(float64); ok && v > 0 {
		minutes = v
	}
	next := from.Add(time.Duration(minutes) * time.Minute)
	return &next
}

func (b *aiBundle) executeStep(ctx context.Context, access bundle.Access, step automationStep) (string, error) {
	// Defense in depth: even a legacy flow row that predates the
	// creation-time blocklist must never execute a step touching
	// users, login data, passwords or roles.
	if automationForbidden(step.Type) {
		return "", fmt.Errorf("step touches protected areas (users/passwords/roles are forbidden): %s", step.Type)
	}
	for key := range step.Params {
		if automationForbidden(key) {
			return "", fmt.Errorf("step parameter touches protected areas (users/passwords/roles are forbidden): %s", key)
		}
	}
	switch step.Type {
	case stepAIText:
		prompt := step.Params["prompt"]
		if prompt == "" {
			return "", fmt.Errorf("prompt fehlt")
		}
		text, err := b.complete(ctx, provider.TaskGenerate,
			"Du bist ein deutscher Redaktionsassistent.",
			prompt, 700)
		if err != nil {
			return "", err
		}
		return truncate(text, 200), nil
	case stepSiteCheck:
		report, err := b.runSiteChecks(ctx, access)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%d Seiten geprüft, %d Hinweise", report.Scanned, len(report.Findings)), nil
	case stepMail:
		if b.host == nil {
			return "", fmt.Errorf("Core-Host nicht verfügbar")
		}
		var docID int64
		if _, err := fmt.Sscan(step.Params["document_id"], &docID); err != nil || docID <= 0 {
			return "", fmt.Errorf("document_id fehlt oder ungültig")
		}
		recipients := splitRecipients(step.Params["recipients"])
		if len(recipients) == 0 {
			return "", fmt.Errorf("recipients fehlt")
		}
		data := map[string]any{}
		if v := step.Params["subject"]; v != "" {
			data["Subject"] = v
		}
		if _, err := b.host.SendMail(ctx, site.EmailMessage{DocumentID: docID, Recipients: recipients, Data: data}); err != nil {
			return "", err
		}
		return fmt.Sprintf("Mail an %d Empfänger gesendet", len(recipients)), nil
	case stepTranslate:
		var objectID int64
		if _, err := fmt.Sscan(step.Params["object_id"], &objectID); err != nil || objectID <= 0 {
			return "", fmt.Errorf("object_id fehlt oder ungültig")
		}
		if b.host == nil {
			return "", fmt.Errorf("Core-Host nicht verfügbar")
		}
		obj, err := b.host.GetObject(ctx, access, objectID)
		if err != nil || obj == nil {
			return "", fmt.Errorf("Objekt %d nicht gefunden", objectID)
		}
		changed, err := b.translateObjectData(ctx, obj.Data)
		if err != nil {
			return "", err
		}
		if changed > 0 {
			if err := b.host.UpdateObject(ctx, access, obj.ID, obj.Data); err != nil {
				return "", err
			}
		}
		return fmt.Sprintf("%d Felder übersetzt", changed), nil
	case stepTranslatePage:
		var docID int64
		if _, err := fmt.Sscan(step.Params["document_id"], &docID); err != nil || docID <= 0 {
			return "", fmt.Errorf("document_id fehlt oder ungültig")
		}
		doc, err := b.loadDocument(ctx, access, docID)
		if err != nil {
			return "", err
		}
		target := step.Params["target_language"]
		if target == "" {
			target, err = b.nextLanguage(ctx, doc.Language)
			if err != nil {
				return "", err
			}
		}
		editables, err := b.loadEditables(ctx, access, doc.ID)
		if err != nil {
			return "", err
		}
		_, changed, err := b.translateEditables(ctx, editables, doc.Language, target)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Seite %s: %d Editables nach %s übersetzt (Entwurf)", doc.Path, changed, target), nil
	case stepCreateObject:
		if b.host == nil {
			return "", fmt.Errorf("Core-Host nicht verfügbar")
		}
		classKey := step.Params["class_key"]
		key := step.Params["key"]
		if classKey == "" || key == "" {
			return "", fmt.Errorf("class_key und key fehlen")
		}
		var data map[string]any
		if raw := step.Params["data_json"]; raw != "" {
			if err := json.Unmarshal([]byte(raw), &data); err != nil {
				return "", fmt.Errorf("data_json ungültig: %w", err)
			}
		}
		if data == nil {
			data = map[string]any{}
		}
		var parentID *int64
		if v := step.Params["parent_id"]; v != "" {
			var pid int64
			if _, err := fmt.Sscan(v, &pid); err == nil && pid > 0 {
				parentID = &pid
			}
		}
		created, err := b.host.CreateObject(ctx, access, bundle.NewObject{
			ParentID: parentID, Key: key, ClassKey: classKey, Data: data,
			Published: step.Params["published"] == "true",
		})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Objekt %s angelegt (ID %d, %s)", created.Key, created.ID, created.Path), nil
	case stepUpdateObject:
		if b.host == nil {
			return "", fmt.Errorf("Core-Host nicht verfügbar")
		}
		var objectID int64
		if _, err := fmt.Sscan(step.Params["object_id"], &objectID); err != nil || objectID <= 0 {
			return "", fmt.Errorf("object_id fehlt oder ungültig")
		}
		var data map[string]any
		if raw := step.Params["data_json"]; raw != "" {
			if err := json.Unmarshal([]byte(raw), &data); err != nil {
				return "", fmt.Errorf("data_json ungültig: %w", err)
			}
		}
		if data == nil {
			data = map[string]any{}
		}
		if step.Params["merge"] == "true" {
			obj, err := b.host.GetObject(ctx, access, objectID)
			if err != nil || obj == nil {
				return "", fmt.Errorf("Objekt %d nicht gefunden", objectID)
			}
			for k, v := range data {
				obj.Data[k] = v
			}
			data = obj.Data
		}
		if err := b.host.UpdateObject(ctx, access, objectID, data); err != nil {
			return "", err
		}
		return fmt.Sprintf("Objekt %d aktualisiert", objectID), nil
	case stepPublishObject:
		if b.host == nil {
			return "", fmt.Errorf("Core-Host nicht verfügbar")
		}
		var objectID int64
		if _, err := fmt.Sscan(step.Params["object_id"], &objectID); err != nil || objectID <= 0 {
			return "", fmt.Errorf("object_id fehlt oder ungültig")
		}
		if step.Params["published"] == "false" {
			if err := b.host.UnpublishObject(ctx, access, objectID); err != nil {
				return "", err
			}
			return fmt.Sprintf("Objekt %d zurückgezogen", objectID), nil
		}
		if err := b.host.PublishObject(ctx, access, objectID); err != nil {
			return "", err
		}
		return fmt.Sprintf("Objekt %d veröffentlicht", objectID), nil
	case stepDeleteObject:
		if b.host == nil {
			return "", fmt.Errorf("Core-Host nicht verfügbar")
		}
		var objectID int64
		if _, err := fmt.Sscan(step.Params["object_id"], &objectID); err != nil || objectID <= 0 {
			return "", fmt.Errorf("object_id fehlt oder ungültig")
		}
		if err := b.host.DeleteObject(ctx, access, objectID); err != nil {
			return "", err
		}
		return fmt.Sprintf("Objekt %d in den Papierkorb verschoben", objectID), nil
	case stepCreateDoc:
		if b.host == nil {
			return "", fmt.Errorf("Core-Host nicht verfügbar")
		}
		key := step.Params["key"]
		if key == "" {
			return "", fmt.Errorf("key fehlt")
		}
		docType := step.Params["type"]
		if docType == "" {
			docType = "document"
		}
		var parentID *int64
		if v := step.Params["parent_id"]; v != "" {
			var pid int64
			if _, err := fmt.Sscan(v, &pid); err == nil && pid > 0 {
				parentID = &pid
			}
		}
		created, err := b.host.CreateDocument(ctx, access, bundle.NewDocument{
			ParentID: parentID, Key: key, Type: docType,
			Template: step.Params["template"], Language: step.Params["language"],
			SeoTitle: step.Params["seo_title"], NavName: step.Params["nav_name"],
		})
		if err != nil {
			return "", err
		}
		// Optional: fill editables + publish in the same step.
		if raw := step.Params["editables_json"]; raw != "" {
			editables, err := parseEditableParams(raw)
			if err != nil {
				return "", err
			}
			if step.Params["published"] == "true" {
				if err := b.host.PublishDocument(ctx, access, created.ID, editables); err != nil {
					return "", err
				}
				return fmt.Sprintf("Seite %s angelegt + veröffentlicht (ID %d)", created.Path, created.ID), nil
			}
			if err := b.host.SaveDocumentEditables(ctx, access, created.ID, editables); err != nil {
				return "", err
			}
		}
		return fmt.Sprintf("Seite %s angelegt (ID %d)", created.Path, created.ID), nil
	case stepUpdateDoc:
		if b.host == nil {
			return "", fmt.Errorf("Core-Host nicht verfügbar")
		}
		var docID int64
		if _, err := fmt.Sscan(step.Params["document_id"], &docID); err != nil || docID <= 0 {
			return "", fmt.Errorf("document_id fehlt oder ungültig")
		}
		if raw := step.Params["editables_json"]; raw != "" {
			editables, err := parseEditableParams(raw)
			if err != nil {
				return "", err
			}
			if step.Params["published"] == "true" {
				if err := b.host.PublishDocument(ctx, access, docID, editables); err != nil {
					return "", err
				}
				return fmt.Sprintf("Seite %d gespeichert + veröffentlicht", docID), nil
			}
			if err := b.host.SaveDocumentEditables(ctx, access, docID, editables); err != nil {
				return "", err
			}
			return fmt.Sprintf("Seite %d gespeichert (Entwurf)", docID), nil
		}
		if err := b.host.UpdateDocumentSettings(ctx, access, docID, step.Params["seo_title"], step.Params["nav_name"]); err != nil {
			return "", err
		}
		return fmt.Sprintf("Seite %d Einstellungen aktualisiert", docID), nil
	case stepPublishDoc:
		if b.host == nil {
			return "", fmt.Errorf("Core-Host nicht verfügbar")
		}
		var docID int64
		if _, err := fmt.Sscan(step.Params["document_id"], &docID); err != nil || docID <= 0 {
			return "", fmt.Errorf("document_id fehlt oder ungültig")
		}
		if step.Params["published"] == "false" {
			if err := b.host.UnpublishDocument(ctx, access, docID); err != nil {
				return "", err
			}
			return fmt.Sprintf("Seite %d zurückgezogen", docID), nil
		}
		// Publish with the current working draft (empty editables =
		// keep stored draft for pages; the host validates).
		if err := b.host.PublishDocument(ctx, access, docID, nil); err != nil {
			return "", err
		}
		return fmt.Sprintf("Seite %d veröffentlicht", docID), nil
	case stepDeleteDoc:
		if b.host == nil {
			return "", fmt.Errorf("Core-Host nicht verfügbar")
		}
		var docID int64
		if _, err := fmt.Sscan(step.Params["document_id"], &docID); err != nil || docID <= 0 {
			return "", fmt.Errorf("document_id fehlt oder ungültig")
		}
		if err := b.host.DeleteDocument(ctx, access, docID); err != nil {
			return "", err
		}
		return fmt.Sprintf("Seite %d in den Papierkorb verschoben", docID), nil
	case stepHTTPRequest:
		return b.executeHTTPRequest(ctx, step)
	case stepLog:
		return step.Params["message"], nil
	default:
		return "", fmt.Errorf("unknown step %q", step.Type)
	}
}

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
	s = htmlToText(s)
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

func splitRecipients(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// executeHTTPRequest performs one outbound HTTP call (n8n-style HTTP
// Request node). Loopback/private targets are refused unless the
// step explicitly allows them (allow_private=true) — automations
// must not become an SSRF pivot into the CMS infrastructure.
func (b *aiBundle) executeHTTPRequest(ctx context.Context, step automationStep) (string, error) {
	url := step.Params["url"]
	if url == "" {
		return "", fmt.Errorf("url fehlt")
	}
	method := strings.ToUpper(step.Params["method"])
	if method == "" {
		method = http.MethodGet
	}
	var body io.Reader
	if payload := step.Params["body"]; payload != "" {
		body = strings.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return "", err
	}
	for key, value := range step.Params {
		if strings.HasPrefix(key, "header_") && value != "" {
			req.Header.Set(strings.TrimPrefix(key, "header_"), value)
		}
	}
	allowPrivate := step.Params["allow_private"] == "true"
	client := &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			DialContext: (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			Proxy:       nil,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("too many redirects")
			}
			if !allowPrivate && isBlockedHost(req.URL.Hostname()) {
				return fmt.Errorf("redirect to blocked host %q", req.URL.Hostname())
			}
			return nil
		},
	}
	if !allowPrivate {
		if err := validatePublicURL(url); err != nil {
			return "", err
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	note := fmt.Sprintf("%s %s -> %d (%d Bytes)", method, url, resp.StatusCode, len(payload))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return note, fmt.Errorf("HTTP-Status %d", resp.StatusCode)
	}
	return note, nil
}

func isBlockedHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
	}
	return false
}

func validatePublicURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("nur http/https erlaubt")
	}
	if parsed.Host == "" {
		return fmt.Errorf("url ohne Host")
	}
	if isBlockedHost(parsed.Hostname()) {
		return fmt.Errorf("Ziel %q ist nicht öffentlich (allow_private setzen)", parsed.Hostname())
	}
	return nil
}

// --- Worker: polling trigger -----------------------------------------

// automationWorker polls due flows (schedule trigger) and new-object /
// published-document triggers recorded by watermark queries.
type automationWorker struct {
	bundle *aiBundle
}

func (w *automationWorker) Start(ctx context.Context) {
	// The host calls Start synchronously before serving HTTP, so the
	// polling loop must run in its own goroutine.
	go w.loop(ctx)
}

func (w *automationWorker) loop(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.poll(ctx)
		}
	}
}

func (w *automationWorker) Stop(ctx context.Context) error { return nil }

func (w *automationWorker) poll(ctx context.Context) {
	if _, err := w.bundle.Store(); err != nil {
		return
	}
	flows, err := w.bundle.listFlows(ctx)
	if err != nil {
		return
	}
	now := time.Now()
	for _, flow := range flows {
		if !flow.Enabled {
			continue
		}
		switch flow.TriggerType {
		case triggerSchedule:
			if flow.NextRunAt == nil || !flow.NextRunAt.After(now) {
				f := flow
				w.bundle.executeFlow(ctx, &f)
			}
		case triggerNewObject:
			w.bundle.pollNewObjectTrigger(ctx, &flow)
		case triggerDocPublished:
			w.bundle.pollDocPublishedTrigger(ctx, &flow)
		}
	}
}

// pollNewObjectTrigger fires when a new object of the configured class
// appeared since the last run (visible to the flow owner).
func (b *aiBundle) pollNewObjectTrigger(ctx context.Context, flow *automationFlow) {
	classKey, _ := flow.TriggerData["class_key"].(string)
	if classKey == "" {
		return
	}
	access, err := b.flowAccess(ctx, flow)
	if err != nil {
		return
	}
	since := time.Time{}
	if flow.LastRunAt != nil {
		since = *flow.LastRunAt
	}
	page, err := b.host.ListObjects(ctx, access, bundle.ObjectFilter{ClassKey: classKey, CreatedSince: since, PerPage: 1})
	if err != nil || page.Total == 0 {
		return
	}
	b.runFlow(ctx, flow, access)
}

// pollDocPublishedTrigger fires when a document was published recently.
func (b *aiBundle) pollDocPublishedTrigger(ctx context.Context, flow *automationFlow) {
	access, err := b.flowAccess(ctx, flow)
	if err != nil {
		return
	}
	since := time.Time{}
	if flow.LastRunAt != nil {
		since = *flow.LastRunAt
	}
	published := true
	page, err := b.host.ListDocuments(ctx, access, bundle.DocumentFilter{Published: &published, UpdatedSince: since, PerPage: 1})
	if err != nil || page.Total == 0 {
		return
	}
	b.runFlow(ctx, flow, access)
}

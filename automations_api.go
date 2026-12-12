package tonkagoai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/jackc/pgx/v5"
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

	stepAIText        = "ai_text"
	stepSiteCheck     = "site_check"
	stepMail          = "mail"
	stepTranslate     = "translate_object"
	stepTranslatePage = "translate_page"
)

type automationStep struct {
	Type   string            `json:"type"`
	Params map[string]string `json:"params,omitempty"`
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
		msg := b.executeFlow(r.Context(), flow)
		writeJSON(w, http.StatusOK, map[string]string{"message": "Flow „" + flow.Name + "“ ausgeführt: " + msg})
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}

func validateFlow(flow *automationFlow) string {
	if strings.TrimSpace(flow.Name) == "" {
		return "name is required"
	}
	switch flow.TriggerType {
	case triggerSchedule, triggerNewObject, triggerDocPublished, triggerManual:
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
	if len(flow.Steps) == 0 || len(flow.Steps) > 12 {
		return "flow needs 1..12 steps"
	}
	for _, s := range flow.Steps {
		switch s.Type {
		case stepAIText, stepSiteCheck, stepMail, stepTranslate, stepTranslatePage:
		default:
			return "unknown step type: " + s.Type
		}
	}
	return ""
}

func (b *aiBundle) listFlows(ctx context.Context) ([]automationFlow, error) {
	rows, err := b.pool.Query(ctx, `
		SELECT id, name, enabled, trigger_type, trigger_data, steps, last_run_at, last_status, last_message, next_run_at
		FROM ai_flows ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []automationFlow
	for rows.Next() {
		var f automationFlow
		var triggerRaw, stepsRaw []byte
		if err := rows.Scan(&f.ID, &f.Name, &f.Enabled, &f.TriggerType, &triggerRaw, &stepsRaw, &f.LastRunAt, &f.LastStatus, &f.LastMessage, &f.NextRunAt); err != nil {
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
	err := b.pool.QueryRow(ctx, `
		SELECT id, name, enabled, trigger_type, trigger_data, steps, last_run_at, last_status, last_message, next_run_at
		FROM ai_flows WHERE id = $1`, id).Scan(
		&f.ID, &f.Name, &f.Enabled, &f.TriggerType, &triggerRaw, &stepsRaw, &f.LastRunAt, &f.LastStatus, &f.LastMessage, &f.NextRunAt)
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
		_, err := b.pool.Exec(ctx, `
			UPDATE ai_flows SET name=$1, enabled=$2, trigger_type=$3, trigger_data=$4, steps=$5, updated_at=now()
			WHERE id=$6`, flow.Name, flow.Enabled, flow.TriggerType, triggerRaw, stepsRaw, flow.ID)
		return flow.ID, err
	}
	var id int64
	err := b.pool.QueryRow(ctx, `
		INSERT INTO ai_flows (name, enabled, trigger_type, trigger_data, steps)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		flow.Name, flow.Enabled, flow.TriggerType, triggerRaw, stepsRaw).Scan(&id)
	return id, err
}

// executeFlow runs the steps of one flow and records the outcome.
func (b *aiBundle) executeFlow(ctx context.Context, flow *automationFlow) string {
	var notes []string
	status := "ok"
	for _, step := range flow.Steps {
		note, err := b.executeStep(ctx, step)
		if err != nil {
			status = "error"
			notes = append(notes, step.Type+": "+err.Error())
			break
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
	_, _ = b.pool.Exec(ctx, `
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

func (b *aiBundle) executeStep(ctx context.Context, step automationStep) (string, error) {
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
		report, err := b.runSiteChecks(ctx)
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
		obj, err := b.host.GetObject(ctx, systemAccess(), objectID)
		if err != nil || obj == nil {
			return "", fmt.Errorf("Objekt %d nicht gefunden", objectID)
		}
		changed, err := b.translateObjectData(ctx, obj.Data)
		if err != nil {
			return "", err
		}
		if changed > 0 {
			if err := b.host.UpdateObject(ctx, systemAccess(), obj.ID, obj.Data); err != nil {
				return "", err
			}
		}
		return fmt.Sprintf("%d Felder übersetzt", changed), nil
	case stepTranslatePage:
		var docID int64
		if _, err := fmt.Sscan(step.Params["document_id"], &docID); err != nil || docID <= 0 {
			return "", fmt.Errorf("document_id fehlt oder ungültig")
		}
		doc, err := b.loadDocument(ctx, docID)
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
		editables, err := b.loadEditables(ctx, doc.ID)
		if err != nil {
			return "", err
		}
		_, changed, err := b.translateEditables(ctx, editables, doc.Language, target)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Seite %s: %d Editables nach %s übersetzt (Entwurf)", doc.Path, changed, target), nil
	default:
		return "", fmt.Errorf("unknown step %q", step.Type)
	}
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
// appeared since the last run.
func (b *aiBundle) pollNewObjectTrigger(ctx context.Context, flow *automationFlow) {
	classKey, _ := flow.TriggerData["class_key"].(string)
	if classKey == "" {
		return
	}
	since := time.Time{}
	if flow.LastRunAt != nil {
		since = *flow.LastRunAt
	}
	var count int
	err := b.pool.QueryRow(ctx, `
		SELECT count(*) FROM objects o JOIN classes c ON c.id = o.class_id
		WHERE c.key = $1 AND o.created_at > $2`,
		classKey, since).Scan(&count)
	if err != nil || count == 0 {
		return
	}
	b.executeFlow(ctx, flow)
}

// pollDocPublishedTrigger fires when a document was published recently.
func (b *aiBundle) pollDocPublishedTrigger(ctx context.Context, flow *automationFlow) {
	since := time.Time{}
	if flow.LastRunAt != nil {
		since = *flow.LastRunAt
	}
	var count int
	err := b.pool.QueryRow(ctx, `
		SELECT count(*) FROM documents WHERE published = true AND updated_at > $1`,
		since).Scan(&count)
	if err != nil || count == 0 {
		return
	}
	b.executeFlow(ctx, flow)
}

var _ = bundle.RightView
var _ = pgx.ErrNoRows

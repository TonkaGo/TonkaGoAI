package tonkagoai

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/TonkaGo/TonkaGoAI/internal/automation"
)

// automationFlow is one stored automation. Graph is the v2 node graph;
// flows saved before v2 have only TriggerType/TriggerData/Steps and are
// converted on load (legacyGraph) until they are saved again.
type automationFlow struct {
	ID          int64                   `json:"id"`
	Name        string                  `json:"name"`
	Description string                  `json:"description,omitempty"`
	Enabled     bool                    `json:"enabled"`
	Graph       *automation.Graph       `json:"graph,omitempty"`
	TriggerType string                  `json:"trigger_type"`
	TriggerData map[string]any          `json:"trigger_data,omitempty"`
	Steps       []automation.LegacyStep `json:"steps,omitempty"`
	LastRunAt   *time.Time              `json:"last_run_at,omitempty"`
	LastStatus  string                  `json:"last_status,omitempty"`
	LastMessage string                  `json:"last_message,omitempty"`
	NextRunAt   *time.Time              `json:"next_run_at,omitempty"`
	// Issue says why the flow cannot run yet (computed on load, empty =
	// complete). A paused flow with an issue is a draft; it can be saved
	// and edited, but neither enabled nor run.
	Issue string `json:"issue,omitempty"`
	// OwnerID is the studio user whose rights triggered runs use (set
	// from the saving user, never from the request body).
	OwnerID int64 `json:"owner_id,omitempty"`
}

const flowColumns = `id, name, description, enabled, trigger_type, trigger_data, steps, graph, last_run_at, last_status, last_message, next_run_at, COALESCE(owner_user_id, 0)`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanFlow(row rowScanner) (automationFlow, error) {
	var f automationFlow
	var triggerRaw, stepsRaw, graphRaw []byte
	if err := row.Scan(&f.ID, &f.Name, &f.Description, &f.Enabled, &f.TriggerType, &triggerRaw, &stepsRaw, &graphRaw,
		&f.LastRunAt, &f.LastStatus, &f.LastMessage, &f.NextRunAt, &f.OwnerID); err != nil {
		return f, err
	}
	_ = json.Unmarshal(triggerRaw, &f.TriggerData)
	_ = json.Unmarshal(stepsRaw, &f.Steps)
	if len(graphRaw) > 0 && string(graphRaw) != "null" {
		var g automation.Graph
		if json.Unmarshal(graphRaw, &g) == nil {
			f.Graph = &g
		}
	}
	if f.Graph == nil {
		f.Graph = automation.LegacyGraph(f.TriggerType, f.TriggerData, f.Steps)
	}
	f.Issue = automation.ValidateGraph(f.Graph)
	if f.LastStatus == "error" || f.LastStatus == "warning" {
		f.LastMessage = publicRunError(f.LastMessage)
	}
	return f, nil
}

// publicRunError hides stored error details of older runs. Only the
// missing approval is named, because the reader has to act on it.
func publicRunError(message string) string {
	if strings.HasSuffix(message, errAINeedsApproval.Error()) {
		return errAINeedsApproval.Error()
	}
	return operationFailed
}

func (b *aiBundle) listFlows(ctx context.Context) ([]automationFlow, error) {
	return b.queryFlows(ctx, "")
}

// queryFlows lists flows; where is a fixed SQL condition of the caller.
func (b *aiBundle) queryFlows(ctx context.Context, where string) ([]automationFlow, error) {
	rows, err := b.db.Query(ctx, `SELECT `+flowColumns+` FROM ai_flows `+where+`ORDER BY lower(name), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []automationFlow{}
	for rows.Next() {
		f, err := scanFlow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// listWebhookFlows loads the enabled flows that a webhook can start.
func (b *aiBundle) listWebhookFlows(ctx context.Context) ([]automationFlow, error) {
	return b.queryFlows(ctx, `WHERE enabled AND trigger_type IN ('trigger.webhook', 'webhook') `)
}

func (b *aiBundle) getFlow(ctx context.Context, id int64) (*automationFlow, error) {
	f, err := scanFlow(b.db.QueryRow(ctx, `SELECT `+flowColumns+` FROM ai_flows WHERE id = $1`, id))
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// saveFlow stores a graph flow whose structure is validated; a draft may
// lack the trigger or settings. next_run_at is recomputed for complete
// schedule flows so a saved schedule never fires immediately.
func (b *aiBundle) saveFlow(ctx context.Context, flow *automationFlow) (int64, error) {
	graphRaw, err := json.Marshal(flow.Graph)
	if err != nil {
		return 0, err
	}
	var next *time.Time
	flow.TriggerType = ""
	if trigger := flow.Graph.Trigger(); trigger != nil {
		flow.TriggerType = trigger.Type
		if trigger.Type == "trigger.schedule" && automation.ValidateGraph(flow.Graph) == "" {
			t := automation.NextRun(trigger.Params, time.Now())
			next = &t
		}
	}
	if flow.ID > 0 {
		tag, err := b.db.Exec(ctx, `
			UPDATE ai_flows SET name=$1, description=$2, enabled=$3, trigger_type=$4, trigger_data='{}'::jsonb, steps='[]'::jsonb,
				graph=$5, owner_user_id=$6, next_run_at=$7, updated_at=now()
			WHERE id=$8`, flow.Name, flow.Description, flow.Enabled, flow.TriggerType, graphRaw, flow.OwnerID, next, flow.ID)
		if err != nil {
			return 0, err
		}
		if tag.RowsAffected() == 0 {
			return 0, errFlowNotFound
		}
		return flow.ID, nil
	}
	var id int64
	err = b.db.QueryRow(ctx, `
		INSERT INTO ai_flows (name, description, enabled, trigger_type, trigger_data, steps, graph, owner_user_id, next_run_at)
		VALUES ($1,$2,$3,$4,'{}'::jsonb,'[]'::jsonb,$5,$6,$7) RETURNING id`,
		flow.Name, flow.Description, flow.Enabled, flow.TriggerType, graphRaw, flow.OwnerID, next).Scan(&id)
	return id, err
}

func (b *aiBundle) deleteFlow(ctx context.Context, id int64) error {
	tag, err := b.db.Exec(ctx, `DELETE FROM ai_flows WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errFlowNotFound
	}
	return nil
}

func (b *aiBundle) setFlowEnabled(ctx context.Context, id int64, enabled bool) error {
	tag, err := b.db.Exec(ctx, `UPDATE ai_flows SET enabled=$1, updated_at=now() WHERE id=$2`, enabled, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errFlowNotFound
	}
	return nil
}

// --- run log -------------------------------------------------------------

type flowRunRecord struct {
	ID         int64          `json:"id"`
	FlowID     int64          `json:"flow_id"`
	Mode       string         `json:"mode"`
	Status     string         `json:"status"`
	Message    string         `json:"message"`
	Trigger    map[string]any `json:"trigger,omitempty"`
	Steps      []runStep      `json:"steps"`
	StartedAt  time.Time      `json:"started_at"`
	FinishedAt *time.Time     `json:"finished_at,omitempty"`
}

func (b *aiBundle) startRunRecord(ctx context.Context, flowID int64, mode string, trigger map[string]any) int64 {
	if b.db == nil || flowID <= 0 {
		return 0
	}
	raw, _ := json.Marshal(previewValue(trigger))
	var id int64
	if err := b.db.QueryRow(ctx, `INSERT INTO ai_flow_runs (flow_id, mode, status, trigger_data) VALUES ($1,$2,'running',$3) RETURNING id`,
		flowID, mode, raw).Scan(&id); err != nil {
		return 0
	}
	return id
}

func (b *aiBundle) finishRunRecord(ctx context.Context, flow *automationFlow, runID int64, result runResult) {
	if b.db == nil || flow.ID <= 0 {
		return
	}
	stepsRaw, _ := json.Marshal(result.Steps)
	if runID > 0 {
		_, _ = b.db.Exec(ctx, `UPDATE ai_flow_runs SET status=$1, message=$2, steps=$3, finished_at=now() WHERE id=$4`,
			result.Status, result.Message, stepsRaw, runID)
		_, _ = b.db.Exec(ctx, `DELETE FROM ai_flow_runs WHERE flow_id=$1 AND id NOT IN (
			SELECT id FROM ai_flow_runs WHERE flow_id=$1 ORDER BY id DESC LIMIT $2)`, flow.ID, maxRunsKept)
	}
	_, _ = b.db.Exec(ctx, `UPDATE ai_flows SET last_run_at=now(), last_status=$1, last_message=$2 WHERE id=$3`,
		result.Status, result.Message, flow.ID)
}

func (b *aiBundle) listRuns(ctx context.Context, flowID int64, limit int) ([]flowRunRecord, error) {
	rows, err := b.db.Query(ctx, `SELECT id, flow_id, mode, status, message, trigger_data, steps, started_at, finished_at
		FROM ai_flow_runs WHERE flow_id=$1 ORDER BY id DESC LIMIT $2`, flowID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []flowRunRecord{}
	for rows.Next() {
		var r flowRunRecord
		var triggerRaw, stepsRaw []byte
		if err := rows.Scan(&r.ID, &r.FlowID, &r.Mode, &r.Status, &r.Message, &triggerRaw, &stepsRaw, &r.StartedAt, &r.FinishedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(triggerRaw, &r.Trigger)
		_ = json.Unmarshal(stepsRaw, &r.Steps)
		if r.Steps == nil {
			r.Steps = []runStep{}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

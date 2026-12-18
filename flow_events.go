package tonkagoai

import (
	"context"
	"encoding/json"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tonkago/tonkago"
	"github.com/tonkago/tonkago/bundle"
)

// Element triggers: the bundle registers one after hook (observe only,
// it can never block or change a mutation). The hook writes the event
// to the bundle's own queue table when at least one enabled flow
// listens for that kind and action; the worker claims queued events and
// runs the matching flows with the rights of their owners. The queue is
// lossless across restarts (an event is deleted when it is claimed).

const (
	workerInterval  = 5 * time.Second
	eventBatch      = 50
	maxEventsPerTic = 500
	maxChainDepth   = 3
)

var _ tonkago.HookProvider = (*aiBundle)(nil)

// Hooks registers the automation event hook (after hook, observe only).
func (b *aiBundle) Hooks() []tonkago.HookRegistration {
	return []tonkago.HookRegistration{{Name: "ai.automations", Observe: true, Hook: b.onElementEvent}}
}

// triggerIndex caches which kind:action pairs enabled flows listen to.
type triggerIndex struct {
	mu     sync.RWMutex
	ready  bool
	listen map[string]bool
	wake   chan struct{}
}

func (t *triggerIndex) set(listen map[string]bool) {
	t.mu.Lock()
	t.listen, t.ready = listen, true
	t.mu.Unlock()
}

func (t *triggerIndex) wants(kind, action string) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if !t.ready {
		return true // not loaded yet: queue, the worker filters
	}
	return t.listen[kind+":"+action]
}

func (t *triggerIndex) signal() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

func (b *aiBundle) onElementEvent(ctx context.Context, event tonkago.HookEvent) error {
	if !b.triggers.wants(event.Kind, event.Action) {
		return nil
	}
	if _, err := b.Store(); err != nil {
		return nil
	}
	origin, _ := originFrom(ctx)
	if origin.Depth >= maxChainDepth {
		return nil
	}
	insertCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_, err := b.db.Exec(insertCtx, `INSERT INTO ai_flow_events (kind, action, element_id, path, actor_id, origin_flow, depth)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, event.Kind, event.Action, event.ID, event.Path, event.UserID, origin.FlowID, origin.Depth)
	if err != nil {
		return err
	}
	b.triggers.signal()
	return nil
}

// refreshTriggers rebuilds the trigger index from the enabled flows.
func (b *aiBundle) refreshTriggers(flows []automationFlow) {
	listen := map[string]bool{}
	for _, f := range flows {
		if !f.Enabled || f.Graph == nil {
			continue
		}
		trigger := f.Graph.trigger()
		if trigger == nil || trigger.Type != "trigger.element" {
			continue
		}
		for _, action := range splitList(trigger.Params["actions"]) {
			listen[trigger.Params["kind"]+":"+action] = true
		}
	}
	b.triggers.set(listen)
}

// --- worker ----------------------------------------------------------------

type automationWorker struct {
	bundle *aiBundle
}

// Workers returns the automation worker (events, schedules).
func (b *aiBundle) Workers() []bundle.Worker {
	return []bundle.Worker{&automationWorker{bundle: b}}
}

func (w *automationWorker) Start(ctx context.Context) {
	// The host calls Start synchronously before serving HTTP: the loop
	// runs in its own goroutine.
	go w.loop(ctx)
}

func (w *automationWorker) Stop(ctx context.Context) error { return nil }

func (w *automationWorker) loop(ctx context.Context) {
	ticker := time.NewTicker(workerInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-w.bundle.triggers.wake:
		}
		w.tick(ctx)
	}
}

func (w *automationWorker) tick(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("ai automations: worker panic", "panic", r)
		}
	}()
	b := w.bundle
	if _, err := b.Store(); err != nil {
		return
	}
	flows, err := b.listFlows(ctx)
	if err != nil {
		return
	}
	b.refreshTriggers(flows)
	b.processEvents(ctx, flows)
	b.runDueSchedules(ctx, flows)
}

type queuedEvent struct {
	ID         int64
	Kind       string
	Action     string
	ElementID  int64
	Path       string
	ActorID    int64
	OriginFlow int64
	Depth      int
}

func (b *aiBundle) claimEvents(ctx context.Context) ([]queuedEvent, error) {
	rows, err := b.db.Query(ctx, `DELETE FROM ai_flow_events WHERE id IN (
			SELECT id FROM ai_flow_events ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED)
		RETURNING id, kind, action, element_id, path, actor_id, origin_flow, depth`, eventBatch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []queuedEvent
	for rows.Next() {
		var e queuedEvent
		if err := rows.Scan(&e.ID, &e.Kind, &e.Action, &e.ElementID, &e.Path, &e.ActorID, &e.OriginFlow, &e.Depth); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, rows.Err()
}

func (b *aiBundle) processEvents(ctx context.Context, flows []automationFlow) {
	handled := 0
	for handled < maxEventsPerTic {
		events, err := b.claimEvents(ctx)
		if err != nil || len(events) == 0 {
			return
		}
		handled += len(events)
		for _, event := range events {
			for i := range flows {
				flow := &flows[i]
				if !flow.Enabled {
					continue
				}
				trigger := flow.Graph.trigger()
				if trigger == nil || !eventMatches(trigger, flow.ID, event) {
					continue
				}
				b.runForEvent(ctx, flow, trigger, event)
			}
		}
	}
}

// eventMatches applies the static trigger filters (kind, action, path,
// chain rules); class and field filters need the element and run later.
func eventMatches(trigger *flowNode, flowID int64, event queuedEvent) bool {
	if trigger.Type != "trigger.element" || trigger.Params["kind"] != event.Kind {
		return false
	}
	matched := false
	for _, action := range splitList(trigger.Params["actions"]) {
		if action == event.Action {
			matched = true
			break
		}
	}
	if !matched {
		return false
	}
	if prefix := strings.TrimSpace(trigger.Params["path_prefix"]); prefix != "" && !strings.HasPrefix(event.Path, prefix) {
		return false
	}
	if event.OriginFlow == flowID {
		return false // a flow never triggers itself
	}
	if event.Depth > 0 && trigger.Params["allow_chain"] != "true" {
		return false
	}
	return event.Depth < maxChainDepth
}

func (b *aiBundle) runForEvent(ctx context.Context, flow *automationFlow, trigger *flowNode, event queuedEvent) {
	access, err := b.flowAccess(ctx, flow)
	if err != nil {
		b.recordFlowError(ctx, flow, err)
		return
	}
	// The owner must be allowed to see the element at all.
	if event.Path != "" {
		if ok, err := b.host.Can(ctx, access, event.Kind, event.Path, bundle.RightView); err != nil || !ok {
			return
		}
	}
	data := map[string]any{"event": map[string]any{
		"kind": event.Kind, "action": event.Action, "id": float64(event.ElementID), "path": event.Path,
		"actor_id": float64(event.ActorID), "by_automation": event.Depth > 0,
	}}
	classKey := strings.TrimSpace(trigger.Params["class_key"])
	switch event.Kind {
	case "object":
		if obj, err := b.host.GetObject(ctx, access, event.ElementID); err == nil && obj != nil {
			if classKey != "" && obj.ClassKey != classKey {
				return
			}
			data["object"] = objectMap(obj)
			if fields := splitList(trigger.Params["watch_fields"]); len(fields) > 0 {
				changed, ok := b.watchChanged(ctx, flow.ID, obj, fields)
				if !ok {
					return
				}
				data["changed"] = changed
			}
		} else if classKey != "" || trigger.Params["watch_fields"] != "" {
			return // deleted or invisible: class/field filters cannot match
		}
	case "document":
		if doc, err := b.host.GetDocument(ctx, access, event.ElementID); err == nil && doc != nil {
			data["document"] = documentMap(doc)
		}
	case "asset":
		if asset, err := b.host.GetAsset(ctx, access, event.ElementID); err == nil && asset != nil {
			data["asset"] = assetMap(asset)
		}
	}
	b.runGraph(ctx, flow, access, "event", data, event.Depth)
}

// watchChanged compares the watched field values with the values seen
// on the last run of this flow for this element. The first observation
// counts as a change.
func (b *aiBundle) watchChanged(ctx context.Context, flowID int64, obj *bundle.Object, fields []string) ([]any, bool) {
	current := map[string]any{}
	for _, f := range fields {
		current[f] = obj.Data[f]
	}
	currentRaw, _ := json.Marshal(current)
	var previousRaw []byte
	err := b.db.QueryRow(ctx, `SELECT fingerprint FROM ai_flow_watch WHERE flow_id=$1 AND element_id=$2`, flowID, obj.ID).Scan(&previousRaw)
	previous := map[string]any{}
	if err == nil {
		_ = json.Unmarshal(previousRaw, &previous)
	}
	var changed []any
	for _, f := range fields {
		a, _ := json.Marshal(previous[f])
		c, _ := json.Marshal(current[f])
		if err != nil || string(a) != string(c) {
			changed = append(changed, f)
		}
	}
	if len(changed) == 0 {
		return nil, false
	}
	_, _ = b.db.Exec(ctx, `INSERT INTO ai_flow_watch (flow_id, element_id, fingerprint) VALUES ($1,$2,$3)
		ON CONFLICT (flow_id, element_id) DO UPDATE SET fingerprint=EXCLUDED.fingerprint, updated_at=now()`, flowID, obj.ID, currentRaw)
	return changed, true
}

// runDueSchedules runs schedule flows whose next run is due. The row is
// claimed with a conditional update, so two app instances never run
// the same slot twice.
func (b *aiBundle) runDueSchedules(ctx context.Context, flows []automationFlow) {
	now := time.Now()
	for i := range flows {
		flow := &flows[i]
		if !flow.Enabled {
			continue
		}
		trigger := flow.Graph.trigger()
		if trigger == nil || trigger.Type != "trigger.schedule" {
			continue
		}
		if flow.NextRunAt != nil && flow.NextRunAt.After(now) {
			continue
		}
		next := nextRun(trigger.Params, now)
		tag, err := b.db.Exec(ctx, `UPDATE ai_flows SET next_run_at=$1 WHERE id=$2 AND next_run_at IS NOT DISTINCT FROM $3`,
			next, flow.ID, flow.NextRunAt)
		if err != nil || tag.RowsAffected() == 0 {
			continue
		}
		if flow.NextRunAt == nil {
			continue // first slot after an upgrade: only schedule it
		}
		access, err := b.flowAccess(ctx, flow)
		if err != nil {
			b.recordFlowError(ctx, flow, err)
			continue
		}
		b.runGraph(ctx, flow, access, "schedule", map[string]any{"scheduled_at": flow.NextRunAt.Format(time.RFC3339)}, 0)
	}
}

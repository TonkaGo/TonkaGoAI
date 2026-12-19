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

// Event triggers: the bundle subscribes to the host event bus (durable,
// in order, retried). The subscription writes an event to the bundle's
// own queue table when at least one enabled flow listens for it
// (element trigger: kind and action; event trigger: name pattern); the
// worker claims queued events and runs the matching flows with the
// rights of their owners. security.* events never reach automations.

const (
	workerInterval  = 5 * time.Second
	eventBatch      = 50
	maxEventsPerTic = 500
	maxChainDepth   = 3
)

var _ tonkago.EventSubscriber = (*aiBundle)(nil)

// EventSubscriptions subscribes the automations to every bus event.
func (b *aiBundle) EventSubscriptions() []tonkago.EventSubscription {
	return []tonkago.EventSubscription{{Name: "ai.automations", Pattern: "*", Handle: b.onBusEvent}}
}

// triggerIndex caches what enabled flows listen to: "kind:action" of
// element triggers and the name patterns of event triggers.
type triggerIndex struct {
	mu       sync.RWMutex
	ready    bool
	listen   map[string]bool
	patterns []string
	wake     chan struct{}
}

func (t *triggerIndex) set(listen map[string]bool, patterns []string) {
	t.mu.Lock()
	t.listen, t.patterns, t.ready = listen, patterns, true
	t.mu.Unlock()
}

func (t *triggerIndex) wants(name, kind, action string) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if !t.ready {
		return true // not loaded yet: queue, the worker filters
	}
	if kind != "" && t.listen[kind+":"+action] {
		return true
	}
	for _, pattern := range t.patterns {
		if tonkago.MatchEventPattern(pattern, name) {
			return true
		}
	}
	return false
}

func (t *triggerIndex) signal() {
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

// elementParts splits an element event ("object.save") into kind and
// action; other events give empty strings.
func elementParts(event tonkago.Event) (string, string) {
	kind, action, ok := strings.Cut(event.Name, ".")
	if !ok || event.Kind != kind {
		return "", ""
	}
	switch kind {
	case "object", "document", "asset":
		return kind, action
	}
	return "", ""
}

func (b *aiBundle) onBusEvent(ctx context.Context, event tonkago.Event) error {
	kind, action := elementParts(event)
	if !b.triggers.wants(event.Name, kind, action) {
		return nil
	}
	if _, err := b.Store(); err != nil {
		return nil
	}
	if event.Depth >= maxChainDepth {
		return nil
	}
	data, err := json.Marshal(event.Data)
	if err != nil || event.Data == nil {
		data = []byte("{}")
	}
	insertCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	// An error makes the bus deliver the event again (durable).
	if _, err := b.db.Exec(insertCtx, `INSERT INTO ai_flow_events (kind, action, element_id, path, actor_id, origin_flow, depth, name, data, bus_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT (bus_id) WHERE bus_id > 0 DO NOTHING`,
		kind, action, event.ElementID, event.Path, event.UserID, flowFromOrigin(event.Origin), event.Depth,
		event.Name, data, event.ID); err != nil {
		return err
	}
	b.triggers.signal()
	return nil
}

// refreshTriggers rebuilds the trigger index from the enabled flows.
func (b *aiBundle) refreshTriggers(flows []automationFlow) {
	listen := map[string]bool{}
	var patterns []string
	for _, f := range flows {
		if !f.Enabled || f.Graph == nil {
			continue
		}
		trigger := f.Graph.trigger()
		switch {
		case trigger == nil:
		case trigger.Type == "trigger.element":
			for _, action := range splitList(trigger.Params["actions"]) {
				listen[trigger.Params["kind"]+":"+action] = true
			}
		case trigger.Type == "trigger.event":
			patterns = append(patterns, trigger.Params["events"])
		}
	}
	b.triggers.set(listen, patterns)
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
	Name       string
	Data       map[string]any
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
		RETURNING id, name, data, kind, action, element_id, path, actor_id, origin_flow, depth`, eventBatch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []queuedEvent
	for rows.Next() {
		var e queuedEvent
		var data []byte
		if err := rows.Scan(&e.ID, &e.Name, &data, &e.Kind, &e.Action, &e.ElementID, &e.Path, &e.ActorID, &e.OriginFlow, &e.Depth); err != nil {
			return nil, err
		}
		if len(data) > 2 {
			_ = json.Unmarshal(data, &e.Data)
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
	switch trigger.Type {
	case "trigger.element":
		if trigger.Params["kind"] != event.Kind {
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
	case "trigger.event":
		if event.Name == "" || !tonkago.MatchEventPattern(trigger.Params["events"], event.Name) {
			return false
		}
	default:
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
	eventData := event.Data
	// Events without an element (forms, mails, jobs) carry no path to
	// check: their data needs the right for the event log.
	if event.Path == "" && !access.IsAdmin() && !access.Has("events.view") {
		eventData = nil
	}
	if eventData == nil {
		eventData = map[string]any{}
	}
	data := map[string]any{"event": map[string]any{
		"name": event.Name, "kind": event.Kind, "action": event.Action, "id": float64(event.ElementID), "path": event.Path,
		"actor_id": float64(event.ActorID), "by_automation": event.Depth > 0, "data": eventData,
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

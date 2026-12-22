package tonkagoai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/TonkaGo/TonkaGoAI/internal/automation"
	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
	"github.com/TonkaGo/TonkaGoAI/migrations"
	tonkago "github.com/TonkaGo/TonkaGoCore"
	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/bundle/bundletest"
)

// After an AI step a node with an unreviewed effect needs the switch in
// the stored flow. An expression, which a model could fill, is no switch.
func TestEffectsAfterAINeedApproval(t *testing.T) {
	mail := func(allow string) *automation.Node {
		return &automation.Node{ID: "m", Type: "mail.send", Params: map[string]string{
			"document_id": "7", "recipients": "a@example.com", automation.AllowAIKey: allow}}
	}
	for _, test := range []struct {
		name   string
		usedAI bool
		node   *automation.Node
		sent   int
	}{
		{"no AI", false, mail(""), 1},
		{"AI without approval", true, mail(""), 0},
		{"AI with approval", true, mail("true"), 1},
		{"approval from an expression", true, mail("{{vars.answer}}"), 0},
	} {
		host := &mailHost{view: true, publish: true, profile: true}
		graph := &automation.Graph{Nodes: []automation.Node{*test.node}}
		state := &runState{b: &aiBundle{host: host}, access: bundletest.UserAccess(t, 5, false, permissions.Automations), graph: graph, usedAI: test.usedAI, status: "ok",
			scope: automation.ExprScope{"nodes": map[string]any{}, "vars": map[string]any{"answer": "true"}}}
		err := state.visit(context.Background(), "m")
		if len(host.sent) != test.sent || (err == nil) != (test.sent == 1) {
			t.Errorf("%s: sent %d, %v", test.name, len(host.sent), err)
		}
	}
}

// Asking a model marks the run even when the request fails.
func TestAIStepMarksRun(t *testing.T) {
	graph := &automation.Graph{Nodes: []automation.Node{{ID: "ki", Type: "ai.classify", ContinueOnError: true, Params: map[string]string{"input": "x", "categories": "one"}}}}
	state := &runState{b: &aiBundle{host: &mailHost{}}, graph: graph, status: "ok", scope: automation.ExprScope{"nodes": map[string]any{}, "vars": map[string]any{}}}
	_ = state.visit(context.Background(), "ki")
	if !state.usedAI {
		t.Fatal("run not marked")
	}
}

// chainHost is a mailHost with the tables of the bundle.
type chainHost struct {
	mailHost
	db bundle.DB
}

func (h *chainHost) DB() bundle.DB { return h.db }

// A change after an AI step keeps its mark in the event queue, so the
// next flow cannot act without approval either.
func TestApprovalFollowsEventChain(t *testing.T) {
	db := bundletest.DB(t, "ai", migrations.FS)
	b := &aiBundle{db: db, host: &chainHost{mailHost: mailHost{view: true, publish: true, profile: true}, db: db}}
	b.triggers.set(map[string]bool{"object:save": true}, nil)
	for i, origin := range []string{flowOriginName(3), flowOriginName(3) + originAfterAI} {
		if err := b.onBusEvent(t.Context(), tonkago.Event{ID: int64(i + 1), Name: "object.save", Kind: "object", ElementID: 9, Origin: origin, Depth: 1}); err != nil {
			t.Fatal(err)
		}
	}
	events, err := b.claimEvents(t.Context())
	if err != nil || len(events) != 2 || events[0].AfterAI || !events[1].AfterAI || events[1].OriginFlow != 3 {
		t.Fatalf("events = %+v, %v", events, err)
	}
	flow := &automationFlow{Graph: &automation.Graph{
		Nodes: []automation.Node{{ID: "start", Type: "trigger.manual"}, {ID: "m", Type: "mail.send", Params: map[string]string{
			"document_id": "7", "recipients": "a@example.com"}}},
		Connections: []automation.Connection{{From: "start", To: "m"}}}}
	for _, event := range events {
		result := b.runGraphAfter(t.Context(), flow, bundletest.UserAccess(t, 5, false, permissions.Automations), "event", nil, event.Depth, event.AfterAI)
		if (result.Status == "error") != event.AfterAI {
			t.Errorf("after AI %v: %s %s", event.AfterAI, result.Status, result.Message)
		}
	}
}

func TestActsOutside(t *testing.T) {
	for _, test := range []struct {
		node   string
		params map[string]string
		want   bool
	}{
		{"object.create", nil, false},
		{"object.create", map[string]string{"published": "true"}, true},
		{"object.set_field", nil, false},
		{"document.update", map[string]string{"editables_json": "[]"}, false},
		{"document.update", map[string]string{"published": "true"}, true},
		{"document.update", map[string]string{"seo_title": "x"}, true},
		{"document.publish", nil, true},
		{"object.delete", nil, true},
		{"http.request", nil, true},
		{"util.log", nil, false},
	} {
		if got := automation.ActsOutside(test.node, test.params); got != test.want {
			t.Errorf("%s %v = %v", test.node, test.params, got)
		}
	}
	// Every node with an unreviewed effect offers the switch.
	all := map[string]string{"published": "true", "seo_title": "x"}
	for _, nt := range automation.NodeTypes {
		offered := false
		for _, p := range nt.Params {
			offered = offered || p.Key == automation.AllowAIKey
		}
		if offered != automation.ActsOutside(nt.Type, all) {
			t.Errorf("%s: switch offered %v", nt.Type, offered)
		}
	}
	if strings.Contains(automation.DraftSystemPrompt(), automation.AllowAIKey) {
		t.Error("the model is told about the approval switch")
	}
}

type webhookHost struct {
	draftHost
	wait time.Duration
	hits int
}

func (h *webhookHost) AllowClient(*http.Request) (time.Duration, error) {
	h.hits++
	return h.wait, nil
}
func (h *webhookHost) UserAccess(context.Context, int64) (bundle.Access, error) {
	return h.access, nil
}

func TestWebhookLimits(t *testing.T) {
	db := bundletest.DB(t, "ai", migrations.FS)
	host := &webhookHost{draftHost: draftHost{db: db, access: bundletest.UserAccess(t, 5, false, permissions.Automations)}}
	b := &aiBundle{db: db, host: host}
	token := automation.NewWebhookToken()
	graph := &automation.Graph{Nodes: []automation.Node{{ID: "start", Type: "trigger.webhook", Params: map[string]string{"webhook_token": token}}}}
	if _, err := b.saveFlow(t.Context(), &automationFlow{Name: "hook", Enabled: true, Graph: graph, OwnerID: 5}); err != nil {
		t.Fatal(err)
	}
	call := func(token string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		b.serveWebhook(recorder, httptest.NewRequest(http.MethodPost, "/b/ai/webhook/"+token, strings.NewReader("{}")))
		return recorder
	}

	if got := call(token); got.Code != http.StatusOK || host.hits != 0 {
		t.Fatalf("valid token = %d %s, client limit used %d", got.Code, got.Body, host.hits)
	}
	unknown := strings.Repeat("x", 40)
	if got := call(unknown); got.Code != http.StatusNotFound || host.hits != 1 {
		t.Fatalf("unknown token = %d, hits %d", got.Code, host.hits)
	}
	host.wait = 5 * time.Second
	if got := call(unknown); got.Code != http.StatusTooManyRequests || got.Header().Get("Retry-After") != "6" {
		t.Fatalf("limited client = %d, %q", got.Code, got.Header().Get("Retry-After"))
	}

	now := time.Now()
	limit := webhookLimit{}
	for range webhookCalls {
		if limit.take(1, now) != 0 {
			t.Fatal("limited too early")
		}
	}
	if limit.take(1, now.Add(time.Second)) != webhookWindow-time.Second || limit.take(2, now) != 0 || limit.take(1, now.Add(webhookWindow)) != 0 {
		t.Fatal("window per flow is wrong")
	}
}

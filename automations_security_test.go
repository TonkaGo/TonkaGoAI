package tonkagoai

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tonkago/tonkago/bundle"
)

func manualGraph(nodes ...flowNode) *flowGraph {
	g := &flowGraph{Nodes: append([]flowNode{{ID: "start", Type: "trigger.manual"}}, nodes...)}
	previous := "start"
	for _, node := range nodes {
		g.Connections = append(g.Connections, flowConnection{From: previous, To: node.ID})
		previous = node.ID
	}
	return g
}

// Automations must never touch accounts, login data, passwords or
// roles — neither in node types nor in parameter keys.
func TestValidateGraphForbidsProtectedAreas(t *testing.T) {
	forbidden := []*flowGraph{
		manualGraph(flowNode{ID: "a", Type: "create_user"}),
		manualGraph(flowNode{ID: "a", Type: "update_password"}),
		manualGraph(flowNode{ID: "a", Type: "mail.send", Params: map[string]string{"document_id": "1", "recipients": "a@example.com", "user_id": "1"}}),
		manualGraph(flowNode{ID: "a", Type: "ai.text", Params: map[string]string{"prompt": "x", "api_key": "y"}}),
		manualGraph(flowNode{ID: "a", Type: "assign_role"}),
	}
	for i, g := range forbidden {
		if msg := validateGraph(g); msg == "" {
			t.Fatalf("forbidden graph %d accepted", i)
		}
	}
	allowed := manualGraph(
		flowNode{ID: "a", Type: "object.create", Params: map[string]string{"class_key": "artikel", "key": "x"}},
		flowNode{ID: "b", Type: "mail.send", Params: map[string]string{"document_id": "1", "recipients": "a@example.com"}},
	)
	if msg := validateGraph(allowed); msg != "" {
		t.Fatalf("allowed graph rejected: %s", msg)
	}
}

func TestValidateGraphStructure(t *testing.T) {
	cases := map[string]*flowGraph{
		"no trigger":  {Nodes: []flowNode{{ID: "a", Type: "util.log", Params: map[string]string{"message": "x"}}}},
		"two trigger": {Nodes: []flowNode{{ID: "a", Type: "trigger.manual"}, {ID: "b", Type: "trigger.manual"}}},
		"cycle": {Nodes: []flowNode{{ID: "s", Type: "trigger.manual"}, {ID: "a", Type: "util.log", Params: map[string]string{"message": "x"}}, {ID: "b", Type: "util.log", Params: map[string]string{"message": "x"}}},
			Connections: []flowConnection{{From: "s", To: "a"}, {From: "a", To: "b"}, {From: "b", To: "a"}}},
		"bad port": {Nodes: []flowNode{{ID: "s", Type: "trigger.manual"}, {ID: "a", Type: "util.log", Params: map[string]string{"message": "x"}}},
			Connections: []flowConnection{{From: "s", Port: "true", To: "a"}}},
		"into trigger": {Nodes: []flowNode{{ID: "s", Type: "trigger.manual"}, {ID: "a", Type: "util.log", Params: map[string]string{"message": "x"}}},
			Connections: []flowConnection{{From: "a", To: "s"}}},
		"bad id":           manualGraph(flowNode{ID: "a b", Type: "util.log", Params: map[string]string{"message": "x"}}),
		"missing required": manualGraph(flowNode{ID: "a", Type: "object.get"}),
		"unknown type":     manualGraph(flowNode{ID: "a", Type: "shell.exec"}),
	}
	for name, g := range cases {
		if msg := validateGraph(g); msg == "" {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A draft may be incomplete, but it must pass every structural and
// security rule of a finished flow.
func TestDraftStructure(t *testing.T) {
	drafts := map[string]*flowGraph{
		"empty":            {},
		"no trigger":       {Nodes: []flowNode{{ID: "a", Type: "util.log"}}},
		"missing required": manualGraph(flowNode{ID: "a", Type: "object.get"}),
		"bad schedule":     {Nodes: []flowNode{{ID: "s", Type: "trigger.schedule", Params: map[string]string{"mode": "daily"}}}},
	}
	for name, g := range drafts {
		if msg := validateStructure(g); msg != "" {
			t.Errorf("%s: draft rejected: %s", name, msg)
		}
		if validateGraph(g) == "" {
			t.Errorf("%s: incomplete flow counts as runnable", name)
		}
	}
	rejected := map[string]*flowGraph{
		"nil":             nil,
		"protected type":  manualGraph(flowNode{ID: "a", Type: "update_password"}),
		"protected param": manualGraph(flowNode{ID: "a", Type: "ai.text", Params: map[string]string{"api_key": "y"}}),
		"unknown type":    manualGraph(flowNode{ID: "a", Type: "shell.exec"}),
		"bad id":          manualGraph(flowNode{ID: "a b", Type: "util.log"}),
		"unknown target":  {Nodes: []flowNode{{ID: "s", Type: "trigger.manual"}}, Connections: []flowConnection{{From: "s", To: "x"}}},
	}
	for name, g := range rejected {
		if validateStructure(g) == "" {
			t.Errorf("%s: accepted as draft", name)
		}
	}
}

func TestValidateGraphWebhookToken(t *testing.T) {
	short := &flowGraph{Nodes: []flowNode{{ID: "s", Type: "trigger.webhook", Params: map[string]string{"webhook_token": "tooshort"}}}}
	if validateGraph(short) == "" {
		t.Fatal("short webhook token accepted")
	}
	bad := &flowGraph{Nodes: []flowNode{{ID: "s", Type: "trigger.webhook", Params: map[string]string{"webhook_token": strings.Repeat("a", 31) + "!"}}}}
	if validateGraph(bad) == "" {
		t.Fatal("webhook token with invalid characters accepted")
	}
	good := &flowGraph{Nodes: []flowNode{{ID: "s", Type: "trigger.webhook", Params: map[string]string{"webhook_token": newWebhookToken()}}}}
	if msg := validateGraph(good); msg != "" {
		t.Fatalf("valid webhook flow rejected: %s", msg)
	}
}

func TestPublicRoutesWebhookIsPostOnlyAndTokenScoped(t *testing.T) {
	b := Bundle().(*aiBundle)
	routes := b.PublicRoutes()
	if len(routes) != 1 {
		t.Fatalf("public routes = %d, want exactly the webhook", len(routes))
	}
	if routes[0].Method != http.MethodPost || !strings.Contains(routes[0].Path, "webhook") {
		t.Fatalf("route = %+v", routes[0])
	}
	recorder := httptest.NewRecorder()
	b.serveWebhook(recorder, httptest.NewRequest(http.MethodGet, "/b/ai/webhook/"+strings.Repeat("a", 40), nil))
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", recorder.Code)
	}
	recorder = httptest.NewRecorder()
	b.serveWebhook(recorder, httptest.NewRequest(http.MethodPost, "/b/ai/webhook/abc", strings.NewReader("{}")))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("short token status = %d, want 404", recorder.Code)
	}
}

func TestHTTPNodeRefusesInternalTargets(t *testing.T) {
	b := &aiBundle{}
	for _, target := range []string{"http://127.0.0.1/", "http://localhost:9200/", "http://10.0.0.5/", "http://[::1]/", "http://169.254.169.254/latest", "http://100.64.1.1/", "file:///etc/passwd"} {
		if _, err := b.executeHTTPNode(t.Context(), bundle.Access{}, map[string]string{"url": target}); err == nil {
			t.Errorf("internal target %s accepted", target)
		}
	}
	// allow_private is an admin-only switch.
	if _, err := b.executeHTTPNode(t.Context(), bundle.Access{}, map[string]string{"url": "http://127.0.0.1/", "allow_private": "true"}); err == nil ||
		!strings.Contains(err.Error(), "Admins") {
		t.Fatalf("non-admin allow_private: %v", err)
	}
	// Names that resolve to internal addresses are refused at dial time
	// (DNS rebinding): the dialer checks the resolved address.
	for _, ip := range []string{"127.0.0.1", "10.1.2.3", "192.168.0.1", "172.16.0.1", "::1", "fe80::1", "0.0.0.0"} {
		if !blockedIP(net.ParseIP(ip)) {
			t.Errorf("%s not blocked", ip)
		}
	}
	if blockedIP(net.ParseIP("93.184.216.34")) {
		t.Error("public address blocked")
	}
}

func TestLegacyFlowsConvertToGraphs(t *testing.T) {
	g := legacyGraph(triggerNewObject, map[string]any{"class_key": "news"}, []automationStep{
		{Type: stepAIText, Params: map[string]string{"prompt": "hi"}},
		{Type: stepLog, Params: map[string]string{"message": "x"}, ContinueOnError: true},
	})
	if msg := validateGraph(g); msg != "" {
		t.Fatalf("converted legacy flow invalid: %s", msg)
	}
	trigger := g.trigger()
	if trigger.Type != "trigger.element" || trigger.Params["class_key"] != "news" || trigger.Params["actions"] != "create" {
		t.Fatalf("trigger = %+v", trigger)
	}
	if len(g.Nodes) != 3 || g.Nodes[1].Type != "ai.text" || !g.Nodes[2].ContinueOnError {
		t.Fatalf("nodes = %+v", g.Nodes)
	}
}

func TestTemplatesOnlyMissUserSpecificValues(t *testing.T) {
	for _, tpl := range flowTemplates() {
		g := tpl.Graph
		msg := validateGraph(&g)
		if msg != "" && !strings.Contains(msg, "fehlt") {
			t.Errorf("template %s: %s", tpl.Key, msg)
		}
	}
}

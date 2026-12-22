package tonkagoai

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TonkaGo/TonkaGoAI/internal/automation"
	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/bundle/bundletest"
	"github.com/TonkaGo/TonkaGoCore/bundle/outbound"
)

func manualGraph(nodes ...automation.Node) *automation.Graph {
	g := &automation.Graph{Nodes: append([]automation.Node{{ID: "start", Type: "trigger.manual"}}, nodes...)}
	previous := "start"
	for _, node := range nodes {
		g.Connections = append(g.Connections, automation.Connection{From: previous, To: node.ID})
		previous = node.ID
	}
	return g
}

// Automations must never touch accounts, login data, passwords or
// roles — neither in node types nor in parameter keys.
func TestValidateGraphForbidsProtectedAreas(t *testing.T) {
	forbidden := []*automation.Graph{
		manualGraph(automation.Node{ID: "a", Type: "create_user"}),
		manualGraph(automation.Node{ID: "a", Type: "update_password"}),
		manualGraph(automation.Node{ID: "a", Type: "mail.send", Params: map[string]string{"document_id": "1", "recipients": "a@example.com", "user_id": "1"}}),
		manualGraph(automation.Node{ID: "a", Type: "ai.text", Params: map[string]string{"prompt": "x", "api_key": "y"}}),
		manualGraph(automation.Node{ID: "a", Type: "assign_role"}),
	}
	for i, g := range forbidden {
		if msg := automation.ValidateGraph(g); msg == "" {
			t.Fatalf("forbidden graph %d accepted", i)
		}
	}
	allowed := manualGraph(
		automation.Node{ID: "a", Type: "object.create", Params: map[string]string{"class_key": "artikel", "key": "x"}},
		automation.Node{ID: "b", Type: "mail.send", Params: map[string]string{"document_id": "1", "recipients": "a@example.com"}},
	)
	if msg := automation.ValidateGraph(allowed); msg != "" {
		t.Fatalf("allowed graph rejected: %s", msg)
	}
}

func TestValidateGraphStructure(t *testing.T) {
	cases := map[string]*automation.Graph{
		"no trigger":  {Nodes: []automation.Node{{ID: "a", Type: "util.log", Params: map[string]string{"message": "x"}}}},
		"two trigger": {Nodes: []automation.Node{{ID: "a", Type: "trigger.manual"}, {ID: "b", Type: "trigger.manual"}}},
		"cycle": {Nodes: []automation.Node{{ID: "s", Type: "trigger.manual"}, {ID: "a", Type: "util.log", Params: map[string]string{"message": "x"}}, {ID: "b", Type: "util.log", Params: map[string]string{"message": "x"}}},
			Connections: []automation.Connection{{From: "s", To: "a"}, {From: "a", To: "b"}, {From: "b", To: "a"}}},
		"bad port": {Nodes: []automation.Node{{ID: "s", Type: "trigger.manual"}, {ID: "a", Type: "util.log", Params: map[string]string{"message": "x"}}},
			Connections: []automation.Connection{{From: "s", Port: "true", To: "a"}}},
		"into trigger": {Nodes: []automation.Node{{ID: "s", Type: "trigger.manual"}, {ID: "a", Type: "util.log", Params: map[string]string{"message": "x"}}},
			Connections: []automation.Connection{{From: "a", To: "s"}}},
		"bad id":           manualGraph(automation.Node{ID: "a b", Type: "util.log", Params: map[string]string{"message": "x"}}),
		"missing required": manualGraph(automation.Node{ID: "a", Type: "object.get"}),
		"unknown type":     manualGraph(automation.Node{ID: "a", Type: "shell.exec"}),
	}
	for name, g := range cases {
		if msg := automation.ValidateGraph(g); msg == "" {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A draft may be incomplete, but it must pass every structural and
// security rule of a finished flow.
func TestDraftStructure(t *testing.T) {
	drafts := map[string]*automation.Graph{
		"empty":            {},
		"no trigger":       {Nodes: []automation.Node{{ID: "a", Type: "util.log"}}},
		"missing required": manualGraph(automation.Node{ID: "a", Type: "object.get"}),
		"bad schedule":     {Nodes: []automation.Node{{ID: "s", Type: "trigger.schedule", Params: map[string]string{"mode": "daily"}}}},
	}
	for name, g := range drafts {
		if msg := automation.ValidateStructure(g); msg != "" {
			t.Errorf("%s: draft rejected: %s", name, msg)
		}
		if automation.ValidateGraph(g) == "" {
			t.Errorf("%s: incomplete flow counts as runnable", name)
		}
	}
	rejected := map[string]*automation.Graph{
		"nil":             nil,
		"protected type":  manualGraph(automation.Node{ID: "a", Type: "update_password"}),
		"protected param": manualGraph(automation.Node{ID: "a", Type: "ai.text", Params: map[string]string{"api_key": "y"}}),
		"unknown type":    manualGraph(automation.Node{ID: "a", Type: "shell.exec"}),
		"bad id":          manualGraph(automation.Node{ID: "a b", Type: "util.log"}),
		"unknown target":  {Nodes: []automation.Node{{ID: "s", Type: "trigger.manual"}}, Connections: []automation.Connection{{From: "s", To: "x"}}},
	}
	for name, g := range rejected {
		if automation.ValidateStructure(g) == "" {
			t.Errorf("%s: accepted as draft", name)
		}
	}
}

func TestValidateGraphWebhookToken(t *testing.T) {
	short := &automation.Graph{Nodes: []automation.Node{{ID: "s", Type: "trigger.webhook", Params: map[string]string{"webhook_token": "tooshort"}}}}
	if automation.ValidateGraph(short) == "" {
		t.Fatal("short webhook token accepted")
	}
	bad := &automation.Graph{Nodes: []automation.Node{{ID: "s", Type: "trigger.webhook", Params: map[string]string{"webhook_token": strings.Repeat("a", 31) + "!"}}}}
	if automation.ValidateGraph(bad) == "" {
		t.Fatal("webhook token with invalid characters accepted")
	}
	good := &automation.Graph{Nodes: []automation.Node{{ID: "s", Type: "trigger.webhook", Params: map[string]string{"webhook_token": automation.NewWebhookToken()}}}}
	if msg := automation.ValidateGraph(good); msg != "" {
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
		!strings.Contains(err.Error(), "admins") {
		t.Fatalf("non-admin allow_private: %v", err)
	}
	// Names that resolve to internal addresses are refused at dial time
	// (DNS rebinding): the dialer checks the resolved address.
	for _, ip := range []string{"127.0.0.1", "10.1.2.3", "192.168.0.1", "172.16.0.1", "::1", "fe80::1", "0.0.0.0"} {
		if !outbound.BlockedIP(net.ParseIP(ip)) {
			t.Errorf("%s not blocked", ip)
		}
	}
	if outbound.BlockedIP(net.ParseIP("93.184.216.34")) {
		t.Error("public address blocked")
	}
}

func TestLegacyFlowsConvertToGraphs(t *testing.T) {
	g := automation.LegacyGraph(automation.TriggerNewObject, map[string]any{"class_key": "news"}, []automation.LegacyStep{
		{Type: automation.StepAIText, Params: map[string]string{"prompt": "hi"}},
		{Type: automation.StepLog, Params: map[string]string{"message": "x"}, ContinueOnError: true},
	})
	if msg := automation.ValidateGraph(g); msg != "" {
		t.Fatalf("converted legacy flow invalid: %s", msg)
	}
	trigger := g.Trigger()
	if trigger.Type != "trigger.element" || trigger.Params["class_key"] != "news" || trigger.Params["actions"] != "create" {
		t.Fatalf("trigger = %+v", trigger)
	}
	if len(g.Nodes) != 3 || g.Nodes[1].Type != "ai.text" || !g.Nodes[2].ContinueOnError {
		t.Fatalf("nodes = %+v", g.Nodes)
	}
}

func TestTemplatesOnlyMissUserSpecificValues(t *testing.T) {
	for _, tpl := range automation.Templates() {
		g := tpl.Graph
		msg := automation.ValidateGraph(&g)
		if msg != "" && !strings.Contains(msg, "is missing") {
			t.Errorf("template %s: %s", tpl.Key, msg)
		}
	}
}

func TestPrivateHTTPNodeNeedsFixedOrigin(t *testing.T) {
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer local.Close()
	config := map[string]string{"url": local.URL + "/{{id}}", "allow_private": "true"}
	resolved := map[string]string{"url": local.URL + "/42", "allow_private": "true"}
	if err := checkHTTPOrigin(config, resolved); err != nil {
		t.Fatal(err)
	}
	b := &aiBundle{}
	if _, err := b.executeHTTPNode(t.Context(), bundletest.UserAccess(t, 7, true), resolved); err != nil {
		t.Fatal(err)
	}
	config["allow_private"] = "{{flag}}"
	if checkHTTPOrigin(config, resolved) == nil {
		t.Fatal("dynamic private permission accepted")
	}
	config["allow_private"] = "true"
	config["url"] = "{{endpoint}}"
	if checkHTTPOrigin(config, resolved) == nil {
		t.Fatal("dynamic private origin accepted")
	}
	config = map[string]string{"headers": "Authorization: test", "url": "https://{{host}}/path"}
	if checkHTTPOrigin(config, map[string]string{"url": "https://service.example/path"}) == nil {
		t.Fatal("dynamic credential destination accepted")
	}
}

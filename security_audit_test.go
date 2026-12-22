package tonkagoai

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/TonkaGo/TonkaGoAI/internal/automation"
	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
	"github.com/TonkaGo/TonkaGoAI/migrations"
	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/bundle/bundletest"
	"github.com/TonkaGo/TonkaGoCore/bundle/outbound"
	"github.com/TonkaGo/TonkaGoCore/site"
)

// Flows run with the rights of their owner: others neither see them nor
// their webhook address, and cannot start, change or delete them.
func TestFlowsBelongToTheirOwner(t *testing.T) {
	db := bundletest.DB(t, "ai", migrations.FS)
	as := func(access bundle.Access, method, path, body string) (int, string) {
		t.Helper()
		b := &aiBundle{host: draftHost{db: db, access: access}}
		w := httptest.NewRecorder()
		b.serveAutomations(w, httptest.NewRequest(method, "/admin/plugins/ai/automations"+path, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	owner := bundletest.UserAccess(t, 5, false, permissions.Automations)
	other := bundletest.UserAccess(t, 6, false, permissions.Automations, permissions.Manage)
	admin := bundletest.UserAccess(t, 1, true)

	token := strings.Repeat("a", 40)
	graph := `"graph":{"nodes":[{"id":"start","type":"trigger.webhook","params":{"webhook_token":"` + token + `"}},` +
		`{"id":"a","type":"util.log","params":{"message":"x"}}],"connections":[{"from":"start","to":"a"}]}`
	status, body := as(owner, http.MethodPost, "/save", `{"name":"Meiner","enabled":false,`+graph+`}`)
	if status != http.StatusOK {
		t.Fatalf("save = %d %s", status, body)
	}
	var flow automationFlow
	if err := json.Unmarshal([]byte(body), &flow); err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(flow.ID, 10)

	if _, body := as(other, http.MethodGet, "/list", ""); strings.Contains(body, token) || strings.Contains(body, "Meiner") {
		t.Errorf("foreign flow listed: %s", body)
	}
	for _, request := range [][3]string{
		{http.MethodGet, "/" + id, ""},
		{http.MethodGet, "/" + id + "/runs", ""},
		{http.MethodPost, "/" + id + "/enable", `{"enabled":true}`},
		{http.MethodPost, "/" + id + "/run", `{}`},
		{http.MethodPost, "/" + id + "/duplicate", `{}`},
		{http.MethodPost, "/" + id + "/delete", `{}`},
		{http.MethodPost, "/save", `{"id":` + id + `,"name":"Übernommen","enabled":true,` + graph + `}`},
	} {
		if status, body := as(other, request[0], request[1], request[2]); status != http.StatusNotFound {
			t.Errorf("%s %s by another user = %d %s", request[0], request[1], status, body)
		}
	}
	// The same webhook address in a second flow.
	if status, body := as(other, http.MethodPost, "/save", `{"name":"Kopie","enabled":false,`+graph+`}`); status != http.StatusConflict {
		t.Errorf("shared webhook token = %d %s", status, body)
	}
	for name, access := range map[string]bundle.Access{"owner": owner, "admin": admin} {
		if status, _ := as(access, http.MethodGet, "/"+id, ""); status != http.StatusOK {
			t.Errorf("%s reads the flow = %d", name, status)
		}
		if _, body := as(access, http.MethodGet, "/list", ""); !strings.Contains(body, "Meiner") {
			t.Errorf("%s does not see the flow: %s", name, body)
		}
	}
	if status, body := as(owner, http.MethodPost, "/save", `{"id":`+id+`,"name":"Meiner 2","enabled":false,`+graph+`}`); status != http.StatusOK {
		t.Errorf("owner saves again = %d %s", status, body)
	}
}

// Values cannot grow without limit, however a flow combines them.
func TestFlowValuesAreBounded(t *testing.T) {
	double := strings.Repeat("{{vars.x}}", 200)
	run := func(nodes ...automation.Node) runResult {
		b := &aiBundle{}
		return b.runGraph(context.Background(), &automationFlow{Name: "t", Graph: manualGraph(nodes...)}, bundle.Access{}, "test", map[string]any{"payload": "seed"}, 0)
	}
	set := func(id, assignments string) automation.Node {
		return automation.Node{ID: id, Type: "logic.set", Params: map[string]string{"assignments": assignments}}
	}
	many := make([]string, 0, 60)
	for i := range 60 {
		many = append(many, "v"+strconv.Itoa(i)+"={{vars.big}}a")
	}
	for name, nodes := range map[string][]automation.Node{
		"repeated placeholder": {set("a", "x=0123456789"), set("b", "x="+double), set("c", "x="+double), set("d", "x="+double)},
		"chained json filter":  {set("a", `x="`), set("b", `x={{vars.x`+strings.Repeat("|json", 60)+`}}`)},
		"many variables": {set("a", "x=0123456789"), set("b", "y="+double), set("c", "big="+strings.Repeat("{{vars.y}}", 400)),
			set("d", strings.Join(many, "\n"))},
	} {
		if result := run(nodes...); result.Status != "error" {
			t.Errorf("%s: status %s (%s)", name, result.Status, result.Message)
		}
	}
	// A value that contains itself ends instead of running forever.
	if result := run(set("a", "x={{vars}}"), set("b", "y={{vars.x}} und {{vars.x}}")); result.Status != "error" {
		t.Errorf("self reference: %s (%s)", result.Status, result.Message)
	}
	if result := run(set("a", "x=Hallo {{trigger.payload}}"), automation.Node{ID: "b", Type: "util.log", Params: map[string]string{"message": "{{vars.x}}"}}); result.Status != "ok" {
		t.Errorf("normal flow: %s (%s)", result.Status, result.Message)
	}
	list := make([]any, 5000)
	for i := range list {
		list[i] = "x"
	}
	if _, err := automation.ResolveString(`{{l | join:"`+strings.Repeat("-", 5000)+`"}}`, automation.ExprScope{"l": list}, automation.ExprText); !errors.Is(err, automation.ErrExprTooLarge) {
		t.Errorf("join with a long separator: %v", err)
	}
}

// Inserted values stay one recipient or one header line.
func TestInsertedValuesCannotAddRecipientsOrHeaders(t *testing.T) {
	scope := automation.ExprScope{"trigger": map[string]any{"mail": "a@x.ch, b@x.ch;c@x.ch\nd@x.ch", "name": "x\r\nX-Evil: 1", "list": []any{"a@x.ch", "b@x.ch"}}}
	recipients, _ := automation.ResolveString("{{trigger.mail}}\nchef@x.ch", scope, automation.ParamMode("recipients"))
	if got := splitRecipients(recipients); len(got) != 2 || got[1] != "chef@x.ch" {
		t.Errorf("recipients = %q", got)
	}
	recipients, _ = automation.ResolveString(`{{trigger.list | join:", "}}`, scope, automation.ParamMode("recipients"))
	if got := splitRecipients(recipients); len(got) != 2 {
		t.Errorf("joined recipients = %q", got)
	}
	if headers, _ := automation.ResolveString("X-Name: {{trigger.name}}", scope, automation.ParamMode("headers")); strings.ContainsAny(headers, "\r\n") {
		t.Errorf("headers = %q", headers)
	}
}

func TestBlockedIPUnwrapsIPv4(t *testing.T) {
	for _, address := range []string{
		"64:ff9b::7f00:1", "64:ff9b::a9fe:a9fe", "64:ff9b:1::a00:1", "2002:7f00:1::", "2002:a00:1::1", "::127.0.0.1", "::ffff:10.0.0.1",
		"2001:0:7f00:1::", "fec0::1", "198.18.0.1", "192.0.0.8", "255.255.255.255", "240.0.0.1", "::1", "::", "100.64.0.1",
	} {
		if !outbound.BlockedIP(net.ParseIP(address)) {
			t.Errorf("%s must be blocked", address)
		}
	}
	for _, address := range []string{"8.8.8.8", "2606:4700::1111", "64:ff9b::808:808", "2a00:1450:4001:80b::200e", "192.0.2.1"} {
		if outbound.BlockedIP(net.ParseIP(address)) {
			t.Errorf("%s must be allowed", address)
		}
	}
}

// The stored key never goes to another address than the one it was
// entered for.
func TestStoredKeyStaysWithItsEndpoint(t *testing.T) {
	stored := []provider.Config{{Name: "OpenAI", Kind: "openai", BaseURL: "https://api.example/v1", APIKey: "sk-secret", Extra: map[string]string{"query": "v=1"}}}
	same := providerInput{Config: provider.Config{Name: "OpenAI", Kind: "openai", BaseURL: "https://api.example/v1/", Model: "neu", Extra: map[string]string{"query": "v=1", "temperature": "0"}}}
	if cfg, err := resolveInput(stored, same); err != nil || cfg.APIKey != "sk-secret" {
		t.Fatalf("same endpoint: %+v, %v", cfg, err)
	}
	for name, change := range map[string]func(*provider.Config){
		"address": func(c *provider.Config) { c.BaseURL = "https://attacker.example" },
		"default": func(c *provider.Config) { c.BaseURL = "" },
		"kind":    func(c *provider.Config) { c.Kind = "anthropic" },
		"query":   func(c *provider.Config) { c.Extra = nil },
		"path": func(c *provider.Config) {
			c.Extra = map[string]string{"query": "v=1", "chat_path": "@attacker.example/"}
		},
	} {
		changed := same
		change(&changed.Config)
		if cfg, err := resolveInput(stored, changed); err == nil || cfg.APIKey != "" {
			t.Errorf("%s changed: key %q, err %v", name, cfg.APIKey, err)
		}
		changed.APIKey = "sk-new"
		if cfg, err := resolveInput(stored, changed); err != nil || cfg.APIKey != "sk-new" {
			t.Errorf("%s changed with a new key: %+v, %v", name, cfg, err)
		}
	}
}

// mailHost grants the listed rights: view, publish and the SMTP profile.
type mailHost struct {
	bundle.Host
	view, publish, profile bool
	sent                   []site.EmailMessage
}

func (h *mailHost) MailStatus(context.Context) (bundle.MailStatus, error) {
	return bundle.MailStatus{}, nil
}
func (h *mailHost) SendRenderedMail(context.Context, bundle.RenderedMail) (site.EmailReceipt, error) {
	return site.EmailReceipt{}, errors.New("unexpected")
}
func (h *mailHost) MailDocument(context.Context, bundle.Access, int64) (*bundle.MailDocument, error) {
	if !h.view {
		return nil, errors.New("forbidden")
	}
	return &bundle.MailDocument{ID: 7, SiteID: 3, Path: "/mails/alert", Published: true}, nil
}
func (h *mailHost) Can(_ context.Context, _ bundle.Access, kind, path, right string) (bool, error) {
	return h.publish && kind == bundle.KindDocument && path == "/mails/alert" && right == bundle.RightPublish, nil
}
func (h *mailHost) MailProfiles(context.Context, bundle.Access, int64) ([]string, error) {
	return nil, nil
}
func (h *mailHost) MailProfile(_ context.Context, _ bundle.Access, siteID int64, requested string) (string, error) {
	if !h.profile || siteID != 3 || requested != "" {
		return "", errors.New("forbidden")
	}
	return "shop", nil
}
func (h *mailHost) UserAccess(context.Context, int64) (bundle.Access, error) {
	return bundle.Access{}, errors.New("unexpected")
}
func (h *mailHost) SendMail(_ context.Context, message site.EmailMessage) (site.EmailReceipt, error) {
	h.sent = append(h.sent, message)
	return site.EmailReceipt{}, nil
}

// A flow sends mail only with the rights its owner needs in the studio.
func TestMailNodeNeedsSendRights(t *testing.T) {
	node := automation.Node{ID: "m", Type: "mail.send", Params: map[string]string{"document_id": "7", "recipients": "a@example.com"}}
	for rights := range 8 {
		host := &mailHost{view: rights&1 != 0, publish: rights&2 != 0, profile: rights&4 != 0}
		b := &aiBundle{host: host}
		result := b.runGraph(context.Background(), &automationFlow{Name: "t", Graph: manualGraph(node)}, bundletest.UserAccess(t, 5, false, permissions.Automations), "test", nil, 0)
		allowed := rights == 7
		if (len(host.sent) == 1) != allowed || (result.Status == "ok") != allowed {
			t.Errorf("rights %03b: sent %d, %s %s", rights, len(host.sent), result.Status, result.Message)
		}
		if allowed && host.sent[0].Profile != "shop" {
			t.Errorf("profile = %q", host.sent[0].Profile)
		}
	}
}

// Parallel calls cannot pass a limit together.
func TestUsageLimitHoldsForParallelCalls(t *testing.T) {
	db := bundletest.DB(t, "ai", migrations.FS)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `INSERT INTO ai_limits (scope, subject_id, feature, period, max_requests) VALUES ('all', 0, '', 'day', 3)`); err != nil {
		t.Fatal(err)
	}
	access := bundletest.UserAccess(t, 5, false, permissions.Translate)
	b := &aiBundle{db: db, host: draftHost{db: db, access: access}}
	meter := provider.MeterFrom(b.withMeter(ctx, access, "translate"))
	var group sync.WaitGroup
	var mu sync.Mutex
	var open []provider.Reservation
	for range 12 {
		group.Go(func() {
			call, err := meter.Reserve(ctx, provider.Config{Name: "p"}, "m", provider.Usage{InputTokens: 10, Estimated: true})
			if err != nil {
				if !errors.Is(err, provider.ErrLimitReached) {
					t.Error(err)
				}
				return
			}
			mu.Lock()
			open = append(open, call)
			mu.Unlock()
		})
	}
	group.Wait()
	if len(open) != 3 {
		t.Fatalf("%d calls passed a limit of 3", len(open))
	}
	open[0].Settle(ctx, provider.Usage{InputTokens: 100, OutputTokens: 50})
	open[1].Release(ctx)
	used, err := b.usageIn(ctx, 5, "", "day")
	if err != nil || used.Requests != 2 || used.Tokens != 160 {
		t.Fatalf("usage = %+v, %v", used, err)
	}
	if _, err := meter.Reserve(ctx, provider.Config{Name: "p"}, "m", provider.Usage{}); err != nil {
		t.Fatalf("released call still counts: %v", err)
	}
}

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

	"github.com/tonkago/tonkago/bundle"
	"github.com/tonkago/tonkago/bundle/bundletest"
	"github.com/tonkago/tonkago/site"

	"github.com/TonkaGo/TonkaGoAI/migrations"
	"github.com/TonkaGo/TonkaGoAI/provider"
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
	owner := bundletest.UserAccess(t, 5, false, permAutomations)
	other := bundletest.UserAccess(t, 6, false, permAutomations, permManage)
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
	run := func(nodes ...flowNode) runResult {
		b := &aiBundle{}
		return b.runGraph(context.Background(), &automationFlow{Name: "t", Graph: manualGraph(nodes...)}, bundle.Access{}, "test", map[string]any{"payload": "seed"}, 0)
	}
	set := func(id, assignments string) flowNode {
		return flowNode{ID: id, Type: "logic.set", Params: map[string]string{"assignments": assignments}}
	}
	many := make([]string, 0, 60)
	for i := range 60 {
		many = append(many, "v"+strconv.Itoa(i)+"={{vars.big}}a")
	}
	for name, nodes := range map[string][]flowNode{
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
	if result := run(set("a", "x=Hallo {{trigger.payload}}"), flowNode{ID: "b", Type: "util.log", Params: map[string]string{"message": "{{vars.x}}"}}); result.Status != "ok" {
		t.Errorf("normal flow: %s (%s)", result.Status, result.Message)
	}
	list := make([]any, 5000)
	for i := range list {
		list[i] = "x"
	}
	if _, err := resolveString(`{{l | join:"`+strings.Repeat("-", 5000)+`"}}`, exprScope{"l": list}, exprText); !errors.Is(err, errExprTooLarge) {
		t.Errorf("join with a long separator: %v", err)
	}
}

// Inserted values stay one recipient or one header line.
func TestInsertedValuesCannotAddRecipientsOrHeaders(t *testing.T) {
	scope := exprScope{"trigger": map[string]any{"mail": "a@x.ch, b@x.ch;c@x.ch\nd@x.ch", "name": "x\r\nX-Evil: 1", "list": []any{"a@x.ch", "b@x.ch"}}}
	recipients, _ := resolveString("{{trigger.mail}}\nchef@x.ch", scope, paramMode("recipients"))
	if got := splitRecipients(recipients); len(got) != 2 || got[1] != "chef@x.ch" {
		t.Errorf("recipients = %q", got)
	}
	recipients, _ = resolveString(`{{trigger.list | join:", "}}`, scope, paramMode("recipients"))
	if got := splitRecipients(recipients); len(got) != 2 {
		t.Errorf("joined recipients = %q", got)
	}
	if headers, _ := resolveString("X-Name: {{trigger.name}}", scope, paramMode("headers")); strings.ContainsAny(headers, "\r\n") {
		t.Errorf("headers = %q", headers)
	}
}

func TestBlockedIPUnwrapsIPv4(t *testing.T) {
	for _, address := range []string{
		"64:ff9b::7f00:1", "64:ff9b::a9fe:a9fe", "64:ff9b:1::a00:1", "2002:7f00:1::", "2002:a00:1::1", "::127.0.0.1", "::ffff:10.0.0.1",
		"2001:0:7f00:1::", "fec0::1", "198.18.0.1", "192.0.0.8", "255.255.255.255", "240.0.0.1", "::1", "::", "100.64.0.1",
	} {
		if !blockedIP(net.ParseIP(address)) {
			t.Errorf("%s must be blocked", address)
		}
	}
	for _, address := range []string{"8.8.8.8", "2606:4700::1111", "64:ff9b::808:808", "2a00:1450:4001:80b::200e", "192.0.2.1"} {
		if blockedIP(net.ParseIP(address)) {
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

type mailHost struct {
	bundle.Host
	visible bool
	sent    int
}

func (h *mailHost) GetDocument(context.Context, bundle.Access, int64) (*bundle.Document, error) {
	if !h.visible {
		return nil, errors.New("forbidden")
	}
	return &bundle.Document{ID: 7}, nil
}

func (h *mailHost) SendMail(context.Context, site.EmailMessage) (site.EmailReceipt, error) {
	h.sent++
	return site.EmailReceipt{}, nil
}

func TestMailNodeNeedsViewRight(t *testing.T) {
	node := flowNode{ID: "m", Type: "mail.send", Params: map[string]string{"document_id": "7", "recipients": "a@example.com"}}
	for _, visible := range []bool{false, true} {
		host := &mailHost{visible: visible}
		b := &aiBundle{host: host}
		result := b.runGraph(context.Background(), &automationFlow{Name: "t", Graph: manualGraph(node)}, bundletest.UserAccess(t, 5, false, permAutomations), "test", nil, 0)
		if (host.sent == 1) != visible || (result.Status == "ok") != visible {
			t.Errorf("visible %v: sent %d, %s %s", visible, host.sent, result.Status, result.Message)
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
	access := bundletest.UserAccess(t, 5, false, permTranslate)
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

func TestThemeMarkupBypasses(t *testing.T) {
	check := func(path, content string) string {
		return strings.Join(themeStaticCheck(themeFile{Path: path, Content: content}), "; ")
	}
	for _, markup := range []string{
		`<svg/onload=alert(1)>`, `<img src="x"/onerror=alert(1)>`, `<a href="java&#115;cript:alert(1)">x</a>`, "<a href=\"java\tscript:alert(1)\">x</a>",
		`<img {{ if .a }}on{{ end }}error=alert(1) src=x>`, `<img {{ "o" }}nerror=alert(1) src=x>`, `<s{{ "cript" }}>alert(1)</script>`,
		`<svg><animate attributeName="href" values="javascript:alert(1)"/></svg>`,
		`<svg><image href="//evil.example/p"/></svg>`, `<a href="/x" ping="https://evil.example/p">x</a>`, `<table background="//evil.example/p">`,
		`<img srcset="a.png 1x, //evil.example/p 2x">`, `<img src="\\evil.example/p">`, `<img src="/\evil.example/p">`, `<img src="https:evil.example/p">`,
		`<img src="{{ print "https:" "//evil.example/p" }}">`, `<img src="{{ "//" }}evil.example/p">`, `<div style="background:u\72l(//evil.example/t.gif)">x</div>`,
		`<style>@\69mport "//evil.example/x.css";</style>`, `{{ if }}`,
	} {
		if check("templates/site/documents/x.html", `{{ define "content" }}`+markup+`{{ end }}`) == "" {
			t.Errorf("accepted %s", markup)
		}
	}
	for _, css := range []string{
		`a{background:u\72l(//evil.example/t.gif)}`, `@\69mport "x.css";`, `a{background:url("\\\\evil.example/p")}`, `a{background:image-set("https://evil.example/a" 1x)}`,
		`a{background:url(/**/https://evil.example/a)}`,
	} {
		if check("templates/site/assets/theme.css", css) == "" {
			t.Errorf("accepted %s", css)
		}
	}
	for path, content := range map[string]string{
		"templates/site/documents/ok.html": `{{ define "content" }}<h{{ .level }} class="{{ if eq .a "b" }}x{{ end }} y" id="t">{{ .Doc.Editable.Input "title" (dict "placeholder" "Titel") }}</h{{ .level }}>
			<a href="https://example.com">extern</a> <a href="mailto:a@example.com">Mail</a><img src="/thumb/card/{{ .id }}" srcset="/a.png 1x, /b.png 2x" alt="online, on time">
			<input name="x" {{ if .c }}checked{{ end }}><img src="data:image/png;base64,iVBORw0KGgo=" alt=""><p style="color:red">{{ range .list }}{{ . }}{{ end }}</p>{{ end }}`,
		"bricks/a/render.html":         `{{ $to := "../x" }}{{ if and .to (not (contains .to "://")) }}{{ $to = .to }}{{ end }}<a href="{{ $to }}">x</a>`,
		"templates/site/assets/ok.css": `/* Kopf */ .a::before{content:"\201C"} .b{background:url("/static/a.png")} .c{background:url(data:image/png;base64,AAAA)} .md\:flex{display:flex}`,
	} {
		if problems := check(path, content); problems != "" {
			t.Errorf("%s rejected: %s", path, problems)
		}
	}
}

func TestThemeTrustRules(t *testing.T) {
	for _, test := range []struct {
		name        string
		file        themeFile
		user, admin bool
	}{
		{"script", themeFile{Path: "templates/site/assets/theme.js", Content: "a()"}, false, true},
		{"script download", themeFile{Path: "frontend/a/b.js", Content: "a()", Download: true}, true, true},
		{"rich text field", themeFile{Path: "bricks/a/render.html", Content: `<p>{{ html .text }}</p>`}, false, true},
		{"existing rich text field", themeFile{Path: "bricks/a/render.html", Before: `{{ html .text }}`, Content: `<p>{{ html .text }}</p>`}, true, true},
		{"built markup", themeFile{Path: "bricks/a/render.html", Content: `{{ html (print "\x3cimg src=x o" "nerror=alert(1)\x3e") }}`}, false, false},
		{"piped markup", themeFile{Path: "bricks/a/render.html", Content: `{{ print "\x3cimg" | html }}`}, false, false},
		{"inky", themeFile{Path: "templates/site/documents/a.html", Content: `{{ inky .x }}`}, false, false},
		{"plain", themeFile{Path: "bricks/a/render.html", Content: `<p>{{ .text }}</p>`}, true, true},
	} {
		if ok := len(themeTrustProblems(test.file, false)) == 0; ok != test.user {
			t.Errorf("%s: user accepted = %v", test.name, ok)
		}
		if ok := len(themeTrustProblems(test.file, true)) == 0; ok != test.admin {
			t.Errorf("%s: admin accepted = %v", test.name, ok)
		}
	}
}

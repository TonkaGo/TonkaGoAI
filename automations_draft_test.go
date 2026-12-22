package tonkagoai

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/bundle/bundletest"

	"github.com/TonkaGo/TonkaGoAI/migrations"
)

// draftHost is the part of the host the automations API needs.
type draftHost struct {
	bundle.Host
	db     bundle.DB
	access bundle.Access
}

func (h draftHost) DB() bundle.DB { return h.db }
func (h draftHost) AccessFromRequest(*http.Request) (bundle.Access, error) {
	return h.access, nil
}

// An incomplete flow is stored as a paused draft and can be continued
// later; it only becomes active once it is complete.
func TestAutomationDrafts(t *testing.T) {
	b := &aiBundle{host: draftHost{db: bundletest.DB(t, "ai", migrations.FS), access: bundletest.UserAccess(t, 1, true)}}
	post := func(path, body string) (int, automationFlow, string) {
		t.Helper()
		w := httptest.NewRecorder()
		b.serveAutomations(w, httptest.NewRequest(http.MethodPost, "/admin/plugins/ai/automations"+path, strings.NewReader(body)))
		var flow automationFlow
		_ = json.Unmarshal(w.Body.Bytes(), &flow)
		return w.Code, flow, w.Body.String()
	}

	const incomplete = `"graph":{"nodes":[{"id":"start","type":"trigger.schedule","x":0,"y":0,"params":{"mode":"daily"}}],"connections":[]}`
	status, draft, body := post("/save", `{"name":"Idee","enabled":false,`+incomplete+`}`)
	if status != http.StatusOK || draft.ID == 0 || draft.Issue == "" || draft.Enabled || draft.NextRunAt != nil {
		t.Fatalf("draft not saved: %d %s", status, body)
	}
	id := strconv.FormatInt(draft.ID, 10)

	// No trigger and no nodes at all.
	if status, flow, body := post("/save", `{"name":"Leer","enabled":false,"graph":{"nodes":[],"connections":[]}}`); status != http.StatusOK || flow.Issue == "" {
		t.Fatalf("empty draft not saved: %d %s", status, body)
	}
	if status, _, body := post("/save", `{"id":`+id+`,"name":"Idee","enabled":true,`+incomplete+`}`); status != http.StatusUnprocessableEntity {
		t.Fatalf("incomplete flow saved as active: %d %s", status, body)
	}
	if status, _, body := post("/"+id+"/enable", `{"enabled":true}`); status != http.StatusUnprocessableEntity {
		t.Fatalf("draft enabled: %d %s", status, body)
	}
	if status, _, body := post("/"+id+"/run", ``); status != http.StatusOK || !strings.Contains(body, `"error"`) {
		t.Fatalf("draft ran: %d %s", status, body)
	}
	if status, _, _ := post("/save", `{"name":"x","enabled":false,"graph":{"nodes":[{"id":"a","type":"update_password"}]}}`); status != http.StatusBadRequest {
		t.Fatalf("protected node accepted in a draft: %d", status)
	}

	complete := strings.Replace(incomplete, `"mode":"daily"`, `"mode":"daily","time":"08:00"`, 1)
	status, flow, body := post("/save", `{"id":`+id+`,"name":"Idee","enabled":true,`+complete+`}`)
	if status != http.StatusOK || flow.Issue != "" || !flow.Enabled || flow.NextRunAt == nil {
		t.Fatalf("completed flow not active: %d %s", status, body)
	}
}

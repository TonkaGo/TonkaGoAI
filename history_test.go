package tonkagoai

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
	"github.com/TonkaGo/TonkaGoAI/migrations"
	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/bundle/bundletest"
)

type historyHost struct{ draftHost }

func (h historyHost) GetDocument(_ context.Context, a bundle.Access, id int64) (*bundle.Document, error) {
	if id != 8 || a.UserID() != h.access.UserID() {
		return nil, bundle.ErrForbidden
	}
	return &bundle.Document{ID: id}, nil
}

func TestHistoryPrivacy(t *testing.T) {
	db := bundletest.DB(t, "ai", migrations.FS)
	ctx := t.Context()
	h := &historyHost{draftHost{db: db}}
	b := &aiBundle{}
	b.BindHost(h)
	call := func(uid int64, method, path, body string, want int, expected, hidden string) {
		t.Helper()
		h.access = bundletest.UserAccess(t, uid, uid == 3, permissions.Content)
		if uid == 4 {
			h.access = bundletest.UserAccess(t, uid, false, permissions.Images)
		}
		w := httptest.NewRecorder()
		b.serveAdmin(w, httptest.NewRequest(method, "/admin/plugins/ai/"+path, strings.NewReader(body)))
		text := w.Body.String()
		if w.Code != want || !strings.Contains(text, expected) || (hidden != "" && strings.Contains(text, hidden)) {
			t.Fatalf("%d %s: %d: %.240s", uid, path, w.Code, text)
		}
	}
	const manage = "usage/history"
	const page = "actions/build-page/history?id=8"
	const settings = "usage/settings"
	call(1, "GET", "usage", "", 200, "history-items", "")
	b.logPanel(ctx, panelLogEntry{Panel: panelContent, DocumentID: 8, UserID: 1, Prompt: "private-one", Answer: "one"})
	b.logPanel(ctx, panelLogEntry{Panel: panelContent, DocumentID: 8, UserID: 2, Prompt: "private-two", Answer: "two"})
	b.logPanel(ctx, panelLogEntry{Panel: panelTheme, DocumentID: 8, UserID: 1, Prompt: "restricted-theme", Answer: "secret"})
	b.logPanel(ctx, panelLogEntry{Panel: panelContent, DocumentID: 9, UserID: 1, Prompt: "restricted-document", Answer: "secret"})
	var id int64
	if err := db.QueryRow(ctx, `SELECT id FROM ai_panel_log WHERE prompt='private-one'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	share := fmt.Sprintf(`{"id":%d,"shared":true}`, id)
	call(1, "GET", page, "", 200, "private-one", "private-two")
	call(3, "GET", page, "", 200, "messages", "private-one")
	call(1, "GET", manage, "", 200, "private-one", "restricted-")
	call(4, "GET", page, "", 403, "", "private-one")
	call(2, "PUT", manage, share, 404, "", "private-one")
	call(3, "PUT", manage, share, 404, "", "private-one")
	call(1, "PUT", manage, share, 200, `"shared":true`, "")
	call(2, "GET", page, "", 200, "private-one", "restricted-")
	call(2, "GET", manage, "", 200, "private-two", "private-one")
	call(1, "PUT", manage, strings.Replace(share, "true", "false", 1), 200, `"shared":false`, "")
	call(2, "GET", page, "", 200, "private-two", "private-one")
	call(1, "PUT", settings, `{"history_days":1}`, 403, "", "")
	call(3, "PUT", settings, `{"history_days":-1}`, 400, "", "")
	call(3, "PUT", settings, `{"history_days":30,"code_admin_only":false}`, 400, "", "")
	if _, err := db.Exec(ctx, `UPDATE ai_panel_log SET created_at=now()-interval '31 days' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	clean := b.CronJobs()[0].Run
	if err := clean(ctx); err != nil {
		t.Fatal(err)
	}
	call(1, "GET", page, "", 200, "private-one", "")
	call(3, "PUT", settings, `{"history_days":30}`, 200, "Retention saved", "")
	call(1, "GET", page, "", 200, "messages", "private-one")
	call(1, "PUT", manage, share, 404, "", "")
	if err := clean(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM ai_panel_log`).Scan(&n); err != nil || n != 3 {
		t.Fatal(n, err)
	}
	call(2, "GET", page, "", 200, "private-two", "")
}

func TestHistoryCapPerAuthor(t *testing.T) {
	db := bundletest.DB(t, "ai", migrations.FS)
	ctx := t.Context()
	b := &aiBundle{}
	b.BindHost(&historyHost{draftHost{db: db}})
	b.logPanel(ctx, panelLogEntry{Panel: panelContent, DocumentID: 8, UserID: 2, Prompt: "protected"})
	if _, err := db.Exec(ctx, `INSERT INTO ai_panel_log(panel,document_id,user_id,prompt)
 SELECT 'content',8,1,'old' FROM generate_series(1,$1::integer)`, panelLogKeep); err != nil {
		t.Fatal(err)
	}
	b.logPanel(ctx, panelLogEntry{Panel: panelContent, DocumentID: 8, UserID: 1, Prompt: "latest"})
	var one, two int
	if err := db.QueryRow(ctx, `SELECT count(*) FILTER(WHERE user_id=1),count(*) FILTER(WHERE user_id=2) FROM ai_panel_log`).Scan(&one, &two); err != nil || one != panelLogKeep || two != 1 {
		t.Fatal(one, two, err)
	}
	rows, err := b.panelRows(ctx, panelContent, 8, 1)
	if err != nil || len(rows) != panelLogShow || rows[len(rows)-1].Prompt != "latest" {
		t.Fatal(len(rows), err)
	}
}

package tonkagoai

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
	"github.com/TonkaGo/TonkaGoCore/bundle"
)

// Apply the same cutoff on reads and writes even between scheduled runs.
// No age limit until an administrator chooses one.
const historyFresh = `created_at >= COALESCE((
 SELECT CASE WHEN value::int BETWEEN 1 AND 3650 THEN now()-make_interval(days=>value::int) END
 FROM ai_settings WHERE key='history_days'
), '-infinity'::timestamptz)`

func (b *aiBundle) CronJobs() []bundle.CronJob {
	return []bundle.CronJob{{Name: "history-cleanup", Every: time.Hour, Run: b.cleanupHistory}}
}

func (b *aiBundle) cleanupHistory(ctx context.Context) error {
	_, err := b.host.DB().Exec(ctx, `DELETE FROM ai_panel_log WHERE NOT (`+historyFresh+`)`)
	return err
}

type historyItem struct {
	ID       int64     `json:"id"`
	Document int64     `json:"document"`
	Panel    string    `json:"panel"`
	Prompt   string    `json:"prompt"`
	Answer   string    `json:"answer"`
	Shared   bool      `json:"shared"`
	At       time.Time `json:"at"`
}

// Reapply the same mode, site and document checks as the editor.
func (b *aiBundle) historyAllowed(ctx context.Context, a bundle.Access, panel string, id int64) bool {
	right := permissions.Content
	switch panel {
	case panelContent:
	case panelTheme:
		right = permissions.Code
		if !a.IsAdmin() && b.codeAdminOnly(ctx) {
			return false
		}
	default:
		return false
	}
	if !permissions.Has(a, right) {
		return false
	}
	_, err := b.loadDocument(ctx, a.ForSitePermission(right, permissions.Manage), id)
	return err == nil
}

func (b *aiBundle) manageHistory(w http.ResponseWriter, r *http.Request, a bundle.Access) {
	w.Header().Set("Cache-Control", "private, no-store")
	t := bundle.Translator(r)
	ctx := r.Context()
	uid := a.UserID()
	if uid <= 0 {
		writeActionError(w, 403, t("Access denied."))
		return
	}
	switch r.Method {
	case http.MethodGet:
		before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
		const size = 20
		rows, err := b.db.Query(ctx, `SELECT id,document_id,panel,prompt,answer,shared,created_at
 FROM ai_panel_log WHERE user_id=$1 AND NOT failed AND prompt<>'' AND ($2::bigint=0 OR id<$2)
 AND `+historyFresh+` ORDER BY id DESC LIMIT $3`, uid, before, size+1)
		if err != nil {
			actionError(w, r, err)
			return
		}
		defer rows.Close()
		var batch []historyItem
		for rows.Next() {
			var item historyItem
			if err := rows.Scan(&item.ID, &item.Document, &item.Panel, &item.Prompt, &item.Answer, &item.Shared, &item.At); err != nil {
				actionError(w, r, err)
				return
			}
			batch = append(batch, item)
		}
		if err := rows.Err(); err != nil {
			actionError(w, r, err)
			return
		}
		var next int64
		if len(batch) > size {
			batch = batch[:size]
			next = batch[size-1].ID
		}
		items := []historyItem{}
		type scope struct {
			panel string
			doc   int64
		}
		allowed := map[scope]bool{}
		for _, item := range batch {
			key := scope{item.Panel, item.Document}
			if _, ok := allowed[key]; !ok {
				allowed[key] = b.historyAllowed(ctx, a, item.Panel, item.Document)
			}
			if allowed[key] {
				items = append(items, item)
			}
		}
		writeJSON(w, 200, map[string]any{"items": items, "next": next})
	case http.MethodPut:
		var body struct {
			ID     int64 `json:"id"`
			Shared *bool `json:"shared"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil || body.ID <= 0 || body.Shared == nil {
			writeActionError(w, 400, t("Invalid request."))
			return
		}
		var doc int64
		var panel string
		err := b.db.QueryRow(ctx, `SELECT document_id,panel FROM ai_panel_log WHERE id=$1 AND user_id=$2 AND NOT failed AND prompt<>'' AND `+historyFresh, body.ID, uid).Scan(&doc, &panel)
		if err != nil || !b.historyAllowed(ctx, a, panel, doc) {
			writeActionError(w, 404, t("Not found."))
			return
		}
		tag, err := b.db.Exec(ctx, `UPDATE ai_panel_log SET shared=$1 WHERE id=$2 AND user_id=$3 AND document_id=$4 AND panel=$5 AND `+historyFresh, *body.Shared, body.ID, uid, doc, panel)
		if err != nil {
			actionError(w, r, err)
			return
		}
		if tag.RowsAffected() != 1 {
			writeActionError(w, 404, t("Not found."))
			return
		}
		writeJSON(w, 200, map[string]bool{"shared": *body.Shared})
	default:
		writeActionError(w, 405, t("Method not allowed."))
	}
}

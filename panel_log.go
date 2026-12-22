package tonkagoai

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/TonkaGo/TonkaGoCore/bundle"
)

// History of the AI assistant in the page editor (table ai_panel_log).
// The bundle writes it itself after every request, so the log shows what
// really happened and not what a browser reports.

const (
	panelContent = "content"
	panelTheme   = "theme"
	// panelLogKeep is the number of entries kept per author, page and panel,
	// panelLogShow how many of them the studio shows.
	panelLogKeep = 500
	panelLogShow = 100
)

var panelRunPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

type panelLogEntry struct {
	Panel      string
	DocumentID int64
	UserID     int64
	Run        string
	Prompt     string
	Answer     string
	Failed     bool
	ProposalID string
}

// logPanel stores one exchange. The request is done at this point, so a
// failing log is reported but does not fail the answer.
func (b *aiBundle) logPanel(ctx context.Context, entry panelLogEntry) {
	if b.host == nil || entry.UserID <= 0 {
		return
	}
	if !panelRunPattern.MatchString(entry.Run) {
		entry.Run = ""
	}
	db := b.host.DB()
	// The browser may be gone after a long request; the change is not.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := db.Exec(ctx, `INSERT INTO ai_panel_log (panel, document_id, user_id, run, prompt, answer, failed, proposal_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		entry.Panel, entry.DocumentID, entry.UserID, entry.Run, entry.Prompt, entry.Answer, entry.Failed, entry.ProposalID); err != nil {
		slog.ErrorContext(ctx, "ai assistant history not written", "document", entry.DocumentID, "error", err)
		return
	}
	if _, err := db.Exec(ctx, `DELETE FROM ai_panel_log WHERE document_id = $1 AND panel = $2 AND user_id = $4 AND id <= (
		SELECT id FROM ai_panel_log WHERE document_id = $1 AND panel = $2 AND user_id = $4 ORDER BY id DESC OFFSET $3 LIMIT 1)`,
		entry.DocumentID, entry.Panel, panelLogKeep, entry.UserID); err != nil {
		slog.WarnContext(ctx, "ai assistant history not trimmed", "document", entry.DocumentID, "error", err)
	}
}

// panelMessage is one line of the history in the shape of the studio
// panel (DocumentPanelHistory).
type panelMessage struct {
	Role     string             `json:"role"`
	Text     string             `json:"text"`
	User     string             `json:"user,omitempty"`
	At       time.Time          `json:"at"`
	Proposal *themeProposalView `json:"proposal,omitempty"`
}

type panelRow struct {
	panelLogEntry
	At time.Time
}

// panelMessages turns log rows (oldest first) into chat lines; the
// request of a run shows once, also when it went to several areas.
func panelMessages(rows []panelRow, name func(int64) string, proposal func(string) *themeProposalView) []panelMessage {
	out := make([]panelMessage, 0, len(rows)*2)
	run := ""
	var author int64
	for _, row := range rows {
		if row.Prompt != "" && (row.Run == "" || row.Run != run || row.UserID != author) {
			out = append(out, panelMessage{Role: "user", Text: row.Prompt, User: name(row.UserID), At: row.At})
		}
		run, author = row.Run, row.UserID
		if row.Answer == "" {
			continue
		}
		message := panelMessage{Role: "assistant", Text: row.Answer, At: row.At}
		if row.Failed {
			message.Role = "error"
		}
		if row.Prompt == "" {
			message.User = name(row.UserID) // a decision (apply, undo, discard)
		}
		if row.ProposalID != "" {
			message.Proposal = proposal(row.ProposalID)
		}
		out = append(out, message)
	}
	return out
}

// panelHistory handles GET /actions/{build-page,theme-dev}/history?id=.
func (b *aiBundle) panelHistory(w http.ResponseWriter, r *http.Request, panel string) {
	if r.Method != http.MethodGet {
		writeActionError(w, http.StatusMethodNotAllowed, bundle.Translator(r)("Only GET is allowed."))
		return
	}
	id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	access, err := b.requestAccess(r)
	if err != nil || access.UserID() <= 0 {
		writeActionError(w, http.StatusForbidden, bundle.Translator(r)("Access denied."))
		return
	}
	ctx := r.Context()
	w.Header().Set("Cache-Control", "private, no-store")
	if _, err := b.loadDocument(ctx, access, id); err != nil {
		writeActionError(w, http.StatusNotFound, bundle.Translator(r)("Not found."))
		return
	}
	rows, err := b.panelRows(ctx, panel, id, access.UserID())
	if err != nil {
		actionError(w, r, err)
		return
	}
	for i := range rows {
		if rows[i].Failed {
			rows[i].Answer = bundle.Translator(r)(operationFailed)
		}
	}
	names := b.userNames(ctx)
	writeJSON(w, http.StatusOK, map[string]any{"messages": panelMessages(rows,
		func(user int64) string { return names[user] },
		func(proposalID string) *themeProposalView {
			// Only the author may decide on a proposal, so only the author
			// gets its card back.
			stored, err := b.loadThemeProposal(ctx, proposalID, access.UserID())
			if err != nil {
				return nil
			}
			view := themeView(stored)
			return &view
		})})
}

func (b *aiBundle) panelRows(ctx context.Context, panel string, documentID, userID int64) ([]panelRow, error) {
	result, err := b.host.DB().Query(ctx, `SELECT user_id, run, prompt, answer, failed, proposal_id, created_at FROM (
		SELECT * FROM ai_panel_log WHERE document_id = $1 AND panel = $2 AND (user_id = $4 OR shared) AND `+historyFresh+` ORDER BY id DESC LIMIT $3) latest ORDER BY id`,
		documentID, panel, panelLogShow, userID)
	if err != nil {
		return nil, err
	}
	defer result.Close()
	var rows []panelRow
	for result.Next() {
		var row panelRow
		if err := result.Scan(&row.UserID, &row.Run, &row.Prompt, &row.Answer, &row.Failed, &row.ProposalID, &row.At); err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, result.Err()
}

// userNames maps user ids to display names (empty without a directory).
func (b *aiBundle) userNames(ctx context.Context) map[int64]string {
	names := map[int64]string{}
	directory, ok := b.host.(bundle.DirectoryHost)
	if !ok {
		return names
	}
	users, _, err := directory.Directory(ctx, b.host.SystemAccess("ai assistant history: user names"))
	if err != nil {
		return names
	}
	for _, user := range users {
		names[user.ID] = user.DisplayName
		if user.DisplayName == "" {
			names[user.ID] = user.Username
		}
	}
	return names
}

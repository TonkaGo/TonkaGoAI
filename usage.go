package tonkagoai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/TonkaGo/TonkaGoCore/i18n"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/TonkaGo/TonkaGoAI/internal/quota"
	"github.com/TonkaGo/TonkaGoAI/internal/textutil"
	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/jackc/pgx/v5"
)

// Usage accounting and limits (page KI → Verbrauch & Limits).
//
// Every successful provider call of a studio user (or of a flow in the
// name of its owner) is stored in ai_usage with user, feature, provider,
// model and tokens. Limits cap requests, tokens and images per hour,
// day, week or month (calendar periods in server time), for everyone,
// a role or one person, for all AI functions or one of them.
//
// Precedence per (function, period): a limit of the person replaces the
// role limits, role limits replace the limit for everyone; across
// several roles the most generous value wins. 0 means unlimited. Admins
// are exempt. Only admins edit limits and the code lock.

// --- meter ---------------------------------------------------------------

// usageMeter implements provider.Meter for one user and feature.
type usageMeter struct {
	b       *aiBundle
	access  bundle.Access
	userID  int64
	feature string

	once  sync.Once
	roles []int64
}

// withMeter attaches the usage meter of a user to ctx (no-op without a
// database or for system access).
func (b *aiBundle) withMeter(ctx context.Context, access bundle.Access, feature string) context.Context {
	if b.db == nil || !access.Valid() || access.IsSystem() || access.UserID() <= 0 {
		return ctx
	}
	return provider.WithMeter(ctx, &usageMeter{b: b, access: access, userID: access.UserID(), feature: feature})
}

func (m *usageMeter) roleIDs(ctx context.Context) []int64 {
	m.once.Do(func() {
		if directory, ok := m.b.host.(bundle.DirectoryHost); ok {
			ids, err := directory.UserRoleIDs(ctx, m.access, m.userID)
			if err != nil {
				slog.WarnContext(ctx, "ai usage: role lookup failed", "user", m.userID, "error", err)
			}
			m.roles = ids
		}
	})
	return m.roles
}

// Reserve refuses the call when an effective limit is reached and books
// the expected usage otherwise. Check and booking run in one transaction
// under a lock per user: parallel calls cannot pass the same limit. A
// failing lookup lets the call pass (logged): limits guard cost, a
// database hiccup must not stop the editors.
func (m *usageMeter) Reserve(ctx context.Context, config provider.Config, model string, expected provider.Usage) (result provider.Reservation, failure error) {
	if h, ok := m.b.host.(bundle.ActionHost); ok {
		if err := h.BeforeAction(ctx, m.access, "ai.request", map[string]any{"feature": m.feature}); err != nil {
			return nil, &provider.LimitError{Message: "Request blocked by policy."}
		}
	}
	defer func() {
		if result != nil {
			m.emit(ctx, "request.started")
		} else if errors.Is(failure, provider.ErrLimitReached) {
			m.emit(ctx, "quota.exceeded")
		}
	}()
	call := &usageCall{meter: m, provider: textutil.TruncateRunes(config.Name, 80), model: textutil.TruncateRunes(model, 120)}
	if m.access.IsAdmin() {
		return call, nil
	}
	limits, err := m.b.limitsFor(ctx, m.userID, m.roleIDs(ctx), m.feature)
	if err != nil {
		slog.WarnContext(ctx, "ai usage: limit lookup failed", "user", m.userID, "error", err)
		return call, nil
	}
	if len(limits) == 0 {
		return call, nil
	}
	id, err := m.book(ctx, call, limits, expected)
	if err != nil {
		if errors.Is(err, provider.ErrLimitReached) {
			return nil, err
		}
		slog.WarnContext(ctx, "ai usage: reservation failed", "user", m.userID, "error", err)
		return call, nil
	}
	call.id = id
	return call, nil
}

func (m *usageMeter) book(ctx context.Context, call *usageCall, limits []quota.Limit, expected provider.Usage) (int64, error) {
	tx, err := m.b.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('ai_usage', $1))`, m.userID); err != nil {
		return 0, err
	}
	for _, limit := range limits {
		used, err := usageIn(ctx, tx, m.userID, limit.Feature, limit.Period)
		if err != nil {
			return 0, err
		}
		if message := quota.Exceeded(limit, used, expected.Images > 0); message != "" {
			return 0, &provider.LimitError{Message: message}
		}
	}
	var id int64
	if err := tx.QueryRow(ctx, insertUsage+` RETURNING id`, m.userID, m.feature, call.provider, call.model,
		expected.InputTokens, expected.OutputTokens, expected.Images, true).Scan(&id); err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

const insertUsage = `INSERT INTO ai_usage (user_id, feature, provider, model, input_tokens, output_tokens, images, estimated)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`

// usageCall is the booking of one provider call (id 0: nothing booked,
// the user has no limit).
type usageCall struct {
	meter           *usageMeter
	id              int64
	provider, model string
}

func (m *usageMeter) emit(ctx context.Context, action string) {
	h, ok := m.b.host.(bundle.ActionHost)
	if !ok {
		return
	}
	if err := h.EmitAction(ctx, m.access, "ai."+action, map[string]any{"feature": m.feature}); err != nil {
		slog.WarnContext(ctx, "AI lifecycle event unavailable", "action", action)
	}
}

// Settle stores the real usage.
func (c *usageCall) Settle(ctx context.Context, usage provider.Usage) {
	ctx = context.WithoutCancel(ctx)
	c.meter.emit(ctx, "request.completed")
	m := c.meter
	var err error
	if c.id > 0 {
		_, err = m.b.db.Exec(ctx, `UPDATE ai_usage SET input_tokens=$2, output_tokens=$3, images=$4, estimated=$5 WHERE id=$1`,
			c.id, usage.InputTokens, usage.OutputTokens, usage.Images, usage.Estimated)
	} else {
		_, err = m.b.db.Exec(ctx, insertUsage, m.userID, m.feature, c.provider, c.model,
			usage.InputTokens, usage.OutputTokens, usage.Images, usage.Estimated)
	}
	if err != nil {
		slog.WarnContext(ctx, "ai usage: record failed", "user", m.userID, "error", err)
	}
	if rand.IntN(500) == 0 {
		_, _ = m.b.db.Exec(ctx, `DELETE FROM ai_usage WHERE created_at < now() - interval '400 days'`)
	}
}

// Release takes the booking back.
func (c *usageCall) Release(ctx context.Context) {
	c.meter.emit(ctx, "request.failed")
	if c.id == 0 {
		return
	}
	if _, err := c.meter.b.db.Exec(context.WithoutCancel(ctx), `DELETE FROM ai_usage WHERE id=$1`, c.id); err != nil {
		slog.WarnContext(ctx, "ai usage: release failed", "user", c.meter.userID, "error", err)
	}
}

// limitsFor loads the limits that apply to a user and feature and
// reduces them to the effective ones.
func (b *aiBundle) limitsFor(ctx context.Context, userID int64, roleIDs []int64, feature string) ([]quota.Limit, error) {
	if roleIDs == nil {
		roleIDs = []int64{}
	}
	rows, err := b.db.Query(ctx, `SELECT id, scope, subject_id, feature, period, max_requests, max_tokens, max_images
		FROM ai_limits
		WHERE (feature = '' OR feature = $1)
		  AND (scope = 'all' OR (scope = 'user' AND subject_id = $2) OR (scope = 'role' AND subject_id = ANY($3)))`,
		feature, userID, roleIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []quota.Limit
	for rows.Next() {
		var l quota.Limit
		if err := rows.Scan(&l.ID, &l.Scope, &l.SubjectID, &l.Feature, &l.Period, &l.MaxRequests, &l.MaxTokens, &l.MaxImages); err != nil {
			return nil, err
		}
		list = append(list, l)
	}
	return quota.EffectiveLimits(list), rows.Err()
}

// usageIn sums the usage of a user in the current calendar period
// (feature "" = all functions).
func (b *aiBundle) usageIn(ctx context.Context, userID int64, feature, period string) (quota.Totals, error) {
	return usageIn(ctx, b.db, userID, feature, period)
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func usageIn(ctx context.Context, db rowQuerier, userID int64, feature, period string) (quota.Totals, error) {
	var t quota.Totals
	err := db.QueryRow(ctx, `SELECT count(*), COALESCE(sum(input_tokens + output_tokens), 0), COALESCE(sum(images), 0),
			date_trunc($3, now()) + ('1 ' || $3)::interval
		FROM ai_usage
		WHERE user_id = $1 AND ($2 = '' OR feature = $2) AND created_at >= date_trunc($3, now())`,
		userID, feature, period).Scan(&t.Requests, &t.Tokens, &t.Images, &t.ResetsAt)
	return t, err
}

// --- settings ------------------------------------------------------------

const settingCodeAdminOnly = "code_admin_only"

// codeAdminOnly reports the code lock (default on; a lookup failure
// keeps it on).
func (b *aiBundle) codeAdminOnly(ctx context.Context) bool {
	if b.db == nil {
		return true
	}
	var value string
	if err := b.db.QueryRow(ctx, `SELECT value FROM ai_settings WHERE key = $1`, settingCodeAdminOnly).Scan(&value); err != nil {
		return true
	}
	return value != "false"
}

// --- API -----------------------------------------------------------------

// serveUsage handles /usage/api (GET: own usage; admins also all users,
// limits and settings), /usage/limits and /usage/settings (PUT, admin).
func (b *aiBundle) serveUsage(w http.ResponseWriter, r *http.Request) {
	access, err := b.requestAccess(r)
	if err != nil || b.db == nil {
		writeActionError(w, http.StatusServiceUnavailable, bundle.Translator(r)("Usage unavailable."))
		return
	}
	switch r.URL.Path {
	case "/admin/plugins/ai/usage/api":
		if r.Method != http.MethodGet {
			writeActionError(w, http.StatusMethodNotAllowed, bundle.Translator(r)("Only GET is allowed."))
			return
		}
		b.usageOverview(w, r, access)
	case "/admin/plugins/ai/usage/history":
		b.manageHistory(w, r, access)
	case "/admin/plugins/ai/usage/limits":
		b.saveLimits(w, r, access)
	case "/admin/plugins/ai/usage/settings":
		b.saveUsageSettings(w, r, access)
	default:
		http.NotFound(w, r)
	}
}

type periodUsage struct {
	Period string `json:"period"`
	Label  string `json:"label"`
	quota.Totals
}

type limitStatus struct {
	quota.Limit
	Label string       `json:"label"`
	Used  quota.Totals `json:"used"`
}

type userUsage struct {
	UserID    int64            `json:"user_id"`
	Name      string           `json:"name"`
	Requests  int64            `json:"requests"`
	Tokens    int64            `json:"tokens"`
	Images    int64            `json:"images"`
	ByFeature map[string]int64 `json:"by_feature"`
}

func (b *aiBundle) usageOverview(w http.ResponseWriter, r *http.Request, access bundle.Access) {
	ctx := r.Context()
	userID := access.UserID()
	translate := bundle.Translator(r)
	out := map[string]any{
		"admin":          access.IsAdmin(),
		"periods":        quota.Periods,
		"period_labels":  translated(translate, quota.PeriodLabels),
		"features":       quota.Features,
		"feature_labels": translated(translate, quota.FeatureLabels),
	}
	var mine []periodUsage
	for _, period := range quota.Periods {
		used, err := b.usageIn(ctx, userID, "", period)
		if err != nil {
			writeActionError(w, http.StatusInternalServerError, bundle.Translator(r)("Could not read usage."))
			return
		}
		mine = append(mine, periodUsage{Period: period, Label: translate(quota.PeriodLabels[period]), Totals: used})
	}
	out["mine"] = mine
	var roleIDs []int64
	if directory, ok := b.host.(bundle.DirectoryHost); ok {
		roleIDs, _ = directory.UserRoleIDs(ctx, access, userID)
	}
	var statuses []limitStatus
	if !access.IsAdmin() {
		seen := map[string]bool{}
		for _, feature := range append([]string{""}, quota.Features...) {
			limits, err := b.limitsFor(ctx, userID, roleIDs, feature)
			if err != nil {
				continue
			}
			for _, limit := range limits {
				key := limit.Feature + "/" + limit.Period
				if seen[key] {
					continue
				}
				seen[key] = true
				used, _ := b.usageIn(ctx, userID, limit.Feature, limit.Period)
				statuses = append(statuses, limitStatus{Limit: limit, Label: i18n.Format(translate("{feature} per {period}"), map[string]any{"feature": translate(quota.FeatureLabels[limit.Feature]), "period": translate(quota.PeriodLabels[limit.Period])}), Used: used})
			}
		}
	}
	out["my_limits"] = statuses
	if access.IsAdmin() {
		directory, ok := b.host.(bundle.DirectoryHost)
		names := map[int64]string{}
		if ok {
			users, roles, err := directory.Directory(ctx, access)
			if err == nil {
				type entry struct {
					ID   int64  `json:"id"`
					Name string `json:"name"`
				}
				var userList, roleList []entry
				for _, u := range users {
					name := u.DisplayName
					if name == "" {
						name = u.Username
					}
					names[u.ID] = name
					userList = append(userList, entry{u.ID, name})
				}
				for _, role := range roles {
					roleList = append(roleList, entry{role.ID, role.Name})
				}
				out["users"] = userList
				out["roles"] = roleList
			}
		}
		all, err := b.monthUsageByUser(ctx, names)
		if err != nil {
			writeActionError(w, http.StatusInternalServerError, bundle.Translator(r)("Could not read usage."))
			return
		}
		for i := range all {
			if names[all[i].UserID] == "" {
				all[i].Name = localize(translate, all[i].Name)
			}
		}
		out["month"] = all
		limits, err := b.allLimits(ctx)
		if err != nil {
			writeActionError(w, http.StatusInternalServerError, bundle.Translator(r)("Could not read limits."))
			return
		}
		out["limits"] = limits
		out["code_admin_only"] = b.codeAdminOnly(ctx)
		var days int
		if err := b.db.QueryRow(ctx, `SELECT value::int FROM ai_settings WHERE key='history_days'`).Scan(&days); err == nil {
			out["history_days"] = days
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// translated returns the labels in the language of the reader.
func translated(translate func(string) string, labels map[string]string) map[string]string {
	out := make(map[string]string, len(labels))
	for key, label := range labels {
		out[key] = translate(label)
	}
	return out
}

func (b *aiBundle) monthUsageByUser(ctx context.Context, names map[int64]string) ([]userUsage, error) {
	rows, err := b.db.Query(ctx, `SELECT user_id, feature, count(*), COALESCE(sum(input_tokens + output_tokens), 0), COALESCE(sum(images), 0)
		FROM ai_usage WHERE created_at >= date_trunc('month', now())
		GROUP BY user_id, feature ORDER BY user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byUser := map[int64]*userUsage{}
	var order []int64
	for rows.Next() {
		var userID, requests, tokens, images int64
		var feature string
		if err := rows.Scan(&userID, &feature, &requests, &tokens, &images); err != nil {
			return nil, err
		}
		u, ok := byUser[userID]
		if !ok {
			name := names[userID]
			if name == "" {
				name = "User #" + strconv.FormatInt(userID, 10)
			}
			u = &userUsage{UserID: userID, Name: name, ByFeature: map[string]int64{}}
			byUser[userID] = u
			order = append(order, userID)
		}
		u.Requests += requests
		u.Tokens += tokens
		u.Images += images
		u.ByFeature[feature] += tokens
	}
	out := make([]userUsage, 0, len(order))
	for _, id := range order {
		out = append(out, *byUser[id])
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Tokens > out[j].Tokens })
	return out, rows.Err()
}

func (b *aiBundle) allLimits(ctx context.Context) ([]quota.Limit, error) {
	rows, err := b.db.Query(ctx, `SELECT id, scope, subject_id, feature, period, max_requests, max_tokens, max_images
		FROM ai_limits ORDER BY CASE scope WHEN 'all' THEN 0 WHEN 'role' THEN 1 ELSE 2 END, subject_id, feature, period`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []quota.Limit{}
	for rows.Next() {
		var l quota.Limit
		if err := rows.Scan(&l.ID, &l.Scope, &l.SubjectID, &l.Feature, &l.Period, &l.MaxRequests, &l.MaxTokens, &l.MaxImages); err != nil {
			return nil, err
		}
		list = append(list, l)
	}
	return list, rows.Err()
}

// saveLimits replaces all limits (admin only, at most 500 rows).
func (b *aiBundle) saveLimits(w http.ResponseWriter, r *http.Request, access bundle.Access) {
	if r.Method != http.MethodPut {
		writeActionError(w, http.StatusMethodNotAllowed, bundle.Translator(r)("Only PUT is allowed."))
		return
	}
	if !access.IsAdmin() {
		writeActionError(w, http.StatusForbidden, bundle.Translator(r)("Only admins can set AI limits."))
		return
	}
	var body struct {
		Limits []quota.Limit `json:"limits"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
		writeActionError(w, http.StatusBadRequest, bundle.Translator(r)("Invalid request."))
		return
	}
	if len(body.Limits) > 500 {
		writeActionError(w, http.StatusBadRequest, bundle.Translator(r)("Maximum of 500 limits."))
		return
	}
	seen := map[string]bool{}
	for i, limit := range body.Limits {
		limit.Feature = strings.TrimSpace(limit.Feature)
		body.Limits[i] = limit
		if err := limit.Validate(); err != nil {
			writeActionError(w, http.StatusBadRequest, i18n.Format(bundle.Translator(r)("Row {row}: {reason}."), map[string]any{"row": i + 1, "reason": localize(bundle.Translator(r), err.Error())}))
			return
		}
		key := fmt.Sprintf("%s/%d/%s/%s", limit.Scope, limit.SubjectID, limit.Feature, limit.Period)
		if seen[key] {
			writeActionError(w, http.StatusBadRequest, i18n.Format(bundle.Translator(r)("Row {row}: Duplicate limit for scope, function and period."), map[string]any{"row": i + 1}))
			return
		}
		seen[key] = true
	}
	ctx := r.Context()
	tx, err := b.db.Begin(ctx)
	if err != nil {
		writeActionError(w, http.StatusInternalServerError, bundle.Translator(r)("Could not save limits."))
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM ai_limits`); err != nil {
		writeActionError(w, http.StatusInternalServerError, bundle.Translator(r)("Could not save limits."))
		return
	}
	for _, l := range body.Limits {
		if _, err := tx.Exec(ctx, `INSERT INTO ai_limits (scope, subject_id, feature, period, max_requests, max_tokens, max_images)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`, l.Scope, l.SubjectID, l.Feature, l.Period, l.MaxRequests, l.MaxTokens, l.MaxImages); err != nil {
			writeActionError(w, http.StatusInternalServerError, bundle.Translator(r)("Could not save limits."))
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		writeActionError(w, http.StatusInternalServerError, bundle.Translator(r)("Could not save limits."))
		return
	}
	slog.InfoContext(ctx, "ai limits saved", "user", access.UserID(), "count", len(body.Limits))
	writeActionMessage(w, bundle.Translator(r)("Limits saved."))
}

// saveUsageSettings stores the code lock (admin only).
func (b *aiBundle) saveUsageSettings(w http.ResponseWriter, r *http.Request, access bundle.Access) {
	if r.Method != http.MethodPut {
		writeActionError(w, http.StatusMethodNotAllowed, bundle.Translator(r)("Only PUT is allowed."))
		return
	}
	if !access.IsAdmin() {
		writeActionError(w, http.StatusForbidden, bundle.Translator(r)("Access denied."))
		return
	}
	var body struct {
		CodeAdminOnly *bool `json:"code_admin_only"`
		HistoryDays   *int  `json:"history_days"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil || (body.CodeAdminOnly == nil) == (body.HistoryDays == nil) {
		writeActionError(w, http.StatusBadRequest, bundle.Translator(r)("Invalid request."))
		return
	}
	if body.HistoryDays != nil {
		days := *body.HistoryDays
		if days < 0 || days > 3650 {
			writeActionError(w, http.StatusBadRequest, bundle.Translator(r)("Invalid request."))
			return
		}
		tag, err := b.db.Exec(r.Context(), `UPDATE ai_settings SET value=$1,updated_at=now() WHERE key='history_days'`, strconv.Itoa(days))
		if err != nil || tag.RowsAffected() != 1 {
			writeActionError(w, http.StatusInternalServerError, bundle.Translator(r)("Could not save setting."))
			return
		}
		slog.InfoContext(r.Context(), "AI history retention changed", "user", access.UserID(), "keep_days", days)
		writeActionMessage(w, bundle.Translator(r)("Retention saved."))
		return
	}
	if _, err := b.db.Exec(r.Context(), `INSERT INTO ai_settings (key, value, updated_at) VALUES ($1, $2, now())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`,
		settingCodeAdminOnly, strconv.FormatBool(*body.CodeAdminOnly)); err != nil {
		writeActionError(w, http.StatusInternalServerError, bundle.Translator(r)("Could not save setting."))
		return
	}
	slog.InfoContext(r.Context(), "ai code lock changed", "user", access.UserID(), "admin_only", *body.CodeAdminOnly)
	if *body.CodeAdminOnly {
		writeActionMessage(w, bundle.Translator(r)("Code lock active: only admins can let the AI write code."))
	} else {
		writeActionMessage(w, bundle.Translator(r)("Code lock off: everyone with the permission “Write code with AI” is allowed."))
	}
}

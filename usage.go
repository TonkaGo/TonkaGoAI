package tonkagoai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/jackc/pgx/v5"
	"github.com/tonkago/tonkago/bundle"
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

var limitPeriods = []string{"hour", "day", "week", "month"}

var periodLabels = map[string]string{"hour": "Stunde", "day": "Tag", "week": "Woche", "month": "Monat"}

// usageFeatures are the accountable functions (usage.feature values).
var usageFeatures = []string{"translate", "content", "check", "automations", "images", "code", "providers"}

var featureLabels = map[string]string{
	"":            "alle KI-Funktionen",
	"translate":   "Übersetzen",
	"content":     "Inhalte schreiben",
	"check":       "Prüfen",
	"automations": "Automationen",
	"images":      "Bilder",
	"code":        "Code",
	"providers":   "Anbieter-Tests",
	"manage":      "Verwaltung",
	"other":       "Sonstiges",
}

// usageLimit is one row of ai_limits.
type usageLimit struct {
	ID          int64  `json:"id,omitempty"`
	Scope       string `json:"scope"` // all | role | user
	SubjectID   int64  `json:"subject_id"`
	Feature     string `json:"feature"` // "" = all functions
	Period      string `json:"period"`
	MaxRequests int64  `json:"max_requests"`
	MaxTokens   int64  `json:"max_tokens"`
	MaxImages   int64  `json:"max_images"`
}

func (l usageLimit) validate() error {
	switch l.Scope {
	case "all":
		if l.SubjectID != 0 {
			return fmt.Errorf("Limit für alle hat keine Person oder Rolle")
		}
	case "role", "user":
		if l.SubjectID <= 0 {
			return fmt.Errorf("Limit braucht eine Person oder Rolle")
		}
	default:
		return fmt.Errorf("ungültiger Geltungsbereich %q", l.Scope)
	}
	if _, ok := periodLabels[l.Period]; !ok {
		return fmt.Errorf("ungültiger Zeitraum %q", l.Period)
	}
	if l.Feature != "" && !contains(usageFeatures, l.Feature) {
		return fmt.Errorf("unbekannte Funktion %q", l.Feature)
	}
	if l.MaxRequests < 0 || l.MaxTokens < 0 || l.MaxImages < 0 {
		return fmt.Errorf("Limits dürfen nicht negativ sein")
	}
	if l.MaxRequests == 0 && l.MaxTokens == 0 && l.MaxImages == 0 && l.Scope == "all" {
		return fmt.Errorf("Limit für alle ohne Wert ist wirkungslos")
	}
	return nil
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// generous merges two limit values (0 = unlimited wins).
func generous(a, b int64) int64 {
	if a == 0 || b == 0 {
		return 0
	}
	if a > b {
		return a
	}
	return b
}

// effectiveLimits reduces the applicable rows to one limit per
// (feature, period): person before roles before everyone; several roles
// merge to the most generous values.
func effectiveLimits(rows []usageLimit) []usageLimit {
	type slot struct{ feature, period string }
	rank := map[string]int{"user": 3, "role": 2, "all": 1}
	best := map[slot]usageLimit{}
	for _, row := range rows {
		key := slot{row.Feature, row.Period}
		current, ok := best[key]
		switch {
		case !ok || rank[row.Scope] > rank[current.Scope]:
			best[key] = row
		case rank[row.Scope] == rank[current.Scope]:
			current.MaxRequests = generous(current.MaxRequests, row.MaxRequests)
			current.MaxTokens = generous(current.MaxTokens, row.MaxTokens)
			current.MaxImages = generous(current.MaxImages, row.MaxImages)
			best[key] = current
		}
	}
	out := make([]usageLimit, 0, len(best))
	for _, limit := range best {
		if limit.MaxRequests == 0 && limit.MaxTokens == 0 && limit.MaxImages == 0 {
			continue // a person or role explicitly without limit
		}
		out = append(out, limit)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Feature != out[j].Feature {
			return out[i].Feature < out[j].Feature
		}
		return periodIndex(out[i].Period) < periodIndex(out[j].Period)
	})
	return out
}

func periodIndex(period string) int {
	for i, p := range limitPeriods {
		if p == period {
			return i
		}
	}
	return len(limitPeriods)
}

// usageTotals is the usage of one user in one period.
type usageTotals struct {
	Requests int64     `json:"requests"`
	Tokens   int64     `json:"tokens"`
	Images   int64     `json:"images"`
	ResetsAt time.Time `json:"resets_at"`
}

// limitExceeded returns the refusal text when the usage reached the
// limit ("" = allowed). Images count only for image calls.
func limitExceeded(limit usageLimit, used usageTotals, image bool) string {
	what := ""
	switch {
	case limit.MaxRequests > 0 && used.Requests >= limit.MaxRequests:
		what = formatCount(limit.MaxRequests) + " Anfragen"
	case limit.MaxTokens > 0 && used.Tokens >= limit.MaxTokens:
		what = formatCount(limit.MaxTokens) + " Tokens"
	case image && limit.MaxImages > 0 && used.Images >= limit.MaxImages:
		what = formatCount(limit.MaxImages) + " Bilder"
	default:
		return ""
	}
	return fmt.Sprintf("KI-Limit erreicht: %s pro %s (%s). Wieder möglich ab %s.",
		what, periodLabels[limit.Period], featureLabels[limit.Feature], used.ResetsAt.Local().Format("02.01.2006 15:04"))
}

func formatCount(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "\u202f" + s[i:]
	}
	return s
}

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
func (m *usageMeter) Reserve(ctx context.Context, config provider.Config, model string, expected provider.Usage) (provider.Reservation, error) {
	call := &usageCall{meter: m, provider: truncateRunes(config.Name, 80), model: truncateRunes(model, 120)}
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

func (m *usageMeter) book(ctx context.Context, call *usageCall, limits []usageLimit, expected provider.Usage) (int64, error) {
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
		if message := limitExceeded(limit, used, expected.Images > 0); message != "" {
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

// Settle stores the real usage.
func (c *usageCall) Settle(ctx context.Context, usage provider.Usage) {
	ctx = context.WithoutCancel(ctx)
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
	if c.id == 0 {
		return
	}
	if _, err := c.meter.b.db.Exec(context.WithoutCancel(ctx), `DELETE FROM ai_usage WHERE id=$1`, c.id); err != nil {
		slog.WarnContext(ctx, "ai usage: release failed", "user", c.meter.userID, "error", err)
	}
}

// limitsFor loads the limits that apply to a user and feature and
// reduces them to the effective ones.
func (b *aiBundle) limitsFor(ctx context.Context, userID int64, roleIDs []int64, feature string) ([]usageLimit, error) {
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
	var list []usageLimit
	for rows.Next() {
		var l usageLimit
		if err := rows.Scan(&l.ID, &l.Scope, &l.SubjectID, &l.Feature, &l.Period, &l.MaxRequests, &l.MaxTokens, &l.MaxImages); err != nil {
			return nil, err
		}
		list = append(list, l)
	}
	return effectiveLimits(list), rows.Err()
}

// usageIn sums the usage of a user in the current calendar period
// (feature "" = all functions).
func (b *aiBundle) usageIn(ctx context.Context, userID int64, feature, period string) (usageTotals, error) {
	return usageIn(ctx, b.db, userID, feature, period)
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func usageIn(ctx context.Context, db rowQuerier, userID int64, feature, period string) (usageTotals, error) {
	var t usageTotals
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
		writeActionError(w, http.StatusServiceUnavailable, "Verbrauch nicht verfügbar.")
		return
	}
	switch r.URL.Path {
	case "/admin/plugins/ai/usage/api":
		if r.Method != http.MethodGet {
			writeActionError(w, http.StatusMethodNotAllowed, "Nur GET erlaubt.")
			return
		}
		b.usageOverview(w, r, access)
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
	usageTotals
}

type limitStatus struct {
	usageLimit
	Label string      `json:"label"`
	Used  usageTotals `json:"used"`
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
	out := map[string]any{
		"admin":          access.IsAdmin(),
		"periods":        limitPeriods,
		"period_labels":  periodLabels,
		"features":       usageFeatures,
		"feature_labels": featureLabels,
	}
	var mine []periodUsage
	for _, period := range limitPeriods {
		used, err := b.usageIn(ctx, userID, "", period)
		if err != nil {
			writeActionError(w, http.StatusInternalServerError, "Verbrauch nicht lesbar.")
			return
		}
		mine = append(mine, periodUsage{Period: period, Label: periodLabels[period], usageTotals: used})
	}
	out["mine"] = mine
	var roleIDs []int64
	if directory, ok := b.host.(bundle.DirectoryHost); ok {
		roleIDs, _ = directory.UserRoleIDs(ctx, access, userID)
	}
	var statuses []limitStatus
	if !access.IsAdmin() {
		seen := map[string]bool{}
		for _, feature := range append([]string{""}, usageFeatures...) {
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
				statuses = append(statuses, limitStatus{usageLimit: limit, Label: featureLabels[limit.Feature] + " pro " + periodLabels[limit.Period], Used: used})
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
			writeActionError(w, http.StatusInternalServerError, "Verbrauch nicht lesbar.")
			return
		}
		out["month"] = all
		limits, err := b.allLimits(ctx)
		if err != nil {
			writeActionError(w, http.StatusInternalServerError, "Limits nicht lesbar.")
			return
		}
		out["limits"] = limits
		out["code_admin_only"] = b.codeAdminOnly(ctx)
	}
	writeJSON(w, http.StatusOK, out)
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
				name = "Benutzer #" + strconv.FormatInt(userID, 10)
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

func (b *aiBundle) allLimits(ctx context.Context) ([]usageLimit, error) {
	rows, err := b.db.Query(ctx, `SELECT id, scope, subject_id, feature, period, max_requests, max_tokens, max_images
		FROM ai_limits ORDER BY CASE scope WHEN 'all' THEN 0 WHEN 'role' THEN 1 ELSE 2 END, subject_id, feature, period`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []usageLimit{}
	for rows.Next() {
		var l usageLimit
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
		writeActionError(w, http.StatusMethodNotAllowed, "Nur PUT erlaubt.")
		return
	}
	if !access.IsAdmin() {
		writeActionError(w, http.StatusForbidden, "Nur Admins setzen KI-Limits.")
		return
	}
	var body struct {
		Limits []usageLimit `json:"limits"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body); err != nil {
		writeActionError(w, http.StatusBadRequest, "Ungültige Anfrage.")
		return
	}
	if len(body.Limits) > 500 {
		writeActionError(w, http.StatusBadRequest, "Höchstens 500 Limits.")
		return
	}
	seen := map[string]bool{}
	for i, limit := range body.Limits {
		limit.Feature = strings.TrimSpace(limit.Feature)
		body.Limits[i] = limit
		if err := limit.validate(); err != nil {
			writeActionError(w, http.StatusBadRequest, "Zeile "+strconv.Itoa(i+1)+": "+err.Error()+".")
			return
		}
		key := fmt.Sprintf("%s/%d/%s/%s", limit.Scope, limit.SubjectID, limit.Feature, limit.Period)
		if seen[key] {
			writeActionError(w, http.StatusBadRequest, "Zeile "+strconv.Itoa(i+1)+": Limit doppelt (gleicher Bereich, Funktion und Zeitraum).")
			return
		}
		seen[key] = true
	}
	ctx := r.Context()
	tx, err := b.db.Begin(ctx)
	if err != nil {
		writeActionError(w, http.StatusInternalServerError, "Limits nicht gespeichert.")
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM ai_limits`); err != nil {
		writeActionError(w, http.StatusInternalServerError, "Limits nicht gespeichert.")
		return
	}
	for _, l := range body.Limits {
		if _, err := tx.Exec(ctx, `INSERT INTO ai_limits (scope, subject_id, feature, period, max_requests, max_tokens, max_images)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`, l.Scope, l.SubjectID, l.Feature, l.Period, l.MaxRequests, l.MaxTokens, l.MaxImages); err != nil {
			writeActionError(w, http.StatusInternalServerError, "Limits nicht gespeichert.")
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		writeActionError(w, http.StatusInternalServerError, "Limits nicht gespeichert.")
		return
	}
	slog.InfoContext(ctx, "ai limits saved", "user", access.UserID(), "count", len(body.Limits))
	writeActionMessage(w, "Limits gespeichert.")
}

// saveUsageSettings stores the code lock (admin only).
func (b *aiBundle) saveUsageSettings(w http.ResponseWriter, r *http.Request, access bundle.Access) {
	if r.Method != http.MethodPut {
		writeActionError(w, http.StatusMethodNotAllowed, "Nur PUT erlaubt.")
		return
	}
	if !access.IsAdmin() {
		writeActionError(w, http.StatusForbidden, "Nur Admins ändern die Code-Sperre.")
		return
	}
	var body struct {
		CodeAdminOnly *bool `json:"code_admin_only"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil || body.CodeAdminOnly == nil {
		writeActionError(w, http.StatusBadRequest, "Ungültige Anfrage.")
		return
	}
	if _, err := b.db.Exec(r.Context(), `INSERT INTO ai_settings (key, value, updated_at) VALUES ($1, $2, now())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`,
		settingCodeAdminOnly, strconv.FormatBool(*body.CodeAdminOnly)); err != nil {
		writeActionError(w, http.StatusInternalServerError, "Einstellung nicht gespeichert.")
		return
	}
	slog.InfoContext(r.Context(), "ai code lock changed", "user", access.UserID(), "admin_only", *body.CodeAdminOnly)
	if *body.CodeAdminOnly {
		writeActionMessage(w, "Code-Sperre aktiv: nur Admins lassen die KI Code schreiben.")
	} else {
		writeActionMessage(w, "Code-Sperre aus: alle mit dem Recht „Code mit KI schreiben“ dürfen.")
	}
}

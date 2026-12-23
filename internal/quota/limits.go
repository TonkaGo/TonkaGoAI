package quota

import (
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/TonkaGo/TonkaGoAI/internal/textutil"
)

var Periods = []string{"hour", "day", "week", "month"}

var PeriodLabels = map[string]string{"hour": "hour", "day": "day", "week": "week", "month": "month"}

// Features are the accountable functions (usage.feature values).
var Features = []string{"translate", "content", "check", "automations", "images", "code", "providers"}

var FeatureLabels = map[string]string{
	"":            "All AI functions",
	"translate":   "Translate",
	"content":     "Write content",
	"check":       "Check",
	"automations": "Automations",
	"images":      "Images",
	"code":        "Code",
	"providers":   "Provider tests",
	"manage":      "Management",
	"other":       "Other",
}

// Limit is one row of ai_limits.
type Limit struct {
	ID          int64  `json:"id,omitempty"`
	Scope       string `json:"scope"` // all | role | user
	SubjectID   int64  `json:"subject_id"`
	Feature     string `json:"feature"` // "" = all functions
	Period      string `json:"period"`
	MaxRequests int64  `json:"max_requests"`
	MaxTokens   int64  `json:"max_tokens"`
	MaxImages   int64  `json:"max_images"`
}

func (l Limit) Validate() error {
	switch l.Scope {
	case "all":
		if l.SubjectID != 0 {
			return textutil.MessageError("A limit for everyone has no person or role")
		}
	case "role", "user":
		if l.SubjectID <= 0 {
			return textutil.MessageError("A limit needs a person or role")
		}
	default:
		return textutil.MessageError(fmt.Sprintf("Invalid scope %q", l.Scope))
	}
	if _, ok := PeriodLabels[l.Period]; !ok {
		return textutil.MessageError(fmt.Sprintf("Invalid period %q", l.Period))
	}
	if l.Feature != "" && !contains(Features, l.Feature) {
		return textutil.MessageError(fmt.Sprintf("Unknown function %q", l.Feature))
	}
	if l.MaxRequests < 0 || l.MaxTokens < 0 || l.MaxImages < 0 {
		return textutil.MessageError("Limits must not be negative")
	}
	if l.MaxRequests == 0 && l.MaxTokens == 0 && l.MaxImages == 0 && l.Scope == "all" {
		return textutil.MessageError("A limit for everyone without a value has no effect")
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

// EffectiveLimits reduces the applicable rows to one limit per
// (feature, period): person before roles before everyone; several roles
// merge to the most generous values.
func EffectiveLimits(rows []Limit) []Limit {
	type slot struct{ feature, period string }
	rank := map[string]int{"user": 3, "role": 2, "all": 1}
	best := map[slot]Limit{}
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
	out := make([]Limit, 0, len(best))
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
	for i, p := range Periods {
		if p == period {
			return i
		}
	}
	return len(Periods)
}

// Totals is the usage of one user in one period.
type Totals struct {
	Requests int64     `json:"requests"`
	Tokens   int64     `json:"tokens"`
	Images   int64     `json:"images"`
	ResetsAt time.Time `json:"resets_at"`
}

// Exceeded returns the refusal text when the usage reached the
// limit ("" = allowed). Images count only for image calls.
func Exceeded(limit Limit, used Totals, image bool) string {
	what := ""
	switch {
	case limit.MaxRequests > 0 && used.Requests >= limit.MaxRequests:
		what = formatCount(limit.MaxRequests) + " requests"
	case limit.MaxTokens > 0 && used.Tokens >= limit.MaxTokens:
		what = formatCount(limit.MaxTokens) + " Tokens"
	case image && limit.MaxImages > 0 && used.Images >= limit.MaxImages:
		what = formatCount(limit.MaxImages) + " images"
	default:
		return ""
	}
	return fmt.Sprintf("AI limit reached: %s per %s (%s). Available again from %s.",
		what, PeriodLabels[limit.Period], FeatureLabels[limit.Feature], used.ResetsAt.Local().Format("2006-01-02 15:04"))
}

func formatCount(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "\u202f" + s[i:]
	}
	return s
}

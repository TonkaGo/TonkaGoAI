package quota

import (
	"strings"
	"testing"
	"time"
)

func TestEffectiveLimitsPrecedence(t *testing.T) {
	rows := []Limit{
		{Scope: "all", Feature: "", Period: "day", MaxTokens: 1000},
		{Scope: "role", SubjectID: 1, Feature: "", Period: "day", MaxTokens: 5000},
		{Scope: "role", SubjectID: 2, Feature: "", Period: "day", MaxTokens: 8000, MaxRequests: 10},
		{Scope: "all", Feature: "images", Period: "month", MaxImages: 20},
		{Scope: "user", SubjectID: 9, Feature: "images", Period: "month"}, // explicitly unlimited
		{Scope: "all", Feature: "", Period: "hour", MaxRequests: 30},
	}
	got := EffectiveLimits(rows)
	if len(got) != 2 {
		t.Fatalf("effective = %+v, want hour and day (roles merged)", got)
	}
	hour, day := got[0], got[1]
	if day.Period != "day" || day.Scope != "role" || day.MaxTokens != 8000 || day.MaxRequests != 0 {
		t.Fatalf("day limit = %+v, want role 8000 tokens, requests unlimited (one role has none)", day)
	}
	if hour.Period != "hour" || hour.MaxRequests != 30 {
		t.Fatalf("hour limit = %+v", hour)
	}
}

func TestLimitExceededMessages(t *testing.T) {
	reset := time.Date(2026, 12, 19, 0, 0, 0, 0, time.Local)
	limit := Limit{Scope: "all", Feature: "translate", Period: "day", MaxTokens: 50000, MaxImages: 3}
	if msg := Exceeded(limit, Totals{Tokens: 49999, ResetsAt: reset}, false); msg != "" {
		t.Fatalf("below limit refused: %s", msg)
	}
	msg := Exceeded(limit, Totals{Tokens: 50000, ResetsAt: reset}, false)
	if !strings.Contains(msg, "50\u202f000 Tokens pro Tag (Übersetzen)") || !strings.Contains(msg, "19.12.2026 00:00") {
		t.Fatalf("message = %q", msg)
	}
	if msg := Exceeded(limit, Totals{Images: 3, ResetsAt: reset}, false); msg != "" {
		t.Fatalf("image limit applied to a text call: %s", msg)
	}
	if msg := Exceeded(limit, Totals{Images: 3, ResetsAt: reset}, true); !strings.Contains(msg, "3 Bilder") {
		t.Fatalf("image limit message = %q", msg)
	}
}

func TestUsageLimitValidate(t *testing.T) {
	bad := []Limit{
		{Scope: "team", Period: "day", MaxTokens: 1},
		{Scope: "role", Period: "day", MaxTokens: 1},
		{Scope: "all", SubjectID: 3, Period: "day", MaxTokens: 1},
		{Scope: "all", Period: "year", MaxTokens: 1},
		{Scope: "all", Period: "day", Feature: "magic", MaxTokens: 1},
		{Scope: "all", Period: "day", MaxTokens: -1},
		{Scope: "all", Period: "day"},
	}
	for _, l := range bad {
		if l.Validate() == nil {
			t.Errorf("accepted %+v", l)
		}
	}
	good := []Limit{
		{Scope: "all", Period: "day", MaxTokens: 1},
		{Scope: "user", SubjectID: 4, Period: "week"},
		{Scope: "role", SubjectID: 2, Period: "month", Feature: "images", MaxImages: 5},
	}
	for _, l := range good {
		if err := l.Validate(); err != nil {
			t.Errorf("rejected %+v: %v", l, err)
		}
	}
}

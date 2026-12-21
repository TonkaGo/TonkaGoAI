package automation

import (
	"strconv"
	"strings"
	"time"

	"github.com/TonkaGo/TonkaGoAI/internal/textutil"
)

// --- schedule ----------------------------------------------------------

func parseClock(s string) (int, int, bool) {
	h, m, ok := strings.Cut(strings.TrimSpace(s), ":")
	if !ok {
		return 0, 0, false
	}
	hour, err1 := strconv.Atoi(h)
	minute, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hour < 0 || hour > 23 || minute < 0 || minute > 59 {
		return 0, 0, false
	}
	return hour, minute, true
}

func parseWeekdays(s string) map[int]bool {
	out := map[int]bool{}
	for _, part := range SplitList(s) {
		if d, err := strconv.Atoi(part); err == nil && d >= 1 && d <= 7 {
			out[d] = true
		}
	}
	return out
}

func ISOWeekday(t time.Time) int {
	d := int(t.Weekday())
	if d == 0 {
		return 7
	}
	return d
}

func loadLocation(name string) (*time.Location, error) {
	if strings.TrimSpace(name) == "" {
		return time.Local, nil
	}
	return time.LoadLocation(name)
}

// NextRun computes the next run of a schedule trigger after from.
func NextRun(params map[string]string, from time.Time) time.Time {
	switch params["mode"] {
	case "daily", "weekly":
		hour, minute, ok := parseClock(params["time"])
		if !ok {
			return from.Add(time.Hour)
		}
		loc, err := loadLocation(params["timezone"])
		if err != nil {
			loc = time.Local
		}
		local := from.In(loc)
		days := parseWeekdays(params["weekdays"])
		for i := 0; i <= 8; i++ {
			day := local.AddDate(0, 0, i)
			candidate := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, loc)
			if !candidate.After(from) {
				continue
			}
			if params["mode"] == "weekly" && !days[ISOWeekday(candidate)] {
				continue
			}
			return candidate
		}
		return from.Add(24 * time.Hour)
	default:
		minutes, err := strconv.Atoi(textutil.FirstNonEmpty(params["every_minutes"], "60"))
		if err != nil || minutes < 1 {
			minutes = 60
		}
		return from.Add(time.Duration(minutes) * time.Minute)
	}
}

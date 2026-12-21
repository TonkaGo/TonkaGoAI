package automation

import (
	"testing"
	"time"
)

func TestScheduleNextRun(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/Zurich")
	from := time.Date(2026, 12, 18, 10, 0, 0, 0, loc) // Friday
	if got := NextRun(map[string]string{"every_minutes": "15"}, from); !got.Equal(from.Add(15 * time.Minute)) {
		t.Errorf("interval = %v", got)
	}
	got := NextRun(map[string]string{"mode": "daily", "time": "07:30", "timezone": "Europe/Zurich"}, from)
	if want := time.Date(2026, 12, 19, 7, 30, 0, 0, loc); !got.Equal(want) {
		t.Errorf("daily = %v, want %v", got, want)
	}
	got = NextRun(map[string]string{"mode": "weekly", "time": "07:00", "weekdays": "1", "timezone": "Europe/Zurich"}, from)
	if want := time.Date(2026, 12, 21, 7, 0, 0, 0, loc); !got.Equal(want) {
		t.Errorf("weekly = %v, want %v", got, want)
	}
}

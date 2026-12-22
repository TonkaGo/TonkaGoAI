package tonkagoai

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/TonkaGo/TonkaGoCore/bundle"
)

// Each webhook flow accepts this many calls per window and instance.
const (
	webhookCalls  = 60
	webhookWindow = time.Minute
)

// webhookLimit counts the calls of every webhook flow. A leaked token or
// a looping sender then cannot start runs (and AI requests) without end.
type webhookLimit struct {
	mu    sync.Mutex
	flows map[int64]*webhookCount
}

type webhookCount struct {
	start time.Time
	calls int
}

// take counts one call; a positive duration is the time to wait.
func (l *webhookLimit) take(flowID int64, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.flows == nil {
		l.flows = map[int64]*webhookCount{}
	}
	count := l.flows[flowID]
	if count == nil || now.Sub(count.start) >= webhookWindow {
		count = &webhookCount{start: now}
		l.flows[flowID] = count
	}
	if count.calls >= webhookCalls {
		return count.start.Add(webhookWindow).Sub(now)
	}
	count.calls++
	return 0
}

func tooManyWebhookCalls(w http.ResponseWriter, r *http.Request, wait time.Duration) {
	w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
	http.Error(w, bundle.Translator(r)("Too many requests. Try again later."), http.StatusTooManyRequests)
}

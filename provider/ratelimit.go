package provider

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Per-provider rate limiting (roadmap: Rate-Limiting). A simple
// token bucket per provider name guards outbound calls; the limit
// comes from TONKAGO_AI_RATE_PER_MINUTE (0 = unlimited, default 60).
// Local models answer fast enough that the default rarely engages,
// but a misconfigured loop cannot flood an upstream API.

const rateEnvVar = "TONKAGO_AI_RATE_PER_MINUTE"

type tokenBucket struct {
	mu     sync.Mutex
	tokens float64
	max    float64
	last   time.Time
}

var (
	bucketsMu sync.Mutex
	buckets   = map[string]*tokenBucket{}
	// limiterEnabled is set from the env at init time.
	limiterPerMinute = envRatePerMinute()
)

func envRatePerMinute() int {
	raw := strings.TrimSpace(os.Getenv(rateEnvVar))
	if raw == "" {
		return 60
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 60
	}
	return n
}

// RatePerMinute reports the configured per-provider limit (0 = off).
func RatePerMinute() int { return limiterPerMinute }

// WaitForProvider blocks until a token is available for the provider
// or the context ends. With limit 0 it returns immediately.
func WaitForProvider(ctx context.Context, providerName string) error {
	limit := limiterPerMinute
	if limit <= 0 {
		return nil
	}
	bucketsMu.Lock()
	b, ok := buckets[providerName]
	if !ok {
		b = &tokenBucket{tokens: float64(limit), max: float64(limit), last: time.Now()}
		buckets[providerName] = b
	}
	bucketsMu.Unlock()

	for {
		b.mu.Lock()
		now := time.Now()
		elapsed := now.Sub(b.last).Minutes()
		b.tokens += elapsed * b.max
		if b.tokens > b.max {
			b.tokens = b.max
		}
		b.last = now
		if b.tokens >= 1 {
			b.tokens--
			b.mu.Unlock()
			return nil
		}
		wait := time.Duration((1 - b.tokens) / b.max * float64(time.Minute))
		b.mu.Unlock()
		if wait < 50*time.Millisecond {
			wait = 50 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("provider %q: rate limit wait cancelled: %w", providerName, ctx.Err())
		case <-time.After(wait):
		}
	}
}

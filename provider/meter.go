package provider

import (
	"context"
	"errors"
	"unicode/utf8"
)

// Usage is the cost of one successful provider call. Tokens come from
// the provider's answer (OpenAI usage, Anthropic usage); when it
// reports none they are estimated (about 4 characters per token) and
// Estimated is set.
type Usage struct {
	InputTokens  int
	OutputTokens int
	Images       int
	Estimated    bool
}

// Tokens is the sum of input and output tokens.
func (u Usage) Tokens() int { return u.InputTokens + u.OutputTokens }

// Meter accounts provider calls of one caller (user and feature): Allow
// runs before every call and refuses it when a limit is reached,
// Record stores the usage of every successful call. The bundle puts a
// meter into the request context (WithMeter); calls without one are
// neither limited nor counted.
type Meter interface {
	Allow(ctx context.Context, config Config, image bool) error
	Record(ctx context.Context, config Config, model string, usage Usage)
}

type meterKey struct{}

// WithMeter attaches a meter to the context of the calls it accounts.
func WithMeter(ctx context.Context, meter Meter) context.Context {
	return context.WithValue(ctx, meterKey{}, meter)
}

// MeterFrom returns the meter of a context (nil without one).
func MeterFrom(ctx context.Context) Meter {
	meter, _ := ctx.Value(meterKey{}).(Meter)
	return meter
}

// estimateTokens approximates the token count of text (about four
// characters per token; at least one token for non-empty text).
func estimateTokens(text string) int {
	n := utf8.RuneCountInString(text)
	if n == 0 {
		return 0
	}
	return n/4 + 1
}

// completeUsage fills missing token counts with estimates.
func completeUsage(usage Usage, request Complete, answer string) Usage {
	if usage.InputTokens == 0 && usage.OutputTokens == 0 {
		usage.InputTokens = estimateTokens(request.System) + estimateTokens(request.Prompt)
		usage.OutputTokens = estimateTokens(answer)
		usage.Estimated = true
	}
	return usage
}

// ErrLimitReached marks a call refused by a usage limit; callers stop
// their fallback chain on it (the next provider would be refused too).
var ErrLimitReached = errors.New("ai usage limit reached")

// LimitError is the refusal of a Meter, with a user-facing message.
type LimitError struct{ Message string }

func (e *LimitError) Error() string { return e.Message }

// Is makes errors.Is(err, ErrLimitReached) true.
func (e *LimitError) Is(target error) bool { return target == ErrLimitReached }

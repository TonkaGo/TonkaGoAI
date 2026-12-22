package provider

import (
	"context"
	"errors"
	"unicode/utf8"
)

// Usage is the cost of one provider call. Tokens come from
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

// Meter accounts provider calls of one caller (user and feature).
// Reserve runs before every call: it refuses the call when a limit is
// reached, otherwise it books the expected usage at once, so parallel
// calls see each other. The bundle puts a meter into the request context
// (WithMeter); calls without one are neither limited nor counted.
type Meter interface {
	Reserve(ctx context.Context, config Config, model string, expected Usage) (Reservation, error)
}

// Reservation is the booking of one call. Exactly one of the two ends
// it: Settle with the real usage, Release when the provider did not work
// for the call.
type Reservation interface {
	Settle(ctx context.Context, usage Usage)
	Release(ctx context.Context)
}

type noReservation struct{}

func (noReservation) Settle(context.Context, Usage) {}
func (noReservation) Release(context.Context)       {}

// reserve books a call with the meter of the context, if there is one.
func reserve(ctx context.Context, config Config, model string, expected Usage) (Reservation, error) {
	meter := MeterFrom(ctx)
	if meter == nil {
		return noReservation{}, nil
	}
	return meter.Reserve(ctx, config, model, expected)
}

// expectedAnswerTokens is what a running call counts for its answer.
const expectedAnswerTokens = 1000

func expectedUsage(request Complete) Usage {
	usage := completeUsage(Usage{}, request, "")
	usage.OutputTokens = expectedAnswerTokens
	if request.MaxTokens > 0 && request.MaxTokens < expectedAnswerTokens {
		usage.OutputTokens = request.MaxTokens
	}
	return usage
}

// imageInputTokens is the usual size of a picture of 1024 pixels.
const imageInputTokens = 1600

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
		if len(request.Image) > 0 {
			usage.InputTokens += imageInputTokens
		}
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

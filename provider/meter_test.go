package provider

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type testMeter struct {
	refuse   bool
	allowed  int
	released int
	usage    []Usage
}

func (m *testMeter) Reserve(context.Context, Config, string, Usage) (Reservation, error) {
	m.allowed++
	if m.refuse {
		return nil, &LimitError{Message: "KI-Limit erreicht"}
	}
	return m, nil
}

func (m *testMeter) Settle(_ context.Context, usage Usage) { m.usage = append(m.usage, usage) }
func (m *testMeter) Release(context.Context)               { m.released++ }

func TestMeterRecordsProviderUsageAndRefuses(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"Hallo"}}],"usage":{"prompt_tokens":12,"completion_tokens":3}}`))
	}))
	defer server.Close()
	cfg := Config{Name: "t", Kind: "openai", BaseURL: server.URL + "/v1", Model: "m"}
	meter := &testMeter{}
	ctx := WithMeter(context.Background(), meter)
	if _, err := NewHTTPClient(0).Complete(ctx, cfg, Complete{Prompt: "Hi"}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if meter.allowed != 1 || len(meter.usage) != 1 || meter.usage[0].InputTokens != 12 || meter.usage[0].OutputTokens != 3 || meter.usage[0].Estimated {
		t.Fatalf("meter = %+v", meter)
	}
	meter.refuse = true
	_, err := NewHTTPClient(0).Complete(ctx, cfg, Complete{Prompt: "Hi"})
	if !errors.Is(err, ErrLimitReached) || calls != 1 {
		t.Fatalf("refused call: err=%v calls=%d", err, calls)
	}
}

func TestCompleteUsageEstimates(t *testing.T) {
	usage := completeUsage(Usage{}, Complete{System: "abcd", Prompt: "abcdefgh"}, "abcd")
	if !usage.Estimated || usage.InputTokens != 2+3 || usage.OutputTokens != 2 {
		t.Fatalf("estimate = %+v", usage)
	}
}

// Calls without a usable answer count when the provider worked for them.
func TestMeterCountsBilledFailures(t *testing.T) {
	answer := `{"choices":[{"finish_reason":"length","message":{"content":""}}],"usage":{"prompt_tokens":40,"completion_tokens":900}}`
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer server.Close()
	cfg := Config{Name: "billed", Kind: "openai", BaseURL: server.URL + "/v1", Model: "m"}
	meter := &testMeter{}
	ctx := WithMeter(context.Background(), meter)
	if _, err := NewHTTPClient(0).Complete(ctx, cfg, Complete{Prompt: "Hi"}); err == nil {
		t.Fatal("empty answer must fail")
	}
	if len(meter.usage) != 1 || meter.usage[0].Tokens() != 940 || meter.released != 0 {
		t.Fatalf("billed failure = %+v", meter)
	}
	status, answer = http.StatusUnauthorized, `{"error":{"message":"no"}}`
	if _, err := NewHTTPClient(0).Complete(ctx, cfg, Complete{Prompt: "Hi"}); err == nil {
		t.Fatal("refused key must fail")
	}
	if len(meter.usage) != 1 || meter.released != 1 {
		t.Fatalf("refused call = %+v", meter)
	}
}

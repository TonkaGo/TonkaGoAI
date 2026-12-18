package provider

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type testMeter struct {
	refuse  bool
	allowed int
	usage   []Usage
}

func (m *testMeter) Allow(context.Context, Config, bool) error {
	m.allowed++
	if m.refuse {
		return &LimitError{Message: "KI-Limit erreicht"}
	}
	return nil
}

func (m *testMeter) Record(_ context.Context, _ Config, _ string, usage Usage) {
	m.usage = append(m.usage, usage)
}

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

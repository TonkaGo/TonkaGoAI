package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLocalModelsAnswerWithoutThinking(t *testing.T) {
	var efforts []any
	reject := false
	answer := `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		efforts = append(efforts, body["reasoning_effort"])
		if reject && body["reasoning_effort"] != nil {
			http.Error(w, "unknown field", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(answer))
	}))
	defer server.Close()
	ask := func(kind, thinking string) error {
		efforts = nil
		_, err := NewHTTPClient(0).Complete(context.Background(), Config{Name: "thinking-" + kind + thinking, Kind: kind, BaseURL: server.URL, Model: "m",
			Extra: map[string]string{ExtraThinking: thinking}}, Complete{Prompt: "x"})
		return err
	}
	for _, test := range []struct {
		kind, thinking string
		want           any
	}{{"ollama", "", "none"}, {"ollama", "on", nil}, {"openai", "", nil}, {"openai", "low", "low"}, {"openai", "off", "none"}} {
		if err := ask(test.kind, test.thinking); err != nil || len(efforts) != 1 || efforts[0] != test.want {
			t.Errorf("%s/%q: effort = %v, %v", test.kind, test.thinking, efforts, err)
		}
	}
	// Servers without the switch get the request again without it.
	reject = true
	if err := ask("ollama", ""); err != nil || len(efforts) != 2 || efforts[1] != nil {
		t.Errorf("fallback: %v, %v", efforts, err)
	}
	// All tokens used for thinking: a clear message instead of nothing.
	answer = `{"choices":[{"message":{"content":""},"finish_reason":"length"}]}`
	if err := ask("openai", ""); err == nil || !strings.Contains(err.Error(), "Token-Limit") {
		t.Errorf("empty answer: %v", err)
	}
}

func TestAnswerTimeout(t *testing.T) {
	with := func(kind, seconds string) Config {
		return Config{Kind: kind, Extra: map[string]string{ExtraTimeout: seconds}}
	}
	for _, test := range []struct {
		config        Config
		minimum, want time.Duration
	}{
		{with("openai", ""), 0, PerCallTimeout},
		{with("openai", ""), 4 * time.Minute, 4 * time.Minute},
		{with("ollama", ""), 0, LocalTimeout},
		{with("ollama", "600"), 4 * time.Minute, 10 * time.Minute},
		{with("ollama", "5000"), 0, 15 * time.Minute},
		{with("openai", "1"), 0, 10 * time.Second},
		{with("openai", "x"), 0, PerCallTimeout},
	} {
		if got := AnswerTimeout(test.config, test.minimum); got != test.want {
			t.Errorf("AnswerTimeout(%v, %s) = %s, want %s", test.config.Extra, test.minimum, got, test.want)
		}
	}
}

func TestOpenAIProfileAwaitsKey(t *testing.T) {
	cfg := Config{Name: "text", Kind: "openai", BaseURL: "https://api.openai.com/v1"}
	for _, key := range []string{"", "test"} {
		cfg.APIKey = key
		r, err := NewRegistry([]Config{cfg})
		if err != nil {
			t.Fatal(err)
		}
		if got := len(r.Candidates(TaskGenerate)); (got == 1) != (key != "") {
			t.Fatalf("unexpected candidate count %d", got)
		}
	}
}

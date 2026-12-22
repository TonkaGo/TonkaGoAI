package tonkagoai

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/TonkaGo/TonkaGoAI/provider"
)

// A long answer (theme proposal, security check) moves on to the next
// provider like every other AI call.
func TestLongAnswerFallsBackToTheNextProvider(t *testing.T) {
	calls := map[string]int{}
	server := func(name string, status int, answer string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls[name]++
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"`+answer+`"}}]}`)
		}))
		t.Cleanup(s.Close)
		return s.URL + "/v1"
	}
	down := provider.Config{Name: "first", Kind: "openai", BaseURL: server("first", http.StatusInternalServerError, ""), Model: "m", Priority: 9, Tasks: []string{provider.TaskGenerate}}
	up := provider.Config{Name: "second", Kind: "openai", BaseURL: server("second", http.StatusOK, "theme"), Model: "m", Priority: 2, Tasks: []string{provider.TaskGenerate}}
	bundleWith := func(configs ...provider.Config) *aiBundle {
		registry, err := provider.NewRegistry(configs)
		if err != nil {
			t.Fatal(err)
		}
		return &aiBundle{registry: registry, registryFile: providersFileVersion(providersFilePath())}
	}
	// Without a provider for checks, the ones for generation answer.
	for _, task := range []string{provider.TaskGenerate, provider.TaskCheck} {
		clear(calls)
		answer, err := bundleWith(down, up).completeLong(t.Context(), task, "s", "p", 100, 5*time.Second)
		if err != nil || answer != "theme" || calls["first"] == 0 || calls["second"] != 1 {
			t.Fatalf("%s: %q, %v, calls %v", task, answer, err, calls)
		}
	}
	other := down
	other.Name = "third"
	if _, err := bundleWith(down, other).completeLong(t.Context(), provider.TaskGenerate, "s", "p", 100, 5*time.Second); err == nil || !strings.Contains(err.Error(), " | ") {
		t.Fatalf("both down: %v", err)
	}
	if _, err := bundleWith().completeLong(t.Context(), provider.TaskGenerate, "s", "p", 100, time.Second); err == nil {
		t.Fatal("no provider accepted")
	}
}

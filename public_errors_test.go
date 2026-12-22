package tonkagoai

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TonkaGo/TonkaGoAI/provider"
)

func TestPublicFailureMessages(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	actionError(w, r, errors.New("SQL private-table /private/token secret-value"))
	if w.Code != 500 || strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), "secret-value") || !strings.Contains(w.Body.String(), operationFailed) {
		t.Fatal(w.Code, w.Body.String())
	}
	path := filepath.Join(t.TempDir(), "private-config.json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(providersFileEnv, path)
	state := fileState(r)
	if state["error"] != providerFailed || strings.Contains(state["path"].(string), "private") {
		t.Fatal(state)
	}
}

func TestProviderFailureNamesTheCause(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":{"message":"Your credit balance is too low, account secret-value"}}`, http.StatusBadRequest)
	}))
	defer server.Close()
	config := provider.Config{Name: "a", Kind: "anthropic", BaseURL: server.URL, Model: "m"}
	for _, candidates := range [][]provider.Config{{config}, {config, config}} {
		_, failures := completeFirst(context.Background(), candidates, provider.Complete{Prompt: "x"})
		got := failureLabel(context.Background(), joinFailures(failures), providerFailed)
		if !strings.Contains(got, "credit") || strings.Contains(got, "secret-value") {
			t.Errorf("%d providers: %q", len(candidates), got)
		}
	}
	for _, reason := range []provider.Reason{provider.ReasonKey, provider.ReasonCredit, provider.ReasonRate, provider.ReasonDenied,
		provider.ReasonModel, provider.ReasonOverloaded, provider.ReasonTimeout, provider.ReasonUnreachable} {
		if _, ok := messageLabels[providerReason(reason)]; !ok {
			t.Errorf("%s has no translated message", reason)
		}
	}
	if providerReason(provider.ReasonUnknown) != "" {
		t.Error("an unknown cause has a message")
	}
}

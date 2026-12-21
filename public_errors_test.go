package tonkagoai

import (
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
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

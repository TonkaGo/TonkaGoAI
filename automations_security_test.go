package tonkagoai

import (
	"github.com/tonkago/tonkago/bundle"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Automations must never touch accounts, login data, passwords or
// roles — neither at creation time (validateFlow) nor at execution
// time (executeStep defense in depth).
func TestValidateFlowForbidsProtectedAreas(t *testing.T) {
	forbidden := []automationFlow{
		{Name: "x", TriggerType: triggerManual, Steps: []automationStep{{Type: "create_user", Params: map[string]string{}}}},
		{Name: "x", TriggerType: triggerManual, Steps: []automationStep{{Type: "update_password", Params: map[string]string{}}}},
		{Name: "x", TriggerType: triggerManual, Steps: []automationStep{{Type: stepMail, Params: map[string]string{"user_id": "1"}}}},
		{Name: "x", TriggerType: triggerManual, Steps: []automationStep{{Type: stepAIText, Params: map[string]string{"prompt": "x", "api_key": "y"}}}},
		{Name: "x", TriggerType: triggerManual, Steps: []automationStep{{Type: "assign_role", Params: map[string]string{}}}},
	}
	for i, flow := range forbidden {
		if msg := validateFlow(&flow); msg == "" {
			t.Fatalf("forbidden flow %d accepted: %+v", i, flow)
		}
	}
	allowed := automationFlow{Name: "ok", TriggerType: triggerManual, Steps: []automationStep{
		{Type: stepCreateObject, Params: map[string]string{"class_key": "artikel", "key": "x"}},
		{Type: stepMail, Params: map[string]string{"document_id": "1", "recipients": "a@example.com"}},
	}}
	if msg := validateFlow(&allowed); msg != "" {
		t.Fatalf("allowed flow rejected: %s", msg)
	}
}

func TestValidateFlowWebhookToken(t *testing.T) {
	short := automationFlow{Name: "x", TriggerType: triggerWebhook,
		TriggerData: map[string]any{"webhook_token": "tooshort"},
		Steps:       []automationStep{{Type: stepLog, Params: map[string]string{"message": "hi"}}}}
	if msg := validateFlow(&short); msg == "" {
		t.Fatal("short webhook token accepted")
	}
	badChars := automationFlow{Name: "x", TriggerType: triggerWebhook,
		TriggerData: map[string]any{"webhook_token": strings.Repeat("a", 31) + "!"},
		Steps:       []automationStep{{Type: stepLog, Params: map[string]string{"message": "hi"}}}}
	if msg := validateFlow(&badChars); msg == "" {
		t.Fatal("webhook token with invalid characters accepted")
	}
	good := automationFlow{Name: "x", TriggerType: triggerWebhook,
		TriggerData: map[string]any{"webhook_token": strings.Repeat("aB3-_", 8)}, // 40 chars
		Steps:       []automationStep{{Type: stepLog, Params: map[string]string{"message": "hi"}}}}
	if msg := validateFlow(&good); msg != "" {
		t.Fatalf("valid webhook flow rejected: %s", msg)
	}
}

func TestExecuteStepRefusesProtectedAreas(t *testing.T) {
	b := &aiBundle{}
	if _, err := b.executeStep(t.Context(), bundle.Access{}, automationStep{Type: "delete_user", Params: map[string]string{}}); err == nil {
		t.Fatal("executeStep accepted a user step")
	}
	if _, err := b.executeStep(t.Context(), bundle.Access{}, automationStep{Type: stepLog, Params: map[string]string{"password": "x"}}); err == nil {
		t.Fatal("executeStep accepted a password parameter")
	}
}

func TestPublicRoutesWebhookIsPostOnlyAndTokenScoped(t *testing.T) {
	b := Bundle().(*aiBundle)
	routes := b.PublicRoutes()
	if len(routes) != 1 {
		t.Fatalf("public routes = %d, want exactly the webhook", len(routes))
	}
	if routes[0].Method != http.MethodPost || !strings.Contains(routes[0].Path, "webhook") {
		t.Fatalf("route = %+v", routes[0])
	}
	// GET must be refused by the handler itself (no trigger-by-link).
	recorder := httptest.NewRecorder()
	b.serveWebhook(recorder, httptest.NewRequest(http.MethodGet, "/b/ai/webhook/"+strings.Repeat("a", 40), nil))
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", recorder.Code)
	}
	// Short token must be refused before any flow lookup.
	recorder = httptest.NewRecorder()
	b.serveWebhook(recorder, httptest.NewRequest(http.MethodPost, "/b/ai/webhook/abc", strings.NewReader("{}")))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("short token status = %d, want 404", recorder.Code)
	}
}

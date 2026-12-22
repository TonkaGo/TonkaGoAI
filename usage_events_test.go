package tonkagoai

import (
	"context"
	"errors"
	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/bundle/bundletest"
	"testing"
)

type eventRecorder struct {
	bundle.Host
	names []string
	veto  bool
}

func (r *eventRecorder) BeforeAction(_ context.Context, _ bundle.Access, name string, _ map[string]any) error {
	if r.veto || name != "ai.request" {
		return errors.New("veto")
	}
	return nil
}
func (r *eventRecorder) EmitAction(_ context.Context, a bundle.Access, name string, data map[string]any) error {
	if a.UserID() != 7 || len(data) != 1 || data["feature"] != "test" {
		return errors.New("unexpected identity or payload")
	}
	r.names = append(r.names, name)
	return nil
}
func TestMeteredUserLifecycle(t *testing.T) {
	h := &eventRecorder{}
	m := usageMeter{b: &aiBundle{host: h}, access: bundletest.UserAccess(t, 7, true), userID: 7, feature: "test"}
	call, err := m.Reserve(t.Context(), provider.Config{}, "", provider.Usage{})
	if err != nil {
		t.Fatal(err)
	}
	call.Release(t.Context())
	if len(h.names) != 2 || h.names[0] != "ai.request.started" || h.names[1] != "ai.request.failed" {
		t.Fatal(h.names)
	}
	h.veto = true
	if _, err := m.Reserve(t.Context(), provider.Config{}, "", provider.Usage{}); err == nil || len(h.names) != 2 {
		t.Fatal("veto ignored")
	}
}

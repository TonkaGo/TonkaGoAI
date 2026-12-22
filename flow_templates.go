package tonkagoai

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/TonkaGo/TonkaGoCore/bundle"

	"github.com/TonkaGo/TonkaGoAI/internal/automation"
	"github.com/TonkaGo/TonkaGoAI/internal/textutil"
	"github.com/TonkaGo/TonkaGoAI/provider"
)

// --- AI flow draft --------------------------------------------------------

// serveAIDraft turns a description into an unsaved flow graph. The
// result is only shown in the editor: it is validated, never saved or
// run automatically.
func (b *aiBundle) serveAIDraft(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Prompt string `json:"prompt"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024)).Decode(&req); err != nil || strings.TrimSpace(req.Prompt) == "" {
		http.Error(w, bundle.Translator(r)("Describe what the flow should do."), http.StatusBadRequest)
		return
	}
	answer, err := b.completeWithin(r.Context(), provider.TaskAutomate, automation.DraftSystemPrompt(), "Task:\n"+textutil.TruncateRunes(req.Prompt, 4000), 3000, pageBuilderTimeout)
	if err != nil {
		http.Error(w, bundle.Translator(r)(failureLabel(r.Context(), err, operationFailed)), http.StatusBadGateway)
		return
	}
	raw, err := firstJSONObject(answer)
	if err != nil {
		http.Error(w, bundle.Translator(r)("AI returned an invalid flow. Add more detail."), http.StatusUnprocessableEntity)
		return
	}
	encoded, _ := json.Marshal(raw)
	var draft struct {
		Name        string                  `json:"name"`
		Description string                  `json:"description"`
		Nodes       []automation.Node       `json:"nodes"`
		Connections []automation.Connection `json:"connections"`
	}
	if err := json.Unmarshal(encoded, &draft); err != nil {
		http.Error(w, bundle.Translator(r)("AI returned an invalid flow."), http.StatusUnprocessableEntity)
		return
	}
	graph := &automation.Graph{Nodes: draft.Nodes, Connections: draft.Connections}
	for i := range graph.Nodes {
		if graph.Nodes[i].Params == nil {
			graph.Nodes[i].Params = map[string]string{}
		}
		// Approving effects after AI steps is up to the person who saves.
		delete(graph.Nodes[i].Params, automation.AllowAIKey)
		if graph.Nodes[i].Type == "trigger.webhook" {
			graph.Nodes[i].Params["webhook_token"] = automation.NewWebhookToken()
		}
	}
	automation.AutoLayout(graph)
	warning := localize(bundle.Translator(r), automation.ValidateGraph(graph))
	writeJSON(w, http.StatusOK, map[string]any{
		"name": textutil.TruncateRunes(textutil.FirstNonEmpty(draft.Name, bundle.Translator(r)("AI draft")), 120), "description": textutil.TruncateRunes(draft.Description, 2000),
		"graph": graph, "warning": warning,
	})
}

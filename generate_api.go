package tonkagoai

import (
	"encoding/json"
	"fmt"
	"github.com/tonkago/tonkago/bundle"
	"github.com/tonkago/tonkago/i18n"
	"net/http"
	"strings"

	"github.com/TonkaGo/TonkaGoAI/provider"
)

// generateAPI handles AI-powered content generation.
type generateAPI struct {
	bundle *aiBundle
}

func (a *generateAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, bundle.Translator(r)("Method not allowed."), http.StatusMethodNotAllowed)
		return
	}

	registry, err := a.bundle.Registry()
	if err != nil {
		http.Error(w, bundle.Translator(r)("Could not read provider settings."), http.StatusInternalServerError)
		return
	}
	client := provider.NewHTTPClient(0)

	var req struct {
		Type     string `json:"type"`
		Keywords string `json:"keywords"`
		Language string `json:"language"`
		Tone     string `json:"tone"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, bundle.Translator(r)("Invalid JSON."), http.StatusBadRequest)
		return
	}

	if strings.TrimSpace(req.Keywords) == "" {
		http.Error(w, bundle.Translator(r)("Keywords are required."), http.StatusBadRequest)
		return
	}

	// Get provider for generate task
	cfg, ok := registry.ForTask(provider.TaskGenerate)
	if !ok {
		http.Error(w, bundle.Translator(r)("No provider configured for generation."), http.StatusServiceUnavailable)
		return
	}

	// Build prompt based on type
	var system, prompt string
	switch req.Type {
	case "document":
		system = "You are a helpful assistant that creates website content in " + req.Language + ". Respond with valid JSON."
		prompt = fmt.Sprintf("Create website content for: %s\nTone: %s\nLanguage: %s\n\nReturn JSON with fields: title, description, content", req.Keywords, req.Tone, req.Language)
	case "snippet":
		system = "You are a helpful assistant that creates reusable content snippets in " + req.Language + ". Respond with valid JSON."
		prompt = fmt.Sprintf("Create a content snippet for: %s\nTone: %s\nLanguage: %s\n\nReturn JSON with fields: title, content", req.Keywords, req.Tone, req.Language)
	case "brick":
		system = "You are a helpful assistant that creates brick content in " + req.Language + ". Respond with valid JSON."
		prompt = fmt.Sprintf("Create brick content for: %s\nTone: %s\nLanguage: %s\n\nReturn JSON with fields: headline, text", req.Keywords, req.Tone, req.Language)
	case "template":
		// Template suggestions are proposals only: the model returns a
		// document structure (sections with brick types and fields); no
		// template file is ever written by the bundle.
		system = "You are a German web designer. Respond with valid JSON."
		prompt = fmt.Sprintf("Schlage eine Seitenstruktur für folgendes Thema vor: %s\nTon: %s\nSprache: %s\n\nGib JSON zurück: {\"title\": \"...\", \"sections\": [{\"brick\": \"headline\", \"fields\": {\"text\": \"...\"}}, {\"brick\": \"richtext\", \"fields\": {\"text\": \"...\"}}, {\"brick\": \"image\", \"fields\": {\"caption\": \"...\"}}]}. Maximal 6 Abschnitte, nur Platzhalter-Texte.", req.Keywords, req.Tone, req.Language)
	default:
		http.Error(w, bundle.Translator(r)("Invalid type."), http.StatusBadRequest)
		return
	}

	result, err := client.Complete(r.Context(), cfg, provider.Complete{
		System:      system,
		Prompt:      prompt,
		Temperature: 0.7,
		MaxTokens:   1200,
	})
	if err != nil {
		http.Error(w, i18n.Format(bundle.Translator(r)("Generation failed: {reason}"), map[string]any{"reason": err}), http.StatusInternalServerError)
		return
	}

	// Try to parse as JSON, fallback to plain text
	var parsed map[string]string
	if err := json.Unmarshal([]byte(result), &parsed); err != nil {
		// Not valid JSON, wrap in a simple structure
		parsed = map[string]string{
			"title":       req.Keywords,
			"description": "",
			"content":     result,
		}
	}

	writeJSON(w, http.StatusOK, parsed)
}

// generateHandler is the HTTP handler for the generate endpoint.
func (b *aiBundle) generateHandler(w http.ResponseWriter, r *http.Request) {
	api := &generateAPI{bundle: b}
	api.ServeHTTP(w, r)
}

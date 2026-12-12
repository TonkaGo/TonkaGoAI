package tonkagoai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/TonkaGo/TonkaGoAI/provider"
)

// generateAPI handles AI-powered content generation.
type generateAPI struct {
	registry *provider.Registry
	client   provider.Client
}

func (a *generateAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Type     string `json:"type"`
		Keywords string `json:"keywords"`
		Language string `json:"language"`
		Tone     string `json:"tone"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON", http.StatusBadRequest)
		return
	}

	if strings.TrimSpace(req.Keywords) == "" {
		http.Error(w, "keywords are required", http.StatusBadRequest)
		return
	}

	// Get provider for generate task
	cfg, ok := a.registry.ForTask(provider.TaskGenerate)
	if !ok {
		http.Error(w, "no provider configured for generate task", http.StatusServiceUnavailable)
		return
	}

	// Build prompt based on type
	var system, prompt string
	switch req.Type {
	case "page":
		system = "You are a helpful assistant that creates website content in " + req.Language + ". Respond with valid JSON."
		prompt = fmt.Sprintf("Create website content for: %s\nTone: %s\nLanguage: %s\n\nReturn JSON with fields: title, description, content", req.Keywords, req.Tone, req.Language)
	case "snippet":
		system = "You are a helpful assistant that creates reusable content snippets in " + req.Language + ". Respond with valid JSON."
		prompt = fmt.Sprintf("Create a content snippet for: %s\nTone: %s\nLanguage: %s\n\nReturn JSON with fields: title, content", req.Keywords, req.Tone, req.Language)
	case "brick":
		system = "You are a helpful assistant that creates brick content in " + req.Language + ". Respond with valid JSON."
		prompt = fmt.Sprintf("Create brick content for: %s\nTone: %s\nLanguage: %s\n\nReturn JSON with fields: headline, text", req.Keywords, req.Tone, req.Language)
	default:
		http.Error(w, "invalid type", http.StatusBadRequest)
		return
	}

	result, err := a.client.Complete(r.Context(), cfg, provider.Complete{
		System:      system,
		Prompt:      prompt,
		Temperature: 0.7,
		MaxTokens:   2000,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("generation failed: %v", err), http.StatusInternalServerError)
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
	// For now, use a placeholder registry and client
	// In production, these would be injected via BindHost
	registry, err := provider.NewRegistry([]provider.Config{
		{Name: "default", Kind: "openai", APIKey: "", Model: "gpt-4"},
	})
	if err != nil {
		http.Error(w, "provider config error", http.StatusInternalServerError)
		return
	}

	api := &generateAPI{
		registry: registry,
		client:   provider.NewHTTPClient(0),
	}
	api.ServeHTTP(w, r)
}
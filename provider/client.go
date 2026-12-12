package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// HTTPClient talks to OpenAI-compatible chat completion endpoints:
// OpenAI itself, any OpenAI-compatible gateway and local engines such
// as colibri (coli serve, /v1/chat/completions). Anthropic uses its
// own message format.
type HTTPClient struct {
	http    *http.Client
	timeout time.Duration
}

// DefaultTimeout bounds one completion. Local models (Colibri)
// answer short prompts in <1s but long generations take tens of
// seconds; 45s fails fast with a clear error instead of looking
// hung in the studio for two minutes.
const DefaultTimeout = 45 * time.Second

// PerCallTimeout is the hard ctx bound Complete applies on top of
// the transport timeout, so callers without a deadline still finish.
const PerCallTimeout = 50 * time.Second

// NewHTTPClient builds a client with a request timeout (0 = default
// DefaultTimeout).
func NewHTTPClient(timeout time.Duration) *HTTPClient {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return &HTTPClient{http: &http.Client{Timeout: timeout}, timeout: timeout}
}

// Complete implements Client for the configured provider. A
// per-call deadline (PerCallTimeout, or the caller's earlier
// deadline) guarantees a bounded wait; on timeout the error names
// the provider so the studio can show "Modell antwortet nicht"
// instead of spinning.
func (c *HTTPClient) Complete(ctx context.Context, config Config, request Complete) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, PerCallTimeout)
	defer cancel()
	text, err := c.complete(ctx, config, request)
	if err != nil && ctx.Err() == context.DeadlineExceeded {
		return "", fmt.Errorf("provider %q: keine Antwort innerhalb von %s (lokales Modell überlastet oder ausgefallen)", config.Name, PerCallTimeout)
	}
	return text, err
}

func (c *HTTPClient) complete(ctx context.Context, config Config, request Complete) (string, error) {
	switch config.Kind {
	case "openai", "ollama":
		return c.completeOpenAI(ctx, config, request)
	case "anthropic":
		return c.completeAnthropic(ctx, config, request)
	default:
		return "", fmt.Errorf("provider %q: unsupported kind %q", config.Name, config.Kind)
	}
}

func baseURL(config Config, fallback string) string {
	if strings.TrimSpace(config.BaseURL) != "" {
		return strings.TrimRight(config.BaseURL, "/")
	}
	return fallback
}

type openAIRequest struct {
	Model       string      `json:"model"`
	Messages    []openAIMsg `json:"messages"`
	Temperature float64     `json:"temperature,omitempty"`
	MaxTokens   int         `json:"max_tokens,omitempty"`
	Stream      bool        `json:"stream"`
}

type openAIMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openAIResponse struct {
	Choices []struct {
		Message openAIMsg `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *HTTPClient) completeOpenAI(ctx context.Context, config Config, request Complete) (string, error) {
	url := baseURL(config, "https://api.openai.com") + "/v1/chat/completions"
	model := request.Model
	if model == "" {
		model = config.Model
	}
	if model == "" {
		return "", fmt.Errorf("provider %q: no model configured", config.Name)
	}
	payload := openAIRequest{
		Model: model,
		Messages: []openAIMsg{
			{Role: "system", Content: request.System},
			{Role: "user", Content: request.Prompt},
		},
		Temperature: request.Temperature,
		MaxTokens:   request.MaxTokens,
	}
	body, err := c.post(ctx, url, config.APIKey, payload)
	if err != nil {
		return "", err
	}
	var result openAIResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("provider %q: invalid response: %w", config.Name, err)
	}
	if result.Error != nil {
		return "", fmt.Errorf("provider %q: %s", config.Name, result.Error.Message)
	}
	if len(result.Choices) == 0 {
		return "", fmt.Errorf("provider %q: empty response", config.Name)
	}
	return strings.TrimSpace(result.Choices[0].Message.Content), nil
}

type anthropicRequest struct {
	Model     string      `json:"model"`
	System    string      `json:"system,omitempty"`
	Messages  []openAIMsg `json:"messages"`
	MaxTokens int         `json:"max_tokens"`
}

type anthropicResponse struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *HTTPClient) completeAnthropic(ctx context.Context, config Config, request Complete) (string, error) {
	url := baseURL(config, "https://api.anthropic.com") + "/v1/messages"
	model := request.Model
	if model == "" {
		model = config.Model
	}
	if model == "" {
		return "", fmt.Errorf("provider %q: no model configured", config.Name)
	}
	maxTokens := request.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	payload := anthropicRequest{
		Model:     model,
		System:    request.System,
		Messages:  []openAIMsg{{Role: "user", Content: request.Prompt}},
		MaxTokens: maxTokens,
	}
	body, err := c.postAnthropic(ctx, url, config.APIKey, payload)
	if err != nil {
		return "", err
	}
	var result anthropicResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("provider %q: invalid response: %w", config.Name, err)
	}
	if result.Error != nil {
		return "", fmt.Errorf("provider %q: %s", config.Name, result.Error.Message)
	}
	var parts []string
	for _, block := range result.Content {
		if block.Type == "text" {
			parts = append(parts, block.Text)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "")), nil
}

func (c *HTTPClient) post(ctx context.Context, url, apiKey string, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("provider: invalid request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("provider: invalid request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	return c.do(req)
}

func (c *HTTPClient) postAnthropic(ctx context.Context, url, apiKey string, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("provider: invalid request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("provider: invalid request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	return c.do(req)
}

func (c *HTTPClient) do(req *http.Request) ([]byte, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("provider request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("provider response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		text := strings.TrimSpace(string(body))
		if len(text) > 300 {
			text = text[:300]
		}
		return nil, fmt.Errorf("provider returned %d: %s", resp.StatusCode, text)
	}
	return body, nil
}
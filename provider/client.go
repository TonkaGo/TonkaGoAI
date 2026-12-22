package provider

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/TonkaGo/TonkaGoCore/bundle/outbound"
)

// HTTPClient talks to chat completion endpoints:
//
//   - kind "openai": every OpenAI-compatible API — OpenAI, Azure OpenAI
//     (v1 API), Google Gemini (OpenAI endpoint), Mistral, Groq,
//     OpenRouter, DeepSeek, xAI, Together, Fireworks, Perplexity,
//     Cohere (compatibility API), LM Studio, vLLM, LocalAI, colibri …
//   - kind "ollama": a local Ollama/colibri server (OpenAI-compatible,
//     no key needed, default http://127.0.0.1:11434)
//   - kind "anthropic": the Anthropic Messages API
//
// Vendor differences are configured in Config.Extra (see ExtraKeys),
// so a new vendor needs a preset in the UI, not new code.
type HTTPClient struct {
	http    *http.Client
	timeout time.Duration
}

// Extra settings understood by the client.
const (
	ExtraChatPath       = "chat_path"        // path appended to the base URL, e.g. /chat/completions
	ExtraModelsPath     = "models_path"      // path of the model list, e.g. /models
	ExtraAuthHeader     = "auth_header"      // header carrying the key (default Authorization / x-api-key)
	ExtraAuthPrefix     = "auth_prefix"      // prefix before the key (default "Bearer "; "none" = no prefix)
	ExtraQuery          = "query"            // extra query string, e.g. api-version=2024-10-21
	ExtraHeaders        = "headers"          // extra headers, one "Name: value" per line (no secrets)
	ExtraMaxTokensField = "max_tokens_field" // max_tokens | max_completion_tokens | none
	ExtraTemperature    = "temperature"      // number to force, or "omit" (reasoning models)
	ExtraAnthropicVer   = "anthropic_version"
	ExtraThinking       = "thinking"        // on | low | off (empty: off for local models, as delivered otherwise)
	ExtraTimeout        = "timeout_seconds" // time limit of one answer, 10 to 900
	// ExtraImageAPI (image.go) selects the image API style.
)

// ExtraKeys lists the supported Extra settings for the UI.
func ExtraKeys() []string {
	return []string{ExtraChatPath, ExtraModelsPath, ExtraAuthHeader, ExtraAuthPrefix, ExtraQuery, ExtraHeaders,
		ExtraMaxTokensField, ExtraTemperature, ExtraAnthropicVer, ExtraImageAPI, ExtraThinking, ExtraTimeout}
}

// DefaultTimeout bounds one completion. Local models (Colibri)
// answer short prompts in <1s but long generations take tens of
// seconds; 45s fails fast with a clear error instead of looking
// hung in the studio for two minutes.
const DefaultTimeout = 45 * time.Second

// PerCallTimeout is the hard ctx bound Complete applies on top of
// the transport timeout, so callers without a deadline still finish.
const PerCallTimeout = 50 * time.Second

// LocalTimeout is the same bound for local models (kind "ollama"): they
// write about 10 to 50 tokens per second.
const LocalTimeout = 3 * time.Minute

// AnswerTimeout is how long a call to the provider may take: the
// provider's own setting, else the larger of its default and minimum
// (what the task needs).
func AnswerTimeout(config Config, minimum time.Duration) time.Duration {
	if seconds, err := strconv.Atoi(strings.TrimSpace(config.Extra[ExtraTimeout])); err == nil && seconds > 0 {
		return time.Duration(min(max(seconds, 10), 900)) * time.Second
	}
	if config.Kind == "ollama" {
		return max(LocalTimeout, minimum)
	}
	return max(PerCallTimeout, minimum)
}

// NewHTTPClient builds a client with a request timeout (0 = default
// DefaultTimeout).
func NewHTTPClient(timeout time.Duration) *HTTPClient {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return &HTTPClient{http: &http.Client{CheckRedirect: outbound.SameOriginRedirect, Timeout: timeout}, timeout: timeout}
}

// Complete implements Client for the configured provider. A
// per-call deadline (PerCallTimeout, or the caller's earlier
// deadline) guarantees a bounded wait; on timeout the error names
// the provider so the studio can show "Modell antwortet nicht"
// instead of spinning.
func (c *HTTPClient) Complete(ctx context.Context, config Config, request Complete) (string, error) {
	booking, err := reserve(ctx, config, firstNonEmpty(request.Model, config.Model), expectedUsage(request))
	if err != nil {
		return "", err
	}
	if err := WaitForProvider(ctx, config.Name); err != nil {
		booking.Release(ctx)
		return "", err
	}
	limit := AnswerTimeout(config, request.Timeout)
	callCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	text, usage, err := c.complete(callCtx, config, request)
	switch {
	case err == nil:
		booking.Settle(ctx, completeUsage(usage, request, text))
	case usage.Tokens() > 0:
		booking.Settle(ctx, usage) // no usable answer, but billed
	case callCtx.Err() != nil:
		// Stopped while the provider was working: the prompt is billed.
		booking.Settle(ctx, completeUsage(Usage{}, request, ""))
	default:
		booking.Release(ctx)
	}
	if err != nil && callCtx.Err() == context.DeadlineExceeded {
		return "", &reasonError{fmt.Errorf("provider %q: no answer within %s (model too slow, overloaded or down). The time limit can be raised in the provider under “Advanced”", config.Name, limit), ReasonTimeout}
	}
	return text, err
}

func (c *HTTPClient) complete(ctx context.Context, config Config, request Complete) (string, Usage, error) {
	switch config.Kind {
	case "openai", "ollama":
		return c.completeOpenAI(ctx, config, request)
	case "anthropic":
		return c.completeAnthropic(ctx, config, request)
	default:
		return "", Usage{}, fmt.Errorf("provider %q: unsupported kind %q", config.Name, config.Kind)
	}
}

// DefaultBaseURL is the base URL used when a provider leaves it empty.
func DefaultBaseURL(kind string) string {
	switch kind {
	case "anthropic":
		return "https://api.anthropic.com"
	case "ollama":
		return "http://127.0.0.1:11434"
	default:
		return "https://api.openai.com"
	}
}

func baseURL(config Config) string {
	if strings.TrimSpace(config.BaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	}
	return DefaultBaseURL(config.Kind)
}

// versionSuffix matches base URLs that already end in an API version
// (/v1, /v1beta, /openai/v1, /compatibility/v1, /api/v1 …).
var versionSuffix = regexp.MustCompile(`/v\d+[a-z0-9]*$`)

// endpoint builds base URL + path (+ query) for one operation. Without
// an explicit path: a base ending in a version segment (or /openai)
// gets the bare operation (/chat/completions), any other base
// /v1/<operation>; a base that already is the full endpoint is used
// as is.
func endpoint(config Config, explicitPath, operation string) string {
	base := baseURL(config)
	var full string
	switch {
	case strings.TrimSpace(explicitPath) != "":
		full = base + "/" + strings.TrimLeft(strings.TrimSpace(explicitPath), "/")
	case strings.HasSuffix(base, operation):
		full = base
	case versionSuffix.MatchString(base) || strings.HasSuffix(base, "/openai"):
		full = base + operation
	default:
		full = base + "/v1" + operation
	}
	if q := strings.TrimLeft(strings.TrimSpace(config.Extra[ExtraQuery]), "?"); q != "" {
		if strings.Contains(full, "?") {
			full += "&" + q
		} else {
			full += "?" + q
		}
	}
	return full
}

type openAIRequest struct {
	Model       string      `json:"model"`
	Messages    []openAIMsg `json:"messages"`
	Temperature float64     `json:"temperature,omitempty"`
	MaxTokens   int         `json:"max_tokens,omitempty"`
	Stream      bool        `json:"stream"`
}

// requestMsg is a message to the provider: text, or parts with an image.
type requestMsg struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

// userContent joins the prompt with the image in the form of the API.
func userContent(request Complete, anthropic bool) any {
	if len(request.Image) == 0 {
		return request.Prompt
	}
	data := base64.StdEncoding.EncodeToString(request.Image)
	picture := map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/jpeg;base64," + data}}
	if anthropic {
		picture = map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/jpeg", "data": data}}
	}
	return []map[string]any{picture, {"type": "text", "text": request.Prompt}}
}

type openAIMsg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openAIChoice struct {
	Message      openAIMsg `json:"message"`
	FinishReason string    `json:"finish_reason"`
}

type openAIResponse struct {
	Choices []openAIChoice `json:"choices"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

func (c *HTTPClient) completeOpenAI(ctx context.Context, config Config, request Complete) (string, Usage, error) {
	model := firstNonEmpty(request.Model, config.Model)
	if model == "" {
		return "", Usage{}, fmt.Errorf("provider %q: no model configured", config.Name)
	}
	messages := []requestMsg{}
	if strings.TrimSpace(request.System) != "" {
		messages = append(messages, requestMsg{Role: "system", Content: request.System})
	}
	messages = append(messages, requestMsg{Role: "user", Content: userContent(request, false)})
	payload := map[string]any{"model": model, "messages": messages, "stream": false}
	switch temperature := strings.TrimSpace(config.Extra[ExtraTemperature]); {
	case temperature == "omit":
	case temperature != "":
		if t, err := strconv.ParseFloat(temperature, 64); err == nil {
			payload["temperature"] = t
		}
	case request.Temperature > 0:
		payload["temperature"] = request.Temperature
	}
	if request.MaxTokens > 0 {
		switch strings.TrimSpace(config.Extra[ExtraMaxTokensField]) {
		case "none":
		case "max_completion_tokens":
			payload["max_completion_tokens"] = request.MaxTokens
		default:
			payload["max_tokens"] = request.MaxTokens
		}
	}
	// Reasoning models think before they answer. On a local model that
	// takes most of the time and can use up all tokens, so it is off there.
	thinking := strings.TrimSpace(config.Extra[ExtraThinking])
	thinkingOff := thinking == "off" || thinking == "" && config.Kind == "ollama"
	if thinking == "low" && config.Kind == "openai" {
		payload["reasoning_effort"] = "low"
	}
	if thinkingOff {
		payload["reasoning_effort"] = "none"
	}
	target := endpoint(config, config.Extra[ExtraChatPath], "/chat/completions")
	body, err := c.send(ctx, config, http.MethodPost, target, payload)
	var status *statusError
	if thinkingOff && errors.As(err, &status) && (status.Code == http.StatusBadRequest || status.Code == http.StatusUnprocessableEntity) {
		// A server that does not know the switch answers without it.
		delete(payload, "reasoning_effort")
		body, err = c.send(ctx, config, http.MethodPost, target, payload)
	}
	if err != nil {
		return "", Usage{}, fmt.Errorf("provider %q: %w", config.Name, err)
	}
	var result openAIResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return "", Usage{}, fmt.Errorf("provider %q: invalid response: %w", config.Name, err)
	}
	if result.Error != nil {
		return "", Usage{}, fmt.Errorf("provider %q: %s", config.Name, result.Error.Message)
	}
	if len(result.Choices) == 0 {
		return "", Usage{}, fmt.Errorf("provider %q: empty response", config.Name)
	}
	var usage Usage
	if result.Usage != nil {
		usage = Usage{InputTokens: result.Usage.PromptTokens, OutputTokens: result.Usage.CompletionTokens}
	}
	text := stripThinking(result.Choices[0].Message.Content)
	if text == "" && result.Choices[0].FinishReason == "length" {
		return "", usage, fmt.Errorf("provider %q: the model reached the token limit before answering. Turn off thinking in the provider under “Advanced” or choose another model", config.Name)
	}
	return text, usage, nil
}

// thinkBlock removes <think>…</think> reasoning that some open models
// (DeepSeek-R1, Qwen) put in front of the answer.
var thinkBlock = regexp.MustCompile(`(?s)<think>.*?</think>`)

func stripThinking(s string) string {
	return strings.TrimSpace(thinkBlock.ReplaceAllString(s, ""))
}

type anthropicRequest struct {
	Model     string       `json:"model"`
	System    string       `json:"system,omitempty"`
	Messages  []requestMsg `json:"messages"`
	MaxTokens int          `json:"max_tokens"`
}

type anthropicResponse struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Usage *struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

func (c *HTTPClient) completeAnthropic(ctx context.Context, config Config, request Complete) (string, Usage, error) {
	model := firstNonEmpty(request.Model, config.Model)
	if model == "" {
		return "", Usage{}, fmt.Errorf("provider %q: no model configured", config.Name)
	}
	maxTokens := request.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 4096
	}
	payload := anthropicRequest{
		Model:     model,
		System:    request.System,
		Messages:  []requestMsg{{Role: "user", Content: userContent(request, true)}},
		MaxTokens: maxTokens,
	}
	body, err := c.send(ctx, config, http.MethodPost, endpoint(config, config.Extra[ExtraChatPath], "/messages"), payload)
	if err != nil {
		return "", Usage{}, fmt.Errorf("provider %q: %w", config.Name, err)
	}
	var result anthropicResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return "", Usage{}, fmt.Errorf("provider %q: invalid response: %w", config.Name, err)
	}
	if result.Error != nil {
		return "", Usage{}, fmt.Errorf("provider %q: %s", config.Name, result.Error.Message)
	}
	var parts []string
	for _, block := range result.Content {
		if block.Type == "text" {
			parts = append(parts, block.Text)
		}
	}
	var usage Usage
	if result.Usage != nil {
		usage = Usage{InputTokens: result.Usage.InputTokens, OutputTokens: result.Usage.OutputTokens}
	}
	return strings.TrimSpace(strings.Join(parts, "")), usage, nil
}

// ListModels asks the provider for its model ids (OpenAI style
// {"data":[{"id":…}]} or {"models":[{"name":…}]}).
func (c *HTTPClient) ListModels(ctx context.Context, config Config) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	body, err := c.send(ctx, config, http.MethodGet, endpoint(config, config.Extra[ExtraModelsPath], "/models"), nil)
	if err != nil {
		return nil, fmt.Errorf("provider %q: %w", config.Name, err)
	}
	var result struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Models []struct {
			Name string `json:"name"`
			ID   string `json:"id"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("provider %q: invalid model list: %w", config.Name, err)
	}
	seen := map[string]bool{}
	var models []string
	add := func(id string) {
		id = strings.TrimPrefix(strings.TrimSpace(id), "models/")
		if id != "" && !seen[id] {
			seen[id] = true
			models = append(models, id)
		}
	}
	for _, m := range result.Data {
		add(m.ID)
	}
	for _, m := range result.Models {
		add(firstNonEmpty(m.ID, m.Name))
	}
	sort.Strings(models)
	return models, nil
}

// send performs one JSON request with the provider's auth and extra
// headers.
func (c *HTTPClient) send(ctx context.Context, config Config, method, target string, payload any) ([]byte, error) {
	var body io.Reader
	contentType := ""
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("invalid request: %w", err)
		}
		body = bytes.NewReader(raw)
		contentType = "application/json"
	}
	return c.sendRaw(ctx, config, method, target, contentType, body, 8<<20)
}

// clientFor returns the HTTP client for a call: a caller deadline beyond
// the transport timeout (image generation) lifts that timeout, the
// context bounds the call instead.
func (c *HTTPClient) clientFor(ctx context.Context) *http.Client {
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) > c.timeout {
		copied := *c.http
		copied.Timeout = 0
		return &copied
	}
	return c.http
}

// sendRaw performs one request with the provider's auth and extra
// headers and reads at most limit bytes of the answer.
func (c *HTTPClient) sendRaw(ctx context.Context, config Config, method, target, contentType string, body io.Reader, limit int64) ([]byte, error) {
	if _, err := url.Parse(target); err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, fmt.Errorf("invalid request: %w", err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for _, line := range strings.Split(config.Extra[ExtraHeaders], "\n") {
		name, value, ok := strings.Cut(line, ":")
		if ok && strings.TrimSpace(name) != "" {
			req.Header.Set(strings.TrimSpace(name), strings.TrimSpace(value))
		}
	}
	if config.Kind == "anthropic" {
		req.Header.Set("anthropic-version", firstNonEmpty(config.Extra[ExtraAnthropicVer], "2023-06-01"))
	}
	if key := strings.TrimSpace(config.APIKey); key != "" {
		header, prefix := "Authorization", "Bearer "
		if config.Kind == "anthropic" {
			header, prefix = "x-api-key", ""
		}
		if h := strings.TrimSpace(config.Extra[ExtraAuthHeader]); h != "" {
			header, prefix = h, ""
		}
		switch p := config.Extra[ExtraAuthPrefix]; p {
		case "":
		case "none":
			prefix = ""
		default:
			prefix = p
		}
		req.Header.Set(header, prefix+key)
	}
	resp, err := c.clientFor(ctx).Do(req)
	if err != nil {
		return nil, &reasonError{fmt.Errorf("request failed: %w", err), ReasonUnreachable}
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, fmt.Errorf("response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, newStatusError(resp.StatusCode, raw)
	}
	return raw, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

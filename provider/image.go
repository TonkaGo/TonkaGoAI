package provider

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"time"
)

// TaskImage routes image editing. Only providers explicitly assigned to
// it are used (chat-only catch-all providers cannot edit images).
const TaskImage = "image"

// ExtraImageAPI selects the image API style of a provider:
//
//	openai  POST …/images/edits, multipart (OpenAI gpt-image-1, LocalAI, …)
//	gemini  native Gemini generateContent with inline image data
//	chat    chat completions with image input and "modalities" output
//	        (OpenRouter image models)
const ExtraImageAPI = "image_api"

// ImageAPIs lists the supported image API styles for the UI.
func ImageAPIs() []string { return []string{"openai", "gemini", "chat"} }

// ImageEdit is one image edit request. Image is PNG. EditMask is a PNG
// of the same size whose transparent pixels mark the area to change
// (OpenAI convention); Marked shows the image with the area tinted, for
// APIs without masks. Both are nil for a whole-image edit.
type ImageEdit struct {
	Prompt   string
	Image    []byte
	EditMask []byte
	Marked   []byte
	Timeout  time.Duration
}

// ImageResult is the edited image as the provider returned it.
type ImageResult struct {
	Data     []byte
	MimeType string
	Text     string
}

// maxImageResponse bounds a provider answer carrying base64 images.
const maxImageResponse = 64 << 20

// ImageCandidates lists the enabled providers assigned to TaskImage,
// in priority order.
func (r *Registry) ImageCandidates() []Config {
	var out []Config
	for _, provider := range r.providers {
		if provider.Disabled {
			continue
		}
		for _, task := range provider.Tasks {
			if task == TaskImage {
				out = append(out, provider)
				break
			}
		}
	}
	return out
}

// EditImage sends one image edit to the provider.
func (c *HTTPClient) EditImage(ctx context.Context, config Config, request ImageEdit) (ImageResult, error) {
	usage := Usage{InputTokens: estimateTokens(request.Prompt), Images: 1, Estimated: true}
	booking, err := reserve(ctx, config, config.Model, usage)
	if err != nil {
		return ImageResult{}, err
	}
	result, err := c.editImage(ctx, config, request)
	switch {
	case err == nil:
		usage.OutputTokens = estimateTokens(result.Text)
		booking.Settle(ctx, usage)
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled):
		booking.Settle(ctx, usage) // stopped while the provider was working
	default:
		booking.Release(ctx)
	}
	return result, err
}

func (c *HTTPClient) editImage(ctx context.Context, config Config, request ImageEdit) (ImageResult, error) {
	limit := 150 * time.Second
	if request.Timeout > 0 {
		limit = request.Timeout
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var (
		result ImageResult
		err    error
	)
	switch imageAPI(config) {
	case "gemini":
		result, err = c.editGemini(ctx, config, request)
	case "chat":
		result, err = c.editChat(ctx, config, request)
	default:
		result, err = c.editOpenAI(ctx, config, request)
	}
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return ImageResult{}, fmt.Errorf("provider %q: Bildmodell antwortet nicht (Zeitlimit %s)", config.Name, limit)
		}
		return ImageResult{}, fmt.Errorf("provider %q: %w", config.Name, err)
	}
	if len(result.Data) == 0 {
		text := strings.TrimSpace(result.Text)
		if len(text) > 300 {
			text = text[:300]
		}
		if text == "" {
			text = "keine Bilddaten in der Antwort"
		}
		return ImageResult{}, fmt.Errorf("provider %q: %s", config.Name, text)
	}
	return result, nil
}

func imageAPI(config Config) string {
	switch api := strings.TrimSpace(config.Extra[ExtraImageAPI]); api {
	case "gemini", "chat", "openai":
		return api
	}
	return "openai"
}

// --- OpenAI style: multipart …/images/edits -----------------------------

func (c *HTTPClient) editOpenAI(ctx context.Context, config Config, request ImageEdit) (ImageResult, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("prompt", request.Prompt)
	if model := strings.TrimSpace(config.Model); model != "" {
		_ = form.WriteField("model", model)
		// dall-e-2 needs the format named; gpt-image-* always answers base64.
		if strings.HasPrefix(model, "dall-e") {
			_ = form.WriteField("response_format", "b64_json")
		}
	}
	_ = form.WriteField("n", "1")
	if err := writePNGPart(form, "image", "image.png", request.Image); err != nil {
		return ImageResult{}, err
	}
	if len(request.EditMask) > 0 {
		if err := writePNGPart(form, "mask", "mask.png", request.EditMask); err != nil {
			return ImageResult{}, err
		}
	}
	if err := form.Close(); err != nil {
		return ImageResult{}, err
	}
	raw, err := c.sendRaw(ctx, config, http.MethodPost, endpoint(config, "", "/images/edits"), form.FormDataContentType(), &body, maxImageResponse)
	if err != nil {
		return ImageResult{}, err
	}
	var answer struct {
		Data []struct {
			B64  string `json:"b64_json"`
			URL  string `json:"url"`
			Text string `json:"revised_prompt"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return ImageResult{}, fmt.Errorf("ungültige Antwort: %w", err)
	}
	for _, item := range answer.Data {
		if item.B64 != "" {
			data, err := base64.StdEncoding.DecodeString(item.B64)
			if err != nil {
				return ImageResult{}, fmt.Errorf("ungültige Bilddaten: %w", err)
			}
			return ImageResult{Data: data, MimeType: http.DetectContentType(data), Text: item.Text}, nil
		}
		if item.URL != "" {
			return c.fetchImage(ctx, config, item.URL)
		}
	}
	return ImageResult{}, nil
}

func writePNGPart(form *multipart.Writer, field, filename string, data []byte) error {
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, field, filename))
	header.Set("Content-Type", "image/png")
	part, err := form.CreatePart(header)
	if err != nil {
		return err
	}
	_, err = part.Write(data)
	return err
}

// fetchImage loads an image URL a provider answered with. Only https
// URLs on the provider's own host (or a subdomain of it) are fetched.
func (c *HTTPClient) fetchImage(ctx context.Context, config Config, raw string) (ImageResult, error) {
	if data, mimeType, ok := parseDataURL(raw); ok {
		return ImageResult{Data: data, MimeType: mimeType}, nil
	}
	target, err := url.Parse(raw)
	if err != nil {
		return ImageResult{}, fmt.Errorf("ungültige Bild-URL")
	}
	base, _ := url.Parse(baseURL(config))
	sameHost := base != nil && (target.Hostname() == base.Hostname() || strings.HasSuffix(target.Hostname(), "."+registrableHost(base.Hostname())))
	providerHTTP := base != nil && base.Scheme == "http" && target.Scheme == "http"
	if !sameHost || (target.Scheme != "https" && !providerHTTP) {
		return ImageResult{}, fmt.Errorf("Bild-URL liegt nicht beim Anbieter (%s)", target.Hostname())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return ImageResult{}, err
	}
	resp, err := c.clientFor(ctx).Do(req)
	if err != nil {
		return ImageResult{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return ImageResult{}, fmt.Errorf("Bild-URL antwortet %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageResponse))
	if err != nil {
		return ImageResult{}, err
	}
	return ImageResult{Data: data, MimeType: http.DetectContentType(data)}, nil
}

// registrableHost keeps the last two labels (api.openai.com → openai.com).
func registrableHost(host string) string {
	parts := strings.Split(host, ".")
	if len(parts) <= 2 {
		return host
	}
	return strings.Join(parts[len(parts)-2:], ".")
}

// --- Gemini native: generateContent -------------------------------------

func (c *HTTPClient) editGemini(ctx context.Context, config Config, request ImageEdit) (ImageResult, error) {
	base := strings.TrimSuffix(baseURL(config), "/openai")
	if strings.TrimSpace(config.BaseURL) == "" {
		base = "https://generativelanguage.googleapis.com/v1beta"
	}
	model := strings.TrimPrefix(strings.TrimSpace(config.Model), "models/")
	if model == "" {
		return ImageResult{}, fmt.Errorf("kein Modell konfiguriert")
	}
	parts := []map[string]any{
		{"text": request.Prompt},
		{"inline_data": map[string]any{"mime_type": "image/png", "data": base64.StdEncoding.EncodeToString(request.Image)}},
	}
	if len(request.Marked) > 0 {
		parts = append(parts, map[string]any{"inline_data": map[string]any{"mime_type": "image/png", "data": base64.StdEncoding.EncodeToString(request.Marked)}})
	}
	payload := map[string]any{
		"contents":         []map[string]any{{"role": "user", "parts": parts}},
		"generationConfig": map[string]any{"responseModalities": []string{"TEXT", "IMAGE"}},
	}
	gemini := config
	if strings.TrimSpace(gemini.Extra[ExtraAuthHeader]) == "" {
		gemini.Extra = cloneExtra(config.Extra)
		gemini.Extra[ExtraAuthHeader] = "x-goog-api-key"
	}
	target := base + "/models/" + url.PathEscape(model) + ":generateContent"
	raw, err := c.sendJSON(ctx, gemini, target, payload)
	if err != nil {
		return ImageResult{}, err
	}
	var answer struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text       string `json:"text"`
					InlineData *struct {
						MimeType string `json:"mimeType"`
						Data     string `json:"data"`
					} `json:"inlineData"`
					InlineDataSnake *struct {
						MimeType string `json:"mime_type"`
						Data     string `json:"data"`
					} `json:"inline_data"`
				} `json:"parts"`
			} `json:"content"`
			FinishReason string `json:"finishReason"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return ImageResult{}, fmt.Errorf("ungültige Antwort: %w", err)
	}
	var text []string
	for _, candidate := range answer.Candidates {
		for _, part := range candidate.Content.Parts {
			inline := part.InlineData
			if inline == nil && part.InlineDataSnake != nil {
				inline = &struct {
					MimeType string `json:"mimeType"`
					Data     string `json:"data"`
				}{part.InlineDataSnake.MimeType, part.InlineDataSnake.Data}
			}
			if inline != nil && inline.Data != "" {
				data, err := base64.StdEncoding.DecodeString(inline.Data)
				if err != nil {
					return ImageResult{}, fmt.Errorf("ungültige Bilddaten: %w", err)
				}
				return ImageResult{Data: data, MimeType: inline.MimeType, Text: strings.Join(text, " ")}, nil
			}
			if part.Text != "" {
				text = append(text, part.Text)
			}
		}
		if candidate.FinishReason != "" && candidate.FinishReason != "STOP" {
			text = append(text, "("+candidate.FinishReason+")")
		}
	}
	return ImageResult{Text: strings.Join(text, " ")}, nil
}

func cloneExtra(extra map[string]string) map[string]string {
	out := make(map[string]string, len(extra)+1)
	for key, value := range extra {
		out[key] = value
	}
	return out
}

// --- Chat style: image in, image out (OpenRouter) -------------------------

func (c *HTTPClient) editChat(ctx context.Context, config Config, request ImageEdit) (ImageResult, error) {
	content := []map[string]any{
		{"type": "text", "text": request.Prompt},
		{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(request.Image)}},
	}
	if len(request.Marked) > 0 {
		content = append(content, map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(request.Marked)}})
	}
	payload := map[string]any{
		"model":      config.Model,
		"messages":   []map[string]any{{"role": "user", "content": content}},
		"modalities": []string{"image", "text"},
		"stream":     false,
	}
	raw, err := c.sendJSON(ctx, config, endpoint(config, config.Extra[ExtraChatPath], "/chat/completions"), payload)
	if err != nil {
		return ImageResult{}, err
	}
	var answer struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
				Images  []struct {
					ImageURL struct {
						URL string `json:"url"`
					} `json:"image_url"`
				} `json:"images"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return ImageResult{}, fmt.Errorf("ungültige Antwort: %w", err)
	}
	var text []string
	for _, choice := range answer.Choices {
		for _, image := range choice.Message.Images {
			if image.ImageURL.URL != "" {
				result, err := c.fetchImage(ctx, config, image.ImageURL.URL)
				if err != nil {
					return ImageResult{}, err
				}
				return result, nil
			}
		}
		var plain string
		if json.Unmarshal(choice.Message.Content, &plain) == nil && plain != "" {
			text = append(text, plain)
		}
	}
	return ImageResult{Text: strings.Join(text, " ")}, nil
}

// parseDataURL decodes a base64 data URL (data:image/png;base64,…).
func parseDataURL(raw string) ([]byte, string, bool) {
	rest, ok := strings.CutPrefix(raw, "data:")
	if !ok {
		return nil, "", false
	}
	meta, encoded, ok := strings.Cut(rest, ",")
	if !ok || !strings.HasSuffix(meta, ";base64") {
		return nil, "", false
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, "", false
	}
	return data, strings.TrimSuffix(meta, ";base64"), true
}

// sendJSON posts a JSON payload with a large response limit (images).
func (c *HTTPClient) sendJSON(ctx context.Context, config Config, target string, payload any) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("invalid request: %w", err)
	}
	return c.sendRaw(ctx, config, http.MethodPost, target, "application/json", bytes.NewReader(raw), maxImageResponse)
}

package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// statusError is an answer outside 2xx. Its text says what the status
// means for the person at the screen, followed by the provider's own words.
type statusError struct {
	Code int
	Text string
}

func newStatusError(code int, body []byte) *statusError {
	return &statusError{Code: code, Text: shorten(providerMessage(body), 300)}
}

func (e *statusError) Error() string {
	message := statusHint(e.Code, e.Text)
	if e.Text != "" {
		message += " – provider answer: " + e.Text
	}
	return message
}

func statusHint(code int, text string) string {
	lower := strings.ToLower(text)
	quota := strings.Contains(lower, "quota") || strings.Contains(lower, "billing") || strings.Contains(lower, "credit")
	switch {
	case code == http.StatusPaymentRequired, code == http.StatusTooManyRequests && quota:
		return fmt.Sprintf("API key quota used up or model not included in the plan (%d). Check billing and limits at the provider or set up another provider", code)
	case code == http.StatusTooManyRequests:
		return "too many requests in a short time (429). Please wait a moment and try again"
	case code == http.StatusUnauthorized:
		return "API key is missing or invalid (401)"
	case code == http.StatusForbidden:
		return "access denied (403). The API key may not use this model or API"
	case code == http.StatusNotFound:
		return "model or address not found (404). Check model name and base URL"
	case code >= 500:
		return fmt.Sprintf("provider currently disrupted or overloaded (%d). Please try again later", code)
	}
	return fmt.Sprintf("request rejected (%d)", code)
}

// providerMessage takes the message out of the usual error shapes:
// {"error":{"message"}}, {"error":"…"}, {"message"}, {"detail"}, and the
// same in a list (Gemini's OpenAI endpoint). Other bodies stay as they are.
func providerMessage(body []byte) string {
	var list []json.RawMessage
	if json.Unmarshal(body, &list) == nil && len(list) > 0 {
		body = list[0]
	}
	var answer struct {
		Error   json.RawMessage `json:"error"`
		Message json.RawMessage `json:"message"`
		Detail  json.RawMessage `json:"detail"`
	}
	if json.Unmarshal(body, &answer) == nil {
		var nested struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(answer.Error, &nested) == nil && strings.TrimSpace(nested.Message) != "" {
			return oneLine(nested.Message)
		}
		for _, raw := range []json.RawMessage{answer.Error, answer.Message, answer.Detail} {
			var text string
			if json.Unmarshal(raw, &text) == nil && strings.TrimSpace(text) != "" {
				return oneLine(text)
			}
		}
	}
	return oneLine(string(body))
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

func shorten(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

// HTTPStatus lets callers classify failures without forwarding provider bodies.
func (e *statusError) HTTPStatus() int { return e.Code }

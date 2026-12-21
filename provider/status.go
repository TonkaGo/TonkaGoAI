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
		message += " – Antwort des Anbieters: " + e.Text
	}
	return message
}

func statusHint(code int, text string) string {
	lower := strings.ToLower(text)
	quota := strings.Contains(lower, "quota") || strings.Contains(lower, "billing") || strings.Contains(lower, "credit")
	switch {
	case code == http.StatusPaymentRequired, code == http.StatusTooManyRequests && quota:
		return fmt.Sprintf("Kontingent des API-Keys aufgebraucht oder Modell im Tarif nicht enthalten (%d). Abrechnung und Limits beim Anbieter prüfen oder einen anderen Anbieter einrichten", code)
	case code == http.StatusTooManyRequests:
		return "zu viele Anfragen in kurzer Zeit (429). Bitte kurz warten und erneut versuchen"
	case code == http.StatusUnauthorized:
		return "API-Key fehlt oder ist ungültig (401)"
	case code == http.StatusForbidden:
		return "Zugriff verweigert (403). Der API-Key darf dieses Modell oder diese API nicht nutzen"
	case code == http.StatusNotFound:
		return "Modell oder Adresse nicht gefunden (404). Modellname und Basis-URL prüfen"
	case code >= 500:
		return fmt.Sprintf("Anbieter derzeit gestört oder überlastet (%d). Bitte später erneut versuchen", code)
	}
	return fmt.Sprintf("Anfrage abgelehnt (%d)", code)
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

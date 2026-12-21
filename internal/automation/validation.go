package automation

import (
	"strings"
)

// forbiddenAutomationTokens lists substrings that must never appear in
// a node type or parameter key: automations may not touch user
// accounts, login data, passwords or roles — connecting the bundle to
// the identity surface is strictly forbidden, however a node is named.
var forbiddenAutomationTokens = []string{
	"user", "password", "passwd", "pwd", "credential", "login",
	"role", "permission", "auth", "session", "token_", "api_key", "apikey", "secret",
}

func automationForbidden(s string) bool {
	lower := strings.ToLower(s)
	for _, token := range forbiddenAutomationTokens {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

// MinWebhookTokenLength is the shortest accepted webhook token, both at
// save time and here, so a webhook flow can never be triggered with a
// guessable secret.
const MinWebhookTokenLength = 32

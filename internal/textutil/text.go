package textutil

import (
	"html"
	"regexp"
	"strings"
)

// MessageError carries a user-facing catalog message. Preserve punctuation
// and case so the same key can be translated in the reader's language.
type MessageError string

func (m MessageError) Error() string { return string(m) }

func TruncateRunes(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}

var htmlTagPattern = regexp.MustCompile(`<[^>]*>`)

// StripTags keeps the line breaks used by editable text fields.
func StripTags(s string) string { return html.UnescapeString(htmlTagPattern.ReplaceAllString(s, " ")) }

func HTMLToText(s string) string {
	text := StripTags(s)
	return strings.Join(strings.Fields(text), " ")
}

func TextToHTML(s string) string {
	var out strings.Builder
	for _, paragraph := range strings.Split(strings.TrimSpace(s), "\n\n") {
		paragraph = strings.TrimSpace(paragraph)
		if paragraph == "" {
			continue
		}
		if out.Len() > 0 {
			out.WriteString("\n")
		}
		out.WriteString("<p>")
		out.WriteString(html.EscapeString(paragraph))
		out.WriteString("</p>")
	}
	return out.String()
}

func FirstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

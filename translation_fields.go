package tonkagoai

import (
	"errors"
	"fmt"
	"golang.org/x/net/html"
	"io"
	"strings"
	"unicode"
)

// Only send visible strings. Keep IDs, URLs, settings and markup local.
func translateFields(data map[string]any, kind string, translate func(string) (string, error)) error {
	kind = strings.TrimPrefix(kind, "core/")
	switch kind {
	case "input", "textarea", "wysiwyg", "text", "block", "area", "areablock", "link", "image", "video", "gallery", "brick":
	default:
		return nil
	}
	var walk func(any) error
	walk = func(node any) error {
		switch v := node.(type) {
		case []any:
			for _, item := range v {
				if err := walk(item); err != nil {
					return err
				}
			}
		case map[string]any:
			for k, child := range v {
				switch k {
				case "data", "bricks", "items", "columns", "rows", "children", "areas", "slides", "blocks", "images", "content":
					if _, ok := child.(string); !ok {
						if err := walk(child); err != nil {
							return err
						}
						continue
					}
					if k != "content" {
						continue
					}
				case "text", "html", "title", "subtitle", "headline", "caption", "label", "alt", "description", "body", "buttonText", "placeholder":
				case "value":
					if kind != "input" && kind != "textarea" && kind != "wysiwyg" && kind != "text" {
						continue
					}
				default:
					continue
				}
				text, ok := child.(string)
				if !ok || strings.TrimSpace(text) == "" {
					continue
				}
				result, err := translateVisible(text, k == "html" || kind == "wysiwyg" || strings.Contains(text, "</"), translate)
				if err != nil {
					return err
				}
				v[k] = result
			}
		}
		return nil
	}
	return walk(data)
}

func translateVisible(input string, markup bool, translate func(string) (string, error)) (string, error) {
	part := func(text string) (string, error) {
		trimmed := strings.TrimSpace(text)
		if !strings.ContainsFunc(trimmed, unicode.IsLetter) {
			return text, nil
		}
		translated, err := translate(trimmed)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(translated) == "" {
			return "", fmt.Errorf("empty translation")
		}
		return strings.Replace(text, trimmed, strings.TrimSpace(translated), 1), nil
	}
	if !markup {
		return part(input)
	}
	var out strings.Builder
	z := html.NewTokenizer(strings.NewReader(input))
	skip := ""
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			if !errors.Is(z.Err(), io.EOF) {
				return "", z.Err()
			}
			return out.String(), nil
		}
		raw := string(z.Raw())
		if kind == html.StartTagToken || kind == html.EndTagToken {
			name, _ := z.TagName()
			switch string(name) {
			case "script", "style", "code", "pre":
				if kind == html.StartTagToken && skip == "" {
					skip = string(name)
				} else if kind == html.EndTagToken && skip == string(name) {
					skip = ""
				}
			}
		}
		if kind == html.TextToken && skip == "" {
			text, err := part(string(z.Text()))
			if err != nil {
				return "", err
			}
			out.WriteString(html.EscapeString(text))
		} else {
			out.WriteString(raw)
		}
	}
}

type translationFailures struct{ causes []error }

func (*translationFailures) Error() string { return "translation providers failed" }
func (e *translationFailures) summary(t func(string) string) string {
	reasons := []string{}
	for _, cause := range e.causes {
		var status interface{ HTTPStatus() int }
		reason := t("Provider unavailable. Check the connection, model and timeout.")
		if errors.As(cause, &status) {
			reason = fmt.Sprintf("HTTP %d", status.HTTPStatus())
		}
		reasons = append(reasons, reason)
	}
	return t("Translation provider failed.") + " " + strings.Join(reasons, ", ")
}

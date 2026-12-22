package tonkagoai

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/TonkaGo/TonkaGoAI/internal/automation"
)

// Runs, checks and errors keep their texts in English, already filled
// with values ("Page 12 published"). localize shows such a text in the
// language of the reader: it finds the catalog text with the same
// wording ("Page %d published") and fills its translation.
func localize(translate func(string) string, text string) string {
	return localizeDepth(translate, text, 0)
}

// messageSeparator joins the notes of several steps in one message.
const messageSeparator = " · "

func localizeDepth(translate func(string) string, text string, depth int) string {
	if text == "" || depth > 3 {
		return text
	}
	if translated := translate(text); translated != text {
		return translated
	}
	if strings.Contains(text, messageSeparator) {
		parts := strings.Split(text, messageSeparator)
		for i := range parts {
			parts[i] = localizeDepth(translate, parts[i], depth+1)
		}
		return strings.Join(parts, messageSeparator)
	}
	for _, pattern := range messagePatterns() {
		values := pattern.match.FindStringSubmatch(text)
		if values == nil {
			continue
		}
		format := translate(pattern.key)
		if format == pattern.key {
			return text
		}
		args := make([]any, len(values)-1)
		for i, value := range values[1:] {
			args[i] = localizeDepth(translate, value, depth+1)
		}
		return fmt.Sprintf(verb.ReplaceAllString(format, "%${1}s"), args...)
	}
	return text
}

type messagePattern struct {
	key     string
	literal int
	match   *regexp.Regexp
}

// verb matches the format verbs used in catalog texts, with an optional
// argument index for translations that need another order.
var verb = regexp.MustCompile(`%(\[\d+\])?[dsqvw]`)

// messagePatterns are the catalog texts with values, most specific first.
var messagePatterns = sync.OnceValue(func() []messagePattern {
	var out []messagePattern
	for _, catalog := range []map[string][4]string{adminLabels, automationLabels, messageLabels} {
		for key := range catalog {
			verbs := verb.FindAllString(key, -1)
			literals := verb.Split(key, -1)
			literal := len(strings.Trim(strings.Join(literals, ""), " :.()"))
			if len(verbs) == 0 || literal == 0 {
				continue
			}
			var expr strings.Builder
			expr.WriteString(`(?s)^`)
			for i, part := range literals {
				expr.WriteString(regexp.QuoteMeta(strings.ReplaceAll(part, "%%", "%")))
				if i == len(verbs) {
					break
				}
				switch verbs[i] {
				case "%d":
					expr.WriteString(`(-?\d+)`)
				case "%q":
					expr.WriteString(`(".*?")`)
				default:
					expr.WriteString(`(.+?)`)
				}
			}
			expr.WriteString(`$`)
			out = append(out, messagePattern{key: key, literal: literal, match: regexp.MustCompile(expr.String())})
		}
	}
	slices.SortFunc(out, func(a, b messagePattern) int {
		if a.literal != b.literal {
			return b.literal - a.literal
		}
		return strings.Compare(a.key, b.key)
	})
	return out
})

// localizeFlow translates the texts of a flow that the server wrote.
func localizeFlow(translate func(string) string, flow *automationFlow) {
	flow.Issue, flow.LastMessage = localize(translate, flow.Issue), localize(translate, flow.LastMessage)
}

// localizeRun translates the message of a run and of its steps.
func localizeRun(translate func(string) string, message *string, steps []runStep) {
	*message = localize(translate, *message)
	for i := range steps {
		steps[i].Message = localize(translate, steps[i].Message)
	}
}

// localNodeTypes returns the node catalog in the language of the reader.
func localNodeTypes(translate func(string) string) []automation.NodeType {
	out := slices.Clone(automation.NodeTypes)
	for i := range out {
		out[i].Label, out[i].Description = translate(out[i].Label), translate(out[i].Description)
		out[i].Params = slices.Clone(out[i].Params)
		for j := range out[i].Params {
			param := &out[i].Params[j]
			param.Label, param.Help = translate(param.Label), translate(param.Help)
			param.OptionNames = slices.Clone(param.OptionNames)
			for k := range param.OptionNames {
				param.OptionNames[k] = translate(param.OptionNames[k])
			}
		}
	}
	return out
}

// localTemplates returns the flow templates in the language of the
// reader. Prompts and subjects are translated too: they are a start for
// the user's own flow.
func localTemplates(translate func(string) string) []automation.Template {
	out := automation.Templates()
	for i := range out {
		out[i].Name, out[i].Description = translate(out[i].Name), translate(out[i].Description)
		for j := range out[i].Graph.Nodes {
			node := &out[i].Graph.Nodes[j]
			node.Name = translate(node.Name)
			for _, key := range []string{"prompt", "subject", "message"} {
				if text := node.Params[key]; text != "" {
					node.Params[key] = translate(text)
				}
			}
		}
	}
	return out
}

package tonkagoai

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Expressions: node params may contain {{ path | filter }} placeholders.
//
//	{{trigger.object.data.title}}   field of the triggering object
//	{{nodes.ki.text}}               output of the node with id "ki"
//	{{vars.status}}                 variable set by "Variablen setzen"
//	{{item.id}} / {{index}}         current element inside "Für jedes Element"
//	{{now.date}} / {{now.iso}}      current time
//
// Filters: upper, lower, trim, text (HTML to text), slug, json, length,
// first, last, join:", ", truncate:80, default:"x", urlencode, number.
//
// In JSON params (*_json, body) inserted strings are JSON-escaped, so
// "{\"title\": \"{{x}}\"}" stays valid JSON whatever x contains; maps,
// lists and numbers are inserted as JSON.

var exprPattern = regexp.MustCompile(`\{\{\s*(.*?)\s*\}\}`)

type exprScope map[string]any

// resolveString replaces every {{…}} in s. Unknown paths become "".
func resolveString(s string, scope exprScope, jsonMode bool) string {
	if !strings.Contains(s, "{{") {
		return s
	}
	return exprPattern.ReplaceAllStringFunc(s, func(match string) string {
		inner := exprPattern.FindStringSubmatch(match)[1]
		value := evalExpr(inner, scope)
		if jsonMode {
			return jsonFragment(value)
		}
		return stringify(value)
	})
}

// resolveValue returns the raw value when s is exactly one expression
// (lists stay lists), otherwise the resolved string.
func resolveValue(s string, scope exprScope) any {
	trimmed := strings.TrimSpace(s)
	if m := exprPattern.FindStringSubmatchIndex(trimmed); m != nil && m[0] == 0 && m[1] == len(trimmed) {
		return evalExpr(trimmed[m[2]:m[3]], scope)
	}
	return resolveString(s, scope, false)
}

func evalExpr(expr string, scope exprScope) any {
	parts := splitFilters(expr)
	value := lookupPath(scope, strings.TrimSpace(parts[0]))
	for _, filter := range parts[1:] {
		value = applyFilter(value, strings.TrimSpace(filter))
	}
	return value
}

// splitFilters splits on | outside of quotes.
func splitFilters(expr string) []string {
	var parts []string
	var current strings.Builder
	quote := rune(0)
	for _, r := range expr {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
			current.WriteRune(r)
		case r == '"' || r == '\'':
			quote = r
			current.WriteRune(r)
		case r == '|':
			parts = append(parts, current.String())
			current.Reset()
		default:
			current.WriteRune(r)
		}
	}
	return append(parts, current.String())
}

// lookupPath walks a dotted path through maps and lists. A quoted
// literal ("text" or 'text') or a number is returned as is.
func lookupPath(scope exprScope, path string) any {
	if path == "" {
		return nil
	}
	if (strings.HasPrefix(path, `"`) && strings.HasSuffix(path, `"`) || strings.HasPrefix(path, "'") && strings.HasSuffix(path, "'")) && len(path) >= 2 {
		return path[1 : len(path)-1]
	}
	if n, err := strconv.ParseFloat(path, 64); err == nil {
		return n
	}
	var current any = map[string]any(scope)
	for _, segment := range strings.Split(path, ".") {
		switch node := current.(type) {
		case map[string]any:
			current = node[segment]
		case exprScope:
			current = node[segment]
		case []any:
			i, err := strconv.Atoi(segment)
			if err != nil || i < 0 || i >= len(node) {
				return nil
			}
			current = node[i]
		case []map[string]any:
			i, err := strconv.Atoi(segment)
			if err != nil || i < 0 || i >= len(node) {
				return nil
			}
			current = node[i]
		default:
			return nil
		}
		if current == nil {
			return nil
		}
	}
	return current
}

func applyFilter(value any, filter string) any {
	name, arg, _ := strings.Cut(filter, ":")
	name = strings.TrimSpace(name)
	arg = strings.Trim(strings.TrimSpace(arg), `"'`)
	switch name {
	case "upper":
		return strings.ToUpper(stringify(value))
	case "lower":
		return strings.ToLower(stringify(value))
	case "trim":
		return strings.TrimSpace(stringify(value))
	case "text":
		return htmlToText(stringify(value))
	case "slug":
		return slugify(stringify(value))
	case "json":
		raw, _ := json.Marshal(value)
		return string(raw)
	case "length":
		switch v := value.(type) {
		case []any:
			return float64(len(v))
		case map[string]any:
			return float64(len(v))
		case nil:
			return float64(0)
		default:
			return float64(len([]rune(stringify(v))))
		}
	case "first", "last":
		list, ok := value.([]any)
		if !ok || len(list) == 0 {
			return nil
		}
		if name == "first" {
			return list[0]
		}
		return list[len(list)-1]
	case "join":
		list, ok := value.([]any)
		if !ok {
			return stringify(value)
		}
		sep := arg
		if sep == "" {
			sep = ", "
		}
		items := make([]string, 0, len(list))
		for _, item := range list {
			items = append(items, stringify(item))
		}
		return strings.Join(items, sep)
	case "truncate":
		n, err := strconv.Atoi(arg)
		if err != nil || n <= 0 {
			n = 100
		}
		runes := []rune(stringify(value))
		if len(runes) <= n {
			return string(runes)
		}
		return string(runes[:n]) + "…"
	case "default":
		if isEmptyValue(value) {
			return arg
		}
		return value
	case "urlencode":
		return url.QueryEscape(stringify(value))
	case "number":
		n, _ := toNumber(value)
		return n
	}
	return value
}

func isEmptyValue(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(t) == ""
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	case bool:
		return !t
	}
	return false
}

// stringify renders a value for text params: strings as is, numbers
// without trailing zeros, everything else as JSON.
func stringify(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case bool:
		return strconv.FormatBool(t)
	default:
		raw, err := json.Marshal(t)
		if err != nil {
			return fmt.Sprint(t)
		}
		return string(raw)
	}
}

// jsonFragment renders a value for a JSON param: strings JSON-escaped
// without the surrounding quotes, everything else as JSON.
func jsonFragment(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		raw, _ := json.Marshal(t)
		return string(raw[1 : len(raw)-1])
	default:
		raw, err := json.Marshal(t)
		if err != nil {
			return ""
		}
		return string(raw)
	}
}

func toNumber(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case bool:
		if t {
			return 1, true
		}
		return 0, true
	case string:
		n, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(t), ",", "."), 64)
		return n, err == nil
	}
	return 0, false
}

func slugify(s string) string {
	replacer := strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "Ä", "ae", "Ö", "oe", "Ü", "ue")
	s = strings.ToLower(replacer.Replace(s))
	var b strings.Builder
	dash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			// other scripts: drop accents we cannot map
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

// evalCondition implements the IF / filter operators.
func evalCondition(left any, operator string, right string, ignoreCase bool) (bool, error) {
	ls := stringify(left)
	rs := right
	if ignoreCase {
		ls = strings.ToLower(ls)
		rs = strings.ToLower(rs)
	}
	switch operator {
	case "", "equals":
		return ls == rs, nil
	case "not_equals":
		return ls != rs, nil
	case "contains":
		if list, ok := left.([]any); ok {
			for _, item := range list {
				s := stringify(item)
				if ignoreCase {
					s = strings.ToLower(s)
				}
				if s == rs {
					return true, nil
				}
			}
			return false, nil
		}
		return strings.Contains(ls, rs), nil
	case "not_contains":
		ok, err := evalCondition(left, "contains", right, ignoreCase)
		return !ok, err
	case "starts_with":
		return strings.HasPrefix(ls, rs), nil
	case "ends_with":
		return strings.HasSuffix(ls, rs), nil
	case "gt", "gte", "lt", "lte":
		ln, ok1 := toNumber(left)
		rn, ok2 := toNumber(right)
		if !ok1 || !ok2 {
			return false, nil
		}
		switch operator {
		case "gt":
			return ln > rn, nil
		case "gte":
			return ln >= rn, nil
		case "lt":
			return ln < rn, nil
		default:
			return ln <= rn, nil
		}
	case "empty":
		return isEmptyValue(left), nil
	case "not_empty":
		return !isEmptyValue(left), nil
	case "regex":
		if len(right) > 500 {
			return false, fmt.Errorf("Regex zu lang")
		}
		pattern := right
		if ignoreCase {
			pattern = "(?i)" + pattern
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return false, fmt.Errorf("Regex ungültig: %v", err)
		}
		return re.MatchString(stringify(left)), nil
	case "is_true":
		switch t := left.(type) {
		case bool:
			return t, nil
		default:
			s := strings.ToLower(strings.TrimSpace(stringify(t)))
			return s == "true" || s == "1" || s == "ja" || s == "yes", nil
		}
	}
	return false, fmt.Errorf("unbekannter Vergleich %q", operator)
}

// scopeKeys lists the top-level keys of a map (sorted) for messages.
func scopeKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

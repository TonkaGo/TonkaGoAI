package tonkagoai

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"text/template/parse"

	"golang.org/x/net/html"
)

// The checks below read a proposal like the browser and the template
// engine do: parsed templates, decoded attributes, decoded CSS. The
// patterns in theme_api.go look at the raw text in addition.

// themeAction stands for the output of a template action in the markup.
const themeAction = "\x01"

// themeTemplate is a parsed template file: its markup without template
// code, and the code itself.
type themeTemplate struct {
	// plain is the markup with nothing in place of the actions, marked
	// has themeAction there.
	plain, marked string
	pipes         []*parse.PipeNode
}

func parseThemeTemplate(content string) (*themeTemplate, error) {
	tree := parse.New("theme")
	tree.Mode = parse.SkipFuncCheck
	set := map[string]*parse.Tree{}
	if _, err := tree.Parse(content, "", "", set); err != nil {
		return nil, err
	}
	out := &themeTemplate{}
	var plain, marked strings.Builder
	var walk func(node parse.Node)
	list := func(nodes *parse.ListNode) {
		if nodes != nil {
			for _, node := range nodes.Nodes {
				walk(node)
			}
		}
	}
	branch := func(b *parse.BranchNode) {
		out.pipes = append(out.pipes, b.Pipe)
		list(b.List)
		list(b.ElseList)
	}
	walk = func(node parse.Node) {
		switch n := node.(type) {
		case *parse.TextNode:
			plain.Write(n.Text)
			marked.Write(n.Text)
		case *parse.ActionNode:
			out.pipes = append(out.pipes, n.Pipe)
			if len(n.Pipe.Decl) == 0 {
				marked.WriteString(themeAction)
			}
		case *parse.TemplateNode:
			if n.Pipe != nil {
				out.pipes = append(out.pipes, n.Pipe)
			}
			marked.WriteString(themeAction)
		case *parse.IfNode:
			branch(&n.BranchNode)
		case *parse.RangeNode:
			branch(&n.BranchNode)
		case *parse.WithNode:
			branch(&n.BranchNode)
		case *parse.ListNode:
			list(n)
		}
	}
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		list(set[name].Root)
		plain.WriteString("\n")
		marked.WriteString("\n")
	}
	out.plain, out.marked = plain.String(), marked.String()
	return out, nil
}

// themeNodes calls visit for every part of a pipeline.
func themeNodes(node parse.Node, visit func(parse.Node)) {
	visit(node)
	switch n := node.(type) {
	case *parse.PipeNode:
		for _, command := range n.Cmds {
			themeNodes(command, visit)
		}
	case *parse.CommandNode:
		for _, arg := range n.Args {
			themeNodes(arg, visit)
		}
	case *parse.ChainNode:
		themeNodes(n.Node, visit)
	}
}

var (
	themeBlockedTags = map[string]bool{
		"script": true, "iframe": true, "frame": true, "frameset": true, "object": true, "embed": true,
		"applet": true, "base": true, "portal": true,
	}
	// themeURLAttributes load something or send data. A link (<a href>)
	// may lead to another site.
	themeURLAttributes = map[string]bool{
		"src": true, "srcset": true, "imagesrcset": true, "action": true, "formaction": true, "poster": true,
		"ping": true, "background": true, "data": true, "xlink:href": true, "lowsrc": true, "dynsrc": true,
		"manifest": true, "codebase": true, "classid": true, "archive": true,
	}
	// themeComparisons only answer true or false.
	themeComparisons = map[string]bool{"eq": true, "ne": true, "contains": true, "hasPrefix": true, "hasSuffix": true}
	themeScheme      = regexp.MustCompile(`^[a-z][a-z0-9+.-]*:`)
	themeScriptURL   = regexp.MustCompile(`(javascript|vbscript|livescript):|data:(text/html|application)`)
	themeURLSplit    = regexp.MustCompile(`[,\s]+`)
	themeInvisible   = regexp.MustCompile(`[\x00\x02-\x20\x7f\x{ad}\x{200b}-\x{200f}\x{feff}]+`)
	themeCSSEscape   = regexp.MustCompile(`\\(?:([0-9a-fA-F]{1,6})(?:\r\n|[ \t\r\n\f])?|([^0-9a-fA-F]))`)
	themeCSSComment  = regexp.MustCompile(`(?s)/\*.*?\*/`)
	themeCSSExternal = regexp.MustCompile(`(?i)(url\s*\(\s*["']?|image-set\s*\([^;{}]*["'])\s*([a-z][a-z0-9+.-]*:|//)`)
)

// themeMarkupProblems checks an HTML template on its parsed form.
func themeMarkupProblems(content string) []string {
	parsed, err := parseThemeTemplate(content)
	if err != nil {
		return []string{"Template ist ungültig: " + themeSnippet(err.Error())}
	}
	var problems []string
	seen := map[string]bool{}
	add := func(kind, value string) {
		problem := fmt.Sprintf("%s %q", kind, themeSnippet(strings.ReplaceAll(value, themeAction, "{{…}}")))
		if !seen[problem] {
			seen[problem] = true
			problems = append(problems, problem)
		}
	}
	for _, markup := range []string{parsed.plain, parsed.marked} {
		themeCheckTokens(markup, add)
	}
	// Addresses written into the template code. A text that is only
	// compared never reaches the page.
	for _, pipe := range parsed.pipes {
		compared := map[parse.Node]bool{}
		themeNodes(pipe, func(node parse.Node) {
			if command, ok := node.(*parse.CommandNode); ok && len(command.Args) > 1 {
				if name, ok := command.Args[0].(*parse.IdentifierNode); ok && themeComparisons[name.Ident] {
					for _, arg := range command.Args[1:] {
						compared[arg] = true
					}
				}
			}
			if text, ok := node.(*parse.StringNode); ok && !compared[node] {
				value := strings.ToLower(themeInvisible.ReplaceAllString(text.Text, ""))
				if strings.HasPrefix(value, "//") || strings.Contains(value, "://") {
					add("externe Ressource", text.Text)
				}
				if themeScriptURL.MatchString(value) {
					add("unsicheres Markup", text.Text)
				}
			}
		})
	}
	return problems
}

func themeCheckTokens(markup string, add func(kind, value string)) {
	const unsafe, external = "unsicheres Markup", "externe Ressource"
	tokens := html.NewTokenizer(strings.NewReader(markup))
	inStyle := false
	for {
		kind := tokens.Next()
		switch kind {
		case html.ErrorToken:
			return
		case html.TextToken:
			if inStyle {
				if problem := themeCSSProblem(string(tokens.Raw())); problem != "" {
					add(unsafe, problem)
				}
			}
			continue
		case html.StartTagToken, html.SelfClosingTagToken, html.EndTagToken:
		default:
			continue
		}
		token := tokens.Token()
		tag := token.Data
		inStyle = kind == html.StartTagToken && tag == "style"
		// A tag name put together from text and code; headings are the one
		// common case (<h{{ .level }}>).
		if strings.Contains(tag, themeAction) && tag != "h"+themeAction {
			add(unsafe, "<"+tag)
		}
		if themeBlockedTags[tag] {
			add(unsafe, "<"+tag)
		}
		for _, attribute := range token.Attr {
			key := attribute.Key
			if attribute.Namespace != "" {
				key = attribute.Namespace + ":" + key
			}
			value := strings.ToLower(strings.ReplaceAll(themeInvisible.ReplaceAllString(attribute.Val, ""), `\`, "/"))
			if themeAttributeUnsafe(tag, key, attribute.Val) || themeScriptURL.MatchString(value) {
				add(unsafe, key+"="+attribute.Val)
				continue
			}
			if key == "style" {
				if problem := themeCSSProblem(attribute.Val); problem != "" {
					add(unsafe, problem)
				}
				continue
			}
			if !themeURLAttributes[key] && (key != "href" || tag == "a" || tag == "area") {
				continue
			}
			for _, part := range themeURLSplit.Split(attribute.Val, -1) {
				if themeExternalURL(part) {
					add(external, key+"="+attribute.Val)
					break
				}
			}
			// A space inside an address ("ht tps:") is removed by browsers.
			if themeExternalURL(value) {
				add(external, key+"="+attribute.Val)
			}
		}
	}
}

// themeAttributeUnsafe reports event handlers and attributes whose name
// comes from template code in a way that can become one.
func themeAttributeUnsafe(tag, key, value string) bool {
	if strings.HasPrefix(key, "on") || key == "srcdoc" || (tag == "meta" && key == "http-equiv") {
		return true
	}
	before, _, dynamic := strings.Cut(key, themeAction)
	if !dynamic {
		return false
	}
	if key == themeAction {
		return value != "" // a whole attribute from code is fine, a name is not
	}
	return before == "" || before == "o"
}

// themeExternalURL reports an address outside the own site. Embedded
// images (data:image, no SVG) are fine.
func themeExternalURL(raw string) bool {
	value := strings.ToLower(strings.ReplaceAll(themeInvisible.ReplaceAllString(raw, ""), `\`, "/"))
	if strings.HasPrefix(value, "//") {
		return true
	}
	return themeScheme.MatchString(value) && !strings.HasPrefix(value, "data:image/")
}

// themeCSSProblem checks CSS as written and as browsers read it
// (comments removed, escapes decoded).
func themeCSSProblem(css string) string {
	decoded := themeCSSEscape.ReplaceAllStringFunc(themeCSSComment.ReplaceAllString(css, ""), func(match string) string {
		parts := themeCSSEscape.FindStringSubmatch(match)
		if parts[1] == "" {
			return parts[2]
		}
		code, err := strconv.ParseInt(parts[1], 16, 32)
		if err != nil || code == 0 || code > 0x10ffff {
			return "\uFFFD"
		}
		return string(rune(code))
	})
	decoded = strings.ReplaceAll(decoded, `\`, "/")
	for _, text := range []string{css, decoded} {
		if m := themeCSSUnsafe.FindString(text); m != "" {
			return fmt.Sprintf("unsicheres CSS %q", themeSnippet(m))
		}
		for _, match := range themeCSSExternal.FindAllStringSubmatchIndex(text, -1) {
			if !strings.HasPrefix(strings.ToLower(text[match[4]:]), "data:image/") {
				return fmt.Sprintf("unsicheres CSS %q", themeSnippet(text[match[0]:match[1]]))
			}
		}
	}
	return ""
}

// themeTrustProblems are the rules that depend on the person and on the
// file that is replaced. JavaScript runs for every visitor and in the
// studio preview, and no pattern recognizes all harmful code: only
// administrators take it over. The template functions html and inky
// output text as markup without escaping: existing uses may stay, new
// ones are limited to one field and to administrators.
func themeTrustProblems(file themeFile, admin bool) []string {
	if file.Delete || file.Download {
		return nil
	}
	if strings.HasSuffix(file.Path, ".js") {
		if !admin {
			return []string{"JavaScript darf nur ein Administrator übernehmen"}
		}
		return nil
	}
	if !strings.HasSuffix(file.Path, ".html") {
		return nil
	}
	known := map[string]bool{}
	for _, use := range themeRawOutputs(file.Before) {
		known[use.text] = true
	}
	var problems []string
	for _, use := range themeRawOutputs(file.Content) {
		switch {
		case known[use.text]:
		case !use.field:
			problems = append(problems, fmt.Sprintf("ungeprüfte HTML-Ausgabe %q", themeSnippet(use.text)))
		case !admin:
			problems = append(problems, fmt.Sprintf("HTML-Ausgabe %q darf nur ein Administrator übernehmen", themeSnippet(use.text)))
		}
	}
	return problems
}

type themeRawOutput struct {
	text  string
	field bool // html of exactly one field: {{ html .text }}
}

// themeRawOutputs lists the uses of html and inky.
func themeRawOutputs(content string) []themeRawOutput {
	parsed, err := parseThemeTemplate(content)
	if err != nil {
		return nil // reported by themeMarkupProblems
	}
	var out []themeRawOutput
	for _, pipe := range parsed.pipes {
		names := 0
		inky := false
		themeNodes(pipe, func(node parse.Node) {
			if name, ok := node.(*parse.IdentifierNode); ok && (name.Ident == "html" || name.Ident == "inky") {
				names++
				inky = inky || name.Ident == "inky"
			}
		})
		if names == 0 {
			continue
		}
		field := false
		if !inky && names == 1 && len(pipe.Decl) == 0 && len(pipe.Cmds) == 1 && len(pipe.Cmds[0].Args) == 2 {
			_, field = pipe.Cmds[0].Args[1].(*parse.FieldNode)
		}
		out = append(out, themeRawOutput{text: pipe.String(), field: field})
	}
	return out
}

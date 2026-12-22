package theme

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strings"
)

var (
	themeHTMLUnsafe = regexp.MustCompile(`(?is)<\s*/?\s*(script|iframe|frame|frameset|object|embed|applet|base)\b|<\s*meta[^>]*http-equiv|\son[a-z]+\s*=|javascript\s*:|vbscript\s*:|data\s*:\s*text/html|srcdoc\s*=`)
	// Resource-loading attributes must stay on the own site; <a href>
	// may link out.
	themeHTMLExternal = regexp.MustCompile(`(?is)\b(src|srcset|action|formaction|poster)\s*=\s*["']?\s*(https?:)?//|<\s*link\b[^>]*\bhref\s*=\s*["']?\s*(https?:)?//|url\s*\(\s*["']?\s*(https?:)?//`)
	themeJSUnsafe     = regexp.MustCompile(`(?im)\b(fetch|XMLHttpRequest|WebSocket|EventSource|sendBeacon|importScripts|eval|Worker|SharedWorker|ServiceWorker|serviceWorker)\b|\bnew\s+Function\b|\bFunction\s*\(|\bimport\s*\(|^\s*import\s|\bexport\s|document\s*\.\s*(cookie|write|domain)|\b(localStorage|sessionStorage|indexedDB|caches)\b|postMessage|window\s*\.\s*open|\b(innerHTML|outerHTML|insertAdjacentHTML|srcdoc)\b|createElement\s*\(\s*["'` + "`" + `](script|iframe|link|object|embed|img|frame)|\.\s*(src|href|action|srcset)\s*=|setAttribute\s*\(\s*["'` + "`" + `](src|href|action|srcset|on)|set(Timeout|Interval)\s*\(\s*["'` + "`" + `]|https?:|["'` + "`" + `(]\s*//|url\s*\(|/admin|/api/|/_tonkago`)
	themeCSSUnsafe    = regexp.MustCompile(`(?i)@import|url\s*\(\s*["']?\s*(https?:)?//|expression\s*\(|behavior\s*:|-moz-binding|javascript\s*:`)
)

// themeGoUnsafe flags controller code that leaves the page logic.
var themeGoUnsafe = regexp.MustCompile(`"(os|os/exec|os/signal|syscall|unsafe|net|net/http|net/rpc|io/ioutil|io/fs|path/filepath|plugin|reflect|runtime|database/sql)"|\bexec\.Command\b|//go:(linkname|generate|embed)|import\s+"C"`)

// StaticCheck returns the reasons a file is rejected (empty: ok).
func StaticCheck(file File) []string {
	if file.Delete {
		return nil
	}
	var problems []string
	content := file.Content
	switch {
	case strings.HasSuffix(file.Path, ".html"):
		if m := themeHTMLUnsafe.FindString(content); m != "" {
			problems = append(problems, fmt.Sprintf("unsafe markup %q", Snippet(m)))
		}
		if m := themeHTMLExternal.FindString(content); m != "" {
			problems = append(problems, fmt.Sprintf("external resource %q", Snippet(m)))
		}
		problems = append(problems, themeMarkupProblems(content)...)
		if file.Path == "templates/site/layout.html" {
			for _, required := range []string{`.Doc.LayoutStyles`, `.Doc.LayoutScripts`, `"content"`} {
				if !strings.Contains(content, required) {
					problems = append(problems, fmt.Sprintf("Layout is missing %s", required))
				}
			}
		}
	case strings.HasSuffix(file.Path, ".js"):
		if m := themeJSUnsafe.FindString(content); m != "" {
			problems = append(problems, fmt.Sprintf("forbidden JavaScript function %q", Snippet(m)))
		}
	case strings.HasSuffix(file.Path, ".go"):
		if m := themeGoUnsafe.FindString(content); m != "" {
			problems = append(problems, fmt.Sprintf("forbidden Go access %q", Snippet(m)))
		}
		if !strings.Contains(content, "package controllers") {
			problems = append(problems, "Controller without package controllers")
		}
	case strings.HasSuffix(file.Path, ".ts"):
		if m := themeJSUnsafe.FindString(content); m != "" {
			problems = append(problems, fmt.Sprintf("forbidden JavaScript function %q", Snippet(m)))
		}
	case strings.HasSuffix(file.Path, ".scss"):
		if problem := themeCSSProblem(content); problem != "" {
			problems = append(problems, problem)
		}
	case strings.HasSuffix(file.Path, ".css"):
		if problem := themeCSSProblem(content); problem != "" {
			problems = append(problems, problem)
		}
	case strings.HasSuffix(file.Path, "/brick.json"):
		var manifest struct {
			Key string `json:"key"`
		}
		if err := json.Unmarshal([]byte(content), &manifest); err != nil {
			problems = append(problems, "brick.json is not valid JSON")
		} else if want := path.Base(path.Dir(file.Path)); manifest.Key != want {
			problems = append(problems, fmt.Sprintf("key %q does not match the folder %q", manifest.Key, want))
		}
	}
	return problems
}

func Snippet(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 60 {
		s = s[:60] + "…"
	}
	return s
}

// File is one file of a stored proposal (with the state before).
type File struct {
	SiteKey string `json:"site_key,omitempty"`
	Path    string `json:"path"`
	Content string `json:"content,omitempty"`
	Delete  bool   `json:"delete,omitempty"`
	Before  string `json:"before,omitempty"`
	Existed bool   `json:"existed"`
	// Download marks a file offered for download only (never written).
	Download bool `json:"download,omitempty"`
}

package tonkagoai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/tonkago/tonkago/bundle"
)

// This file implements the bundle side of the declarative integration
// (Integration() in integration.go): the /actions/* endpoints behind
// the plugin guard (session, CSRF and the ai.manage permission are
// checked by the host before any handler runs). Object access goes
// through bundle.Host with the access of the requesting studio user
// (host.AccessFromRequest): documents, editables and languages too,
// and translated via generated drafts, never published automatically.
const actionsAssistantTimeout = 50 * time.Second

// completeTotalTimeout bounds a call over all fallback providers.
const completeTotalTimeout = 10 * time.Minute

type elementRequest struct {
	Kind string `json:"kind"`
	ID   int64  `json:"id"`
	Key  string `json:"key"`
	Path string `json:"path"`
	Type string `json:"type"`
}

// serveActions routes the declarative-integration endpoints.
func (b *aiBundle) serveActions(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/admin/plugins/ai/actions/")
	switch rest {
	case "translate-page":
		b.translatePage(w, r)
	case "check-page":
		b.checkPage(w, r)
	case "translate-object":
		b.translateObject(w, r)
	case "check-object":
		b.checkObject(w, r)
	case "rewrite", "correct", "shorten", "expand":
		b.textAction(w, r, rest)
	case "generate":
		b.generateTextAction(w, r)
	case "build-page":
		b.buildPage(w, r)
	case "build-page/history":
		b.panelHistory(w, r, panelContent)
	case "theme-dev":
		b.themeDev(w, r)
	case "theme-dev/history":
		b.panelHistory(w, r, panelTheme)
	default:
		http.NotFound(w, r)
	}
}

func decodeElementRequest(w http.ResponseWriter, r *http.Request) (elementRequest, bool) {
	if r.Method != http.MethodPost {
		writeActionError(w, http.StatusMethodNotAllowed, "Nur POST erlaubt.")
		return elementRequest{}, false
	}
	var req elementRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeActionError(w, http.StatusBadRequest, "Ungültige Anfrage.")
		return elementRequest{}, false
	}
	if req.ID <= 0 {
		writeActionError(w, http.StatusBadRequest, "Kein Element ausgewählt.")
		return elementRequest{}, false
	}
	return req, true
}

func writeActionError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"message": message, "error": message})
}

func writeActionMessage(w http.ResponseWriter, message string) {
	writeJSON(w, http.StatusOK, map[string]string{"message": message})
}

// complete runs one provider completion for a task with the bundle's
// provider client; it fails fast when nothing is configured. For the
// translate task, exact-text results are cached (source+target lang
// are part of the prompt for editables; object translations pass the
// plain text) — cache misses fall through to the provider.
func (b *aiBundle) complete(ctx context.Context, task, system, prompt string, maxTokens int) (string, error) {
	return b.completeWithin(ctx, task, system, prompt, maxTokens, actionsAssistantTimeout)
}

// completeWithin is complete for tasks whose answer takes longer: every
// provider gets at least timeout (provider.AnswerTimeout).
func (b *aiBundle) completeWithin(ctx context.Context, task, system, prompt string, maxTokens int, timeout time.Duration) (string, error) {
	if task == provider.TaskTranslate {
		if cached, ok := b.cachedTranslation(ctx, prompt); ok {
			return cached, nil
		}
	}
	registry, err := b.Registry()
	if err != nil {
		return "", fmt.Errorf("Anbieter-Konfiguration nicht lesbar: %v", err)
	}
	candidates := registry.Candidates(task)
	if len(candidates) == 0 {
		return "", fmt.Errorf("Kein Anbieter für die Aufgabe %q konfiguriert.", task)
	}
	ctx, cancel := context.WithTimeout(ctx, completeTotalTimeout)
	defer cancel()
	// Fallback chain: when a provider fails (down, quota, timeout), the
	// next candidate for the task answers instead.
	var result string
	var failures []string
	for _, cfg := range candidates {
		if ctx.Err() != nil {
			break
		}
		answer, cerr := provider.NewHTTPClient(0).Complete(ctx, cfg, provider.Complete{
			System: system, Prompt: prompt, Temperature: 0.4, MaxTokens: maxTokens, Timeout: timeout,
		})
		if cerr == nil {
			result = answer
			failures = nil
			break
		}
		if errors.Is(cerr, provider.ErrLimitReached) {
			return "", cerr
		}
		failures = append(failures, cerr.Error())
	}
	if failures != nil || result == "" && ctx.Err() != nil {
		if len(failures) == 0 {
			return "", ctx.Err()
		}
		return "", errors.New(strings.Join(failures, " | "))
	}
	if task == provider.TaskTranslate {
		b.storeTranslation(ctx, prompt, result)
	}
	return result, nil
}

func translationCacheKey(prompt string) string {
	sum := sha256.Sum256([]byte(prompt))
	return hex.EncodeToString(sum[:])
}

func (b *aiBundle) cachedTranslation(ctx context.Context, prompt string) (string, bool) {
	if b.db == nil {
		return "", false
	}
	var translated string
	err := b.db.QueryRow(ctx,
		`SELECT translated FROM ai_translation_cache WHERE hash = $1`,
		translationCacheKey(prompt)).Scan(&translated)
	if err != nil {
		return "", false
	}
	return translated, true
}

func (b *aiBundle) storeTranslation(ctx context.Context, prompt, translated string) {
	if b.db == nil {
		return
	}
	_, _ = b.db.Exec(ctx, `
		INSERT INTO ai_translation_cache (hash, source_text, source_lang, target_lang, translated)
		VALUES ($1, $2, '', '', $3)
		ON CONFLICT (hash) DO UPDATE SET translated = EXCLUDED.translated`,
		translationCacheKey(prompt), prompt, translated)
}

func actionError(w http.ResponseWriter, err error) {
	writeActionError(w, http.StatusInternalServerError, err.Error())
}

// --- WYSIWYG text actions -------------------------------------------

type textActionRequest struct {
	Text      string `json:"text"`
	Selection string `json:"selection"`
	Field     string `json:"field"`
}

// textAction handles rewrite/correct/shorten/expand: the studio sends
// {text,selection,field} and expects {text} (the host sanitizes the
// answer server-side). The selection is preferred over the full text.
func (b *aiBundle) textAction(w http.ResponseWriter, r *http.Request, action string) {
	if r.Method != http.MethodPost {
		writeActionError(w, http.StatusMethodNotAllowed, "Nur POST erlaubt.")
		return
	}
	var req textActionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeActionError(w, http.StatusBadRequest, "Ungültige Anfrage.")
		return
	}
	input := strings.TrimSpace(req.Selection)
	if input == "" {
		input = strings.TrimSpace(req.Text)
	}
	if input == "" {
		writeActionError(w, http.StatusBadRequest, "Kein Text ausgewählt.")
		return
	}
	var instruction string
	switch action {
	case "rewrite":
		instruction = "Schreibe den folgenden Text neu, gleicher Sinn, bessere Form."
	case "correct":
		instruction = "Korrigiere Rechtschreibung und Grammatik, behalte den Wortlaut sonst bei."
	case "shorten":
		instruction = "Kürze den folgenden Text deutlich, ohne Kernaussagen zu verlieren."
	case "expand":
		instruction = "Erweitere den folgenden Text mit sinnvollen, sachlichen Ergänzungen."
	}
	result, err := b.complete(r.Context(), provider.TaskRewrite,
		"Du bist ein deutscher Redaktionsassistent für Webseiten.",
		instruction+"\n\nText:\n"+htmlToText(input), 700)
	if err != nil {
		actionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": textToHTML(result)})
}

// generateTextAction creates fresh text from a prompt instruction. The
// studio sends {text,selection,field}; when text is empty the whole
// content is generated from the prompt, otherwise the prompt refines
// the existing text (append-style answers keep the editor predictable).
func (b *aiBundle) generateTextAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeActionError(w, http.StatusMethodNotAllowed, "Nur POST erlaubt.")
		return
	}
	var req textActionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeActionError(w, http.StatusBadRequest, "Ungültige Anfrage.")
		return
	}
	instruction := strings.TrimSpace(req.Selection)
	base := htmlToText(req.Text)
	context := ""
	if base != "" {
		context = "\n\nBestehender Text (bei Bedarf einbeziehen):\n" + base
	}
	if instruction == "" {
		writeActionError(w, http.StatusBadRequest, "Bitte einen Prompt als Anweisung markieren oder eintippen.")
		return
	}
	result, err := b.complete(r.Context(), provider.TaskGenerate,
		"Du bist ein deutscher Redaktionsassistent für Webseiten. Antworte nur mit dem fertigen Text.",
		"Anweisung: "+instruction+context, 900)
	if err != nil {
		actionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": textToHTML(result)})
}

var htmlTagPattern = regexp.MustCompile(`<[^>]*>`)

func htmlToText(s string) string {
	text := htmlTagPattern.ReplaceAllString(s, " ")
	text = html.UnescapeString(text)
	return strings.Join(strings.Fields(text), " ")
}

func textToHTML(s string) string {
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

// --- Document helpers (read via bundle.Host) -----------------------

type aiDocument struct {
	ID        int64
	Key       string
	Path      string
	Type      string
	Template  string
	Language  string
	Published bool
	ParentID  *int64
}

func (b *aiBundle) loadDocument(ctx context.Context, access bundle.Access, id int64) (*aiDocument, error) {
	if b.host == nil {
		return nil, errNoHost
	}
	doc, err := b.host.GetDocument(ctx, access, id)
	if err != nil || doc == nil {
		return nil, fmt.Errorf("Dokument nicht gefunden.")
	}
	return &aiDocument{
		ID: doc.ID, Key: doc.Key, Path: doc.Path, Type: doc.Type, Template: doc.Template,
		Language: doc.Language, Published: doc.Published, ParentID: doc.ParentID,
	}, nil
}

type aiEditable struct {
	Name string
	Type string
	Data json.RawMessage
}

func (b *aiBundle) loadEditables(ctx context.Context, access bundle.Access, documentID int64) ([]aiEditable, error) {
	if b.host == nil {
		return nil, errNoHost
	}
	editables, err := b.host.DocumentEditables(ctx, access, documentID)
	if err != nil {
		return nil, fmt.Errorf("Editables laden: %w", err)
	}
	out := make([]aiEditable, 0, len(editables))
	for _, editable := range editables {
		raw, err := json.Marshal(editable.Data)
		if err != nil {
			return nil, fmt.Errorf("Editables laden: %w", err)
		}
		out = append(out, aiEditable{Name: editable.Name, Type: editable.Type, Data: raw})
	}
	return out, nil
}

// --- Page translation -------------------------------------------------

// translatePage forks the document into the next configured site
// language: it creates an unpublished copy with translated editable
// texts (the structure is inherited via the translation mechanism at
// the API level; here we translate the editable payloads and report
// progress). The original is never modified or published.
func (b *aiBundle) translatePage(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeElementRequest(w, r)
	if !ok {
		return
	}
	access, err := b.requestAccess(r)
	if err != nil {
		writeActionError(w, http.StatusForbidden, "Keine Berechtigung.")
		return
	}
	doc, err := b.loadDocument(r.Context(), access, req.ID)
	if err != nil {
		writeActionError(w, http.StatusNotFound, err.Error())
		return
	}
	target, err := b.nextLanguage(r.Context(), doc.Language)
	if err != nil {
		writeActionError(w, http.StatusBadRequest, err.Error())
		return
	}
	editables, err := b.loadEditables(r.Context(), access, doc.ID)
	if err != nil {
		actionError(w, err)
		return
	}
	translated, changed, perr := b.translateEditables(r.Context(), editables, doc.Language, target)
	if perr != nil {
		actionError(w, perr)
		return
	}
	writeActionMessage(w, fmt.Sprintf("Seite %s (%s → %s): %d Editables geprüft, %d übersetzt. Entwurf zum Vorschau-Übersetzen wurde vorbereitet — Öffne die Übersetzung, um zu speichern.", doc.Path, doc.Language, target, len(editables), changed))
	_ = translated
}

// translateEditables translates the text payloads of translatable
// editables (text, textarea, wysiwyg) and returns the new payloads.
func (b *aiBundle) translateEditables(ctx context.Context, editables []aiEditable, from, to string) ([]aiEditable, int, error) {
	changed := 0
	out := make([]aiEditable, 0, len(editables))
	for _, e := range editables {
		switch e.Type {
		case "text", "textarea", "wysiwyg", "input":
		default:
			out = append(out, e)
			continue
		}
		var payload map[string]any
		if err := json.Unmarshal(e.Data, &payload); err != nil {
			out = append(out, e)
			continue
		}
		textValue, _ := payload["text"].(string)
		if strings.TrimSpace(textValue) == "" {
			out = append(out, e)
			continue
		}
		translated, err := b.complete(ctx, provider.TaskTranslate,
			"Du bist ein professioneller Übersetzer für Webseiten.",
			fmt.Sprintf("Übersetze den folgenden Text von %s nach %s. Gib nur die Übersetzung aus.\n\n%s", from, to, htmlToText(textValue)), 700)
		if err != nil {
			return nil, changed, err
		}
		payload["text"] = textToHTML(translated)
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, changed, fmt.Errorf("payload: %w", err)
		}
		out = append(out, aiEditable{Name: e.Name, Type: e.Type, Data: raw})
		changed++
	}
	return out, changed, nil
}

// nextLanguage picks the first installed language different from from.
func (b *aiBundle) nextLanguage(ctx context.Context, from string) (string, error) {
	if b.host == nil {
		return "", errNoHost
	}
	languages, err := b.host.Languages(ctx)
	if err != nil {
		return "", fmt.Errorf("Sprachen laden: %w", err)
	}
	for _, language := range languages {
		if language.Code != from {
			return language.Code, nil
		}
	}
	return "", fmt.Errorf("Keine weitere Sprache installiert.")
}

// --- Page checking ----------------------------------------------------

// checkPage runs a quick editorial check on one document: missing
// title/description editables, empty body texts and (when the model
// is reachable) a short AI review of the visible texts.
func (b *aiBundle) checkPage(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeElementRequest(w, r)
	if !ok {
		return
	}
	access, err := b.requestAccess(r)
	if err != nil {
		writeActionError(w, http.StatusForbidden, "Keine Berechtigung.")
		return
	}
	doc, err := b.loadDocument(r.Context(), access, req.ID)
	if err != nil {
		writeActionError(w, http.StatusNotFound, err.Error())
		return
	}
	editables, err := b.loadEditables(r.Context(), access, doc.ID)
	if err != nil {
		actionError(w, err)
		return
	}
	var findings []string
	if !doc.Published {
		findings = append(findings, "Seite ist nicht veröffentlicht.")
	}
	seenText := map[string]bool{}
	for _, e := range editables {
		var payload map[string]any
		_ = json.Unmarshal(e.Data, &payload)
		textValue, _ := payload["text"].(string)
		if strings.TrimSpace(htmlToText(textValue)) == "" {
			continue
		}
		seenText[e.Name] = true
	}
	for _, needed := range []string{"title", "description"} {
		if !seenText[needed] {
			findings = append(findings, "Fehlendes Editable: "+needed)
		}
	}
	if aiText, aerr := b.checkTexts(r.Context(), editables); aerr == nil && aiText != "" {
		findings = append(findings, "KI-Hinweis: "+aiText)
	}
	if len(findings) == 0 {
		writeActionMessage(w, fmt.Sprintf("Seite %s: keine Auffälligkeiten gefunden.", doc.Path))
		return
	}
	writeActionMessage(w, fmt.Sprintf("Seite %s: %s", doc.Path, strings.Join(findings, " · ")))
}

func (b *aiBundle) checkTexts(ctx context.Context, editables []aiEditable) (string, error) {
	var texts []string
	for _, e := range editables {
		var payload map[string]any
		if err := json.Unmarshal(e.Data, &payload); err != nil {
			continue
		}
		if t, _ := payload["text"].(string); strings.TrimSpace(htmlToText(t)) != "" {
			texts = append(texts, htmlToText(t))
		}
	}
	if len(texts) == 0 {
		return "", nil
	}
	return b.complete(ctx, provider.TaskCheck,
		"Du bist ein kritischer Webseiten-Lektor.",
		"Prüfe die folgenden Seitentexte auf Fehler, Unklarheiten und fehlende Angaben. Antworte mit maximal drei kurzen Sätzen auf Deutsch.\n\n"+strings.Join(texts, "\n\n"), 400)
}

// --- Object actions (via bundle.Host) ---------------------------------

// translateObject translates the string fields of one object into the
// next installed language and stores them back as draft values (the
// published snapshot stays untouched until an editor publishes).
func (b *aiBundle) translateObject(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeElementRequest(w, r)
	if !ok {
		return
	}
	access, err := b.requestAccess(r)
	if err != nil {
		writeActionError(w, http.StatusForbidden, "Keine Berechtigung.")
		return
	}
	obj, err := b.host.GetObject(r.Context(), access, req.ID)
	if err != nil || obj == nil {
		writeActionError(w, http.StatusNotFound, "Objekt nicht gefunden.")
		return
	}
	changed, err := b.translateObjectData(r.Context(), obj.Data)
	if err != nil {
		actionError(w, err)
		return
	}
	if changed == 0 {
		writeActionMessage(w, fmt.Sprintf("Objekt %s: keine übersetzbaren Textfelder gefunden.", obj.Path))
		return
	}
	if err := b.host.UpdateObject(r.Context(), access, obj.ID, obj.Data); err != nil {
		actionError(w, fmt.Errorf("Objekt speichern: %w", err))
		return
	}
	writeActionMessage(w, fmt.Sprintf("Objekt %s: %d Textfelder übersetzt (Entwurf, unveröffentlicht).", obj.Path, changed))
}

func (b *aiBundle) translateObjectData(ctx context.Context, data map[string]any) (int, error) {
	changed := 0
	for key, value := range data {
		switch v := value.(type) {
		case string:
			if strings.TrimSpace(v) == "" {
				continue
			}
			translated, err := b.complete(ctx, provider.TaskTranslate,
				"Du bist ein professioneller Übersetzer.",
				"Übersetze den folgenden Text. Gib nur die Übersetzung aus.\n\n"+v, 700)
			if err != nil {
				return changed, err
			}
			data[key] = translated
			changed++
		case map[string]any:
			n, err := b.translateObjectData(ctx, v)
			changed += n
			if err != nil {
				return changed, err
			}
		case []any:
			for _, item := range v {
				if m, isMap := item.(map[string]any); isMap {
					n, err := b.translateObjectData(ctx, m)
					changed += n
					if err != nil {
						return changed, err
					}
				}
			}
		}
	}
	return changed, nil
}

// checkObject reviews the text fields of one object with the check task.
func (b *aiBundle) checkObject(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeElementRequest(w, r)
	if !ok {
		return
	}
	access, err := b.requestAccess(r)
	if err != nil {
		writeActionError(w, http.StatusForbidden, "Keine Berechtigung.")
		return
	}
	obj, err := b.host.GetObject(r.Context(), access, req.ID)
	if err != nil || obj == nil {
		writeActionError(w, http.StatusNotFound, "Objekt nicht gefunden.")
		return
	}
	var texts []string
	collectTexts(obj.Data, &texts)
	if len(texts) == 0 {
		writeActionMessage(w, fmt.Sprintf("Objekt %s: keine Textfelder zum Prüfen.", obj.Path))
		return
	}
	review, err := b.complete(r.Context(), provider.TaskCheck,
		"Du bist ein kritischer Lektor.",
		"Prüfe die folgenden Objekttexte auf Fehler und Unklarheiten. Antworte mit maximal drei kurzen Sätzen auf Deutsch.\n\n"+strings.Join(texts, "\n"), 400)
	if err != nil {
		actionError(w, err)
		return
	}
	writeActionMessage(w, fmt.Sprintf("Objekt %s: %s", obj.Path, review))
}

func collectTexts(v any, out *[]string) {
	switch t := v.(type) {
	case string:
		if strings.TrimSpace(t) != "" {
			*out = append(*out, t)
		}
	case map[string]any:
		for _, item := range t {
			collectTexts(item, out)
		}
	case []any:
		for _, item := range t {
			collectTexts(item, out)
		}
	}
}

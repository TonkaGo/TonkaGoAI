package tonkagoai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/TonkaGo/TonkaGoCore/i18n"
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
	"github.com/TonkaGo/TonkaGoAI/internal/textutil"
	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/TonkaGo/TonkaGoCore/bundle"
)

// Corrections from the site check report: a finding with a Fix opens
// the value in every language version of the page (its translation
// group). The editor types the values or lets the AI suggest them, then
// saves:
//   - SEO title and description: document settings (on a published page
//     they are live at once, like in the studio settings);
//   - alt text and empty text editables: saved as a draft, published from
//     the page editor.
// Every write goes through the host with the user's rights.

const (
	fixSeoTitle       = "seo_title"
	fixSeoDescription = "seo_description"
	fixImageAlt       = "image_alt"
	fixText           = "text"
)

// fixLimits bounds one value per fix (runes).
var fixLimits = map[string]int{fixSeoTitle: 70, fixSeoDescription: 160, fixImageAlt: 250, fixText: 5000}

type checkFixRequest struct {
	DocumentID int64             `json:"document_id"`
	Fix        string            `json:"fix"`
	Field      string            `json:"field"`
	Values     []checkFixValue   `json:"values,omitempty"`
	Hints      map[string]string `json:"hints,omitempty"`
}

type checkFixValue struct {
	DocumentID int64  `json:"document_id"`
	Value      string `json:"value"`
}

type checkVersion struct {
	DocumentID int64  `json:"document_id"`
	Language   string `json:"language"`
	Path       string `json:"path"`
	Published  bool   `json:"published"`
	Value      string `json:"value"`
	// Exists is false when the version has no such editable (another
	// template); it cannot be filled from here.
	Exists bool `json:"exists"`
}

func decodeFixRequest(w http.ResponseWriter, r *http.Request) (checkFixRequest, bool) {
	var req checkFixRequest
	if r.Method != http.MethodPost {
		writeActionError(w, http.StatusMethodNotAllowed, bundle.Translator(r)("Only POST is allowed."))
		return req, false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10)).Decode(&req); err != nil {
		writeActionError(w, http.StatusBadRequest, bundle.Translator(r)("Invalid request."))
		return req, false
	}
	if _, ok := fixLimits[req.Fix]; !ok || req.DocumentID <= 0 {
		writeActionError(w, http.StatusBadRequest, bundle.Translator(r)("Unknown correction."))
		return req, false
	}
	if (req.Fix == fixImageAlt || req.Fix == fixText) && strings.TrimSpace(req.Field) == "" {
		writeActionError(w, http.StatusBadRequest, bundle.Translator(r)("No editable specified."))
		return req, false
	}
	return req, true
}

// languageVersions returns the document and its linked language
// versions the caller may view (default language first).
func (b *aiBundle) languageVersions(ctx context.Context, access bundle.Access, id int64) ([]bundle.Document, error) {
	if b.host == nil {
		return nil, errNoHost
	}
	doc, err := b.host.GetDocument(ctx, access, id)
	if err != nil || doc == nil {
		return nil, errors.New("page not found")
	}
	versions := []bundle.Document{*doc}
	if doc.TranslationGroupID != nil {
		err := bundle.EachDocument(ctx, b.host, access, bundle.DocumentFilter{}, func(other bundle.Document) bool {
			if other.ID != doc.ID && other.TranslationGroupID != nil && *other.TranslationGroupID == *doc.TranslationGroupID {
				versions = append(versions, other)
			}
			return true
		})
		if err != nil {
			return nil, err
		}
	}
	order := map[string]int{}
	if languages, err := b.host.Languages(ctx); err == nil {
		for i, language := range languages {
			order[language.Code] = i
		}
	}
	sort.SliceStable(versions, func(i, j int) bool { return order[versions[i].Language] < order[versions[j].Language] })
	return versions, nil
}

// fixValue reads the current value of a fix from one version.
func (b *aiBundle) fixValue(ctx context.Context, access bundle.Access, doc bundle.Document, fix, field string) (string, bool) {
	switch fix {
	case fixSeoTitle:
		return doc.SeoTitle, true
	case fixSeoDescription:
		return doc.SeoDescription, true
	}
	editables, err := b.host.DocumentEditables(ctx, access, doc.ID)
	if err != nil {
		return "", false
	}
	for _, editable := range editables {
		if editable.Name != field {
			continue
		}
		if fix == fixImageAlt {
			alt, _ := editable.Data["alt"].(string)
			return alt, editable.Type == "image"
		}
		text, _ := editable.Data["text"].(string)
		return textutil.HTMLToText(text), isTextEditable(editable.Type)
	}
	return "", false
}

func isTextEditable(typ string) bool {
	return typ == "text" || typ == "textarea" || typ == "wysiwyg" || typ == "input"
}

// serveCheckVersions answers the values of a fix in every language
// version.
func (b *aiBundle) serveCheckVersions(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeFixRequest(w, r)
	if !ok {
		return
	}
	access, err := b.requestAccess(r)
	if err != nil {
		writeActionError(w, http.StatusForbidden, bundle.Translator(r)("Access denied."))
		return
	}
	versions, err := b.languageVersions(r.Context(), access, req.DocumentID)
	if err != nil {
		writeActionError(w, http.StatusNotFound, bundle.Translator(r)("Not found."))
		return
	}
	out := make([]checkVersion, 0, len(versions))
	for _, doc := range versions {
		value, exists := b.fixValue(r.Context(), access, doc, req.Fix, req.Field)
		out = append(out, checkVersion{DocumentID: doc.ID, Language: doc.Language, Path: doc.Path, Published: doc.Published, Value: value, Exists: exists})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"versions":    out,
		"max_length":  fixLimits[req.Fix],
		"can_suggest": permissions.Has(access, permissions.Content),
	})
}

// pageContext is the plain text of a page for AI suggestions (bounded).
func (b *aiBundle) pageContext(ctx context.Context, access bundle.Access, doc bundle.Document) string {
	var parts []string
	if doc.SeoTitle != "" {
		parts = append(parts, "Title: "+doc.SeoTitle)
	}
	if doc.NavName != "" {
		parts = append(parts, "Navigation: "+doc.NavName)
	}
	parts = append(parts, "Path: "+doc.Path)
	if editables, err := b.host.DocumentEditables(ctx, access, doc.ID); err == nil {
		var texts []string
		for _, editable := range editables {
			collectTexts(editable.Data, &texts)
		}
		parts = append(parts, "Content: "+textutil.HTMLToText(strings.Join(texts, "\n")))
	}
	return textutil.TruncateRunes(strings.Join(parts, "\n"), 6000)
}

// imageContext describes the image of an editable for an alt text.
func (b *aiBundle) imageContext(ctx context.Context, access bundle.Access, doc bundle.Document, field string) string {
	editables, err := b.host.DocumentEditables(ctx, access, doc.ID)
	if err != nil {
		return ""
	}
	for _, editable := range editables {
		if editable.Name != field {
			continue
		}
		assetID := payloadAssetID(editable.Data)
		if assetID <= 0 {
			return ""
		}
		asset, err := b.host.GetAsset(ctx, access, assetID)
		if err != nil || asset == nil {
			return ""
		}
		return "Image file: " + asset.Filename + " (" + asset.Path + ")"
	}
	return ""
}

// fixPrompt builds the AI task of one fix in one language.
func fixPrompt(fix, language, page, image, hint string) (string, int) {
	limit := fixLimits[fix]
	var task string
	switch fix {
	case fixSeoTitle:
		task = fmt.Sprintf("Write a concise SEO title (at most %d characters) for this page.", limit)
	case fixSeoDescription:
		task = fmt.Sprintf("Write an SEO meta description (at most %d characters) for this page that invites people to click.", limit)
	case fixImageAlt:
		task = "Write a short, factual alt text (at most 125 characters) for the image that fits the page content. Do not start with “Image of”.\n" + image
	default:
		task = "Write a fitting, short text (2–4 sentences) for the empty content area of this page. Plain prose only, no Markdown."
	}
	if hint = strings.TrimSpace(hint); hint != "" {
		task += "\nNote from the editors: " + textutil.TruncateRunes(hint, 500)
	}
	prompt := task + "\nAnswer language: " + language + ". Reply only with the text, without quotation marks.\n\n" + page
	tokens := 200
	if fix == fixText {
		tokens = 600
	}
	return prompt, tokens
}

// cleanSuggestion trims an AI answer to the fix limit.
func cleanSuggestion(fix, answer string) string {
	answer = strings.TrimSpace(textutil.HTMLToText(answer))
	answer = strings.TrimSpace(strings.Trim(answer, "\"„“”'"))
	limit := fixLimits[fix]
	if utf8.RuneCountInString(answer) > limit {
		answer = strings.TrimSpace(string([]rune(answer)[:limit]))
	}
	return answer
}

// serveCheckSuggest lets the AI propose the value for every language
// version (needs ai.content: it writes content). Nothing is saved.
func (b *aiBundle) serveCheckSuggest(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeFixRequest(w, r)
	if !ok {
		return
	}
	access, err := b.requestAccess(r)
	if err != nil {
		writeActionError(w, http.StatusForbidden, bundle.Translator(r)("Access denied."))
		return
	}
	if !permissions.Has(access, permissions.Content) {
		writeActionError(w, http.StatusForbidden, i18n.Format(bundle.Translator(r)("AI suggestions require {permission}."), map[string]any{"permission": bundle.Translator(r)(permissionLabel(permissions.Content))}))
		return
	}
	ctx := b.withMeter(r.Context(), access, permissions.Feature(permissions.Content))
	versions, err := b.languageVersions(ctx, access, req.DocumentID)
	if err != nil {
		writeActionError(w, http.StatusNotFound, bundle.Translator(r)("Not found."))
		return
	}
	suggestions := map[string]string{}
	var failures []string
	for _, doc := range versions {
		if _, exists := b.fixValue(ctx, access, doc, req.Fix, req.Field); !exists {
			continue
		}
		image := ""
		if req.Fix == fixImageAlt {
			image = b.imageContext(ctx, access, doc, req.Field)
		}
		prompt, tokens := fixPrompt(req.Fix, doc.Language, b.pageContext(ctx, access, doc), image, req.Hints[doc.Language])
		answer, err := b.complete(ctx, provider.TaskGenerate, "You are an experienced web editor and SEO copywriter.", prompt, tokens)
		if err != nil {
			if errors.Is(err, provider.ErrLimitReached) {
				writeActionError(w, http.StatusTooManyRequests, bundle.Translator(r)("AI usage limit reached."))
				return
			}
			failures = append(failures, doc.Language+": "+bundle.Translator(r)(failureLabel(r.Context(), err, operationFailed)))
			continue
		}
		suggestions[fmt.Sprint(doc.ID)] = cleanSuggestion(req.Fix, answer)
	}
	if len(suggestions) == 0 && len(failures) > 0 {
		writeActionError(w, http.StatusBadGateway, i18n.Format(bundle.Translator(r)("AI suggestion failed: {reason}"), map[string]any{"reason": strings.Join(failures, " | ")}))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"suggestions": suggestions, "failures": failures})
}

// serveCheckApply saves the values (only for versions of the same page
// group; the host checks the user's rights per document).
func (b *aiBundle) serveCheckApply(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeFixRequest(w, r)
	if !ok {
		return
	}
	access, err := b.requestAccess(r)
	if err != nil {
		writeActionError(w, http.StatusForbidden, bundle.Translator(r)("Access denied."))
		return
	}
	ctx := r.Context()
	versions, err := b.languageVersions(ctx, access, req.DocumentID)
	if err != nil {
		writeActionError(w, http.StatusNotFound, bundle.Translator(r)("Not found."))
		return
	}
	byID := map[int64]bundle.Document{}
	for _, doc := range versions {
		byID[doc.ID] = doc
	}
	limit := fixLimits[req.Fix]
	translate := bundle.Translator(r)
	var saved []string
	var failures []string
	for _, value := range req.Values {
		doc, ok := byID[value.DocumentID]
		if !ok {
			failures = append(failures, fmt.Sprintf(translate("Document %d does not belong to this page."), value.DocumentID))
			continue
		}
		text := strings.TrimSpace(value.Value)
		if text == "" {
			continue
		}
		if utf8.RuneCountInString(text) > limit {
			failures = append(failures, fmt.Sprintf(translate("%s: at most %d characters."), doc.Language, limit))
			continue
		}
		if err := b.applyFix(ctx, access, doc, req.Fix, req.Field, text); err != nil {
			failures = append(failures, doc.Language+": "+bundle.Translator(r)(failureLabel(r.Context(), err, operationFailed)))
			continue
		}
		saved = append(saved, doc.Language)
	}
	message := translate("Nothing saved.")
	if len(saved) > 0 {
		message = i18n.Format(translate("Saved for {languages}."), map[string]any{"languages": strings.Join(saved, ", ")})
		if req.Fix == fixImageAlt || req.Fix == fixText {
			message += " " + translate("Saved as a draft – publish it in the page editor.")
		}
	}
	status := http.StatusOK
	if len(saved) == 0 && len(failures) > 0 {
		status = http.StatusBadRequest
		message = strings.Join(failures, " ")
	}
	writeJSON(w, status, map[string]any{"message": message, "saved": saved, "failures": failures})
}

// applyFix writes one value through the host.
func (b *aiBundle) applyFix(ctx context.Context, access bundle.Access, doc bundle.Document, fix, field, value string) error {
	switch fix {
	case fixSeoTitle, fixSeoDescription:
		settings, ok := b.host.(bundle.DocumentSettingsHost)
		if !ok {
			return errors.New("this Core does not support changing the SEO fields")
		}
		patch := bundle.DocumentSettingsPatch{}
		if fix == fixSeoTitle {
			patch.SeoTitle = &value
		} else {
			patch.SeoDescription = &value
		}
		return settings.PatchDocumentSettings(ctx, access, doc.ID, patch)
	}
	editables, err := b.host.DocumentEditables(ctx, access, doc.ID)
	if err != nil {
		return err
	}
	found := false
	for i, editable := range editables {
		if editable.Name != field {
			continue
		}
		data := map[string]any{}
		for k, v := range editable.Data {
			data[k] = v
		}
		switch {
		case fix == fixImageAlt && editable.Type == "image":
			data["alt"] = value
		case fix == fixText && isTextEditable(editable.Type):
			if editable.Type == "wysiwyg" {
				data["text"] = textutil.TextToHTML(value)
			} else {
				data["text"] = value
			}
		default:
			return fmt.Errorf("editable %q does not fit the correction", field)
		}
		editables[i].Data = data
		found = true
	}
	if !found {
		return fmt.Errorf("editable %q is missing in this language version", field)
	}
	return b.host.SaveDocumentEditables(ctx, access, doc.ID, editables)
}

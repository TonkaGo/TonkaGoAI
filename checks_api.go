package tonkagoai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/TonkaGo/TonkaGoAI/internal/textutil"
	"github.com/TonkaGo/TonkaGoCore/bundle"
)

// Site checks (section 6 of the roadmap): a bundle-side crawler over
// the site's own documents — page structure, SEO fields, editables,
// internal links and published targets. The report stays in the
// bundle admin pages; fixes are always explicit editor decisions.

type checkFinding struct {
	Path     string `json:"path"`
	Severity string `json:"severity"` // error | warning | hint
	Code     string `json:"code"`
	Message  string `json:"message"`
	// DocumentID opens the page in the studio; Language is the page
	// language; Fix names the correction the report offers for all
	// language versions (seo_title | seo_description | image_alt |
	// text), Field the editable it concerns.
	DocumentID int64  `json:"document_id,omitempty"`
	Language   string `json:"language,omitempty"`
	Fix        string `json:"fix,omitempty"`
	Field      string `json:"field,omitempty"`
}

// finding builds a finding of one document.
func finding(doc bundle.Document, severity, code, message string) checkFinding {
	return checkFinding{Path: doc.Path, Severity: severity, Code: code, Message: message, DocumentID: doc.ID, Language: doc.Language}
}

// allDocuments lists every document the caller may view.
func (b *aiBundle) allDocuments(ctx context.Context, access bundle.Access) ([]bundle.Document, error) {
	var documents []bundle.Document
	err := bundle.EachDocument(ctx, b.host, access, bundle.DocumentFilter{IncludeSite: true}, func(doc bundle.Document) bool { documents = append(documents, doc); return true })
	if err != nil {
		return nil, fmt.Errorf("documents: %w", err)
	}
	return documents, nil
}

type checkReport struct {
	StartedAt  time.Time      `json:"started_at"`
	FinishedAt time.Time      `json:"finished_at"`
	Scanned    int            `json:"scanned"`
	Findings   []checkFinding `json:"findings"`
}

var internalLinkPattern = regexp.MustCompile(`/_tonkago/document/(\d+)`)

// serveChecks handles GET/POST /admin/plugins/ai/checks/run.
func (b *aiBundle) serveChecks(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/admin/plugins/ai/checks/versions":
		b.serveCheckVersions(w, r)
		return
	case "/admin/plugins/ai/checks/suggest":
		b.serveCheckSuggest(w, r)
		return
	case "/admin/plugins/ai/checks/apply":
		b.serveCheckApply(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, bundle.Translator(r)("Method not allowed."), http.StatusMethodNotAllowed)
		return
	}
	access, err := b.requestAccess(r)
	if err != nil {
		http.Error(w, bundle.Translator(r)("Access denied."), http.StatusForbidden)
		return
	}
	if r.URL.Path == "/admin/plugins/ai/checks/sites" {
		sites := map[string]bool{}
		err := bundle.EachDocument(r.Context(), b.host, access, bundle.DocumentFilter{IncludeSite: true, ExcludeTypes: []string{bundle.DocumentTypeFolder}}, func(doc bundle.Document) bool {
			if doc.SiteKey != "" && doc.Type != bundle.DocumentTypeFolder {
				sites[doc.SiteKey] = true
			}
			return true
		})
		if err != nil {
			http.Error(w, bundle.Translator(r)("Site lookup failed."), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, sites)
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query["site"]) > 1 {
		http.Error(w, bundle.Translator(r)("Invalid site selection."), http.StatusBadRequest)
		return
	}
	report, err := b.checkSite(r.Context(), access, query.Get("site"))
	if err != nil {
		http.Error(w, bundle.Translator(r)("Check failed."), http.StatusInternalServerError)
		return
	}
	if query.Get("site") != "" && report.Scanned == 0 {
		http.NotFound(w, r)
		return
	}
	translate := bundle.Translator(r)
	for i := range report.Findings {
		report.Findings[i].Message = localize(translate, report.Findings[i].Message)
	}
	writeJSON(w, http.StatusOK, report)
}

func (b *aiBundle) runSiteChecks(ctx context.Context, access bundle.Access) (*checkReport, error) {
	return b.checkSite(ctx, access, "")
}

func (b *aiBundle) checkSite(ctx context.Context, access bundle.Access, site string) (*checkReport, error) {
	if b.host == nil {
		return nil, errNoHost
	}
	report := &checkReport{StartedAt: time.Now(), Findings: []checkFinding{}}

	// Every document the caller may view, page by page through the host.
	documents, err := b.allDocuments(ctx, access)
	if err != nil {
		return nil, err
	}
	// Language versions: with several active languages, a page should
	// exist in each of them (linked as translations).
	var languages []string
	if installed, lerr := b.host.Languages(ctx); lerr == nil {
		for _, language := range installed {
			if language.Active {
				languages = append(languages, language.Code)
			}
		}
	}
	groupLanguages := map[int64]map[string]bool{}
	for _, doc := range documents {
		if doc.TranslationGroupID != nil {
			if groupLanguages[*doc.TranslationGroupID] == nil {
				groupLanguages[*doc.TranslationGroupID] = map[string]bool{}
			}
			groupLanguages[*doc.TranslationGroupID][doc.Language] = true
		}
	}
	publishedByID := map[int64]bool{}
	publishedPaths := map[string]bool{}
	for _, doc := range documents {
		if doc.Published {
			publishedByID[doc.ID] = true
			publishedPaths[doc.Path] = true
		}
	}

	// Keep the cross-site target indexes above, but load content only for
	// the selected site. Reuse the listing storage and retain one batch.
	documents = slices.DeleteFunc(documents, func(doc bundle.Document) bool {
		return (site != "" && doc.SiteKey != site) || doc.Type == bundle.DocumentTypeFolder
	})
	missingAssets := map[int64]bool{}
	for chunk := range slices.Chunk(documents, bundle.EditableBatchSize) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fields := b.checkEditables(ctx, access, chunk)
		if err := b.checkAssets(ctx, access, chunk, fields, missingAssets); err != nil {
			return nil, err
		}
		for _, doc := range chunk {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			report.Scanned++
			if doc.Type == bundle.DocumentTypeDocument && len(languages) > 1 {
				present := map[string]bool{doc.Language: true}
				if doc.TranslationGroupID != nil {
					present = groupLanguages[*doc.TranslationGroupID]
				}
				var missing []string
				for _, code := range languages {
					if !present[code] {
						missing = append(missing, code)
					}
				}
				if len(missing) > 0 {
					report.Findings = append(report.Findings, finding(doc, "hint", "translation_missing", fmt.Sprintf("No linked language version for %s.", strings.Join(missing, ", "))))
				}
			}
			if doc.Type == bundle.DocumentTypeDocument || doc.Type == bundle.DocumentTypeSnippet {
				if strings.TrimSpace(doc.SeoTitle) == "" {
					f := finding(doc, "warning", "seo_title_missing", "No SEO title set.")
					f.Fix = "seo_title"
					report.Findings = append(report.Findings, f)
				}
				if strings.TrimSpace(doc.SeoDescription) == "" {
					f := finding(doc, "hint", "seo_description_missing", "No SEO description set.")
					f.Fix = "seo_description"
					report.Findings = append(report.Findings, f)
				}
			}
			if !doc.Published {
				report.Findings = append(report.Findings, finding(doc, "hint", "unpublished", "Not published (draft)."))
			}

			// Link documents pointing at unpublished documents.
			if doc.Type == bundle.DocumentTypeLink && doc.LinkTarget != "" {
				if parsed, perr := url.Parse(doc.LinkTarget); perr == nil && parsed.Path != "" && !strings.HasPrefix(parsed.Path, "/_tonkago/") {
					if !publishedPaths[parsed.Path] {
						report.Findings = append(report.Findings, finding(doc, "error", "dead_link_target", fmt.Sprintf("Link target %s is not published or missing.", parsed.Path)))
					}
				}
				continue
			}

			// Editable contents: empty text editables + internal link targets.
			editables := fields[doc.ID]
			for _, editable := range editables {
				name, typ := editable.Name, editable.Type
				payload := editable.Data
				if typ == "image" {
					// Broken image / missing alt text (accessibility).
					assetID := payloadAssetID(payload)
					if assetID > 0 && missingAssets[assetID] {
						report.Findings = append(report.Findings, finding(doc, "error", "broken_image", fmt.Sprintf("Image editable “%s” points to the missing asset %d.", name, assetID)))
					}
					if alt, _ := payload["alt"].(string); strings.TrimSpace(alt) == "" && assetID > 0 {
						f := finding(doc, "hint", "image_alt_missing", fmt.Sprintf("Image editable “%s” has no alt text (accessibility).", name))
						f.Fix, f.Field = "image_alt", name
						report.Findings = append(report.Findings, f)
					}
					continue
				}
				if strings.HasPrefix(typ, "core/") || typ == "video" || typ == "link" {
					continue
				}
				textValue, _ := payload["text"].(string)
				plain := textutil.HTMLToText(textValue)
				if (typ == "text" || typ == "textarea" || typ == "wysiwyg" || typ == "input") && plain == "" {
					f := finding(doc, "warning", "empty_editable", fmt.Sprintf("Empty editable “%s” (type %s).", name, typ))
					f.Fix, f.Field = "text", name
					report.Findings = append(report.Findings, f)
				}
				// Accessibility hint: more than one top-level heading in one body.
				if strings.Count(textValue, "<h1") > 1 {
					report.Findings = append(report.Findings, finding(doc, "hint", "multiple_h1", fmt.Sprintf("Several H1 headings in the editable “%s” (accessibility).", name)))
				}
				for _, m := range internalLinkPattern.FindAllStringSubmatch(textValue, -1) {
					var target int64
					if _, err := fmt.Sscan(m[1], &target); err != nil {
						continue
					}
					if !publishedByID[target] {
						report.Findings = append(report.Findings, finding(doc, "error", "dead_internal_link", fmt.Sprintf("Internal link to the unpublished document %s (editable “%s”).", m[1], name)))
					}
				}
			}
		}

	}
	report.FinishedAt = time.Now()
	return report, nil
}

// payloadAssetID extracts the asset reference of an image editable
// payload ({"asset_id":123} or {"id":123}); 0 when absent.
func payloadAssetID(payload map[string]any) int64 {
	for _, key := range []string{"asset_id", "id", "assetId"} {
		if v, ok := payload[key]; ok {
			switch n := v.(type) {
			case float64:
				return int64(n)
			case int:
				return int64(n)
			case json.Number:
				if id, err := n.Int64(); err == nil {
					return id
				}
			case int64:
				return n
			case string:
				var id int64
				if _, err := fmt.Sscan(n, &id); err == nil {
					return id
				}
			}
		}
	}
	return 0
}

// checkEditables retains per-document error isolation on legacy hosts
// and when a bulk read fails. A missing entry in a successful batch
// never triggers a second read.
func (b *aiBundle) checkEditables(ctx context.Context, access bundle.Access, docs []bundle.Document) map[int64][]bundle.Editable {
	ids := make([]int64, 0, len(docs))
	for _, doc := range docs {
		if doc.Type == bundle.DocumentTypeLink && doc.LinkTarget != "" {
			continue
		}
		ids = append(ids, doc.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	if batch, ok := b.host.(bundle.EditableBatchHost); ok {
		if rows, err := batch.DocumentEditablesBatch(ctx, access, ids); err == nil {
			return rows
		}
	}
	rows := make(map[int64][]bundle.Editable, len(ids))
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		if fields, err := b.host.DocumentEditables(ctx, access, id); err == nil {
			rows[id] = fields
		}
	}
	return rows
}

// checkAssets checks each referenced ID once per report. Unknown and denied
// references never produce a broken-image finding.
func (b *aiBundle) checkAssets(ctx context.Context, access bundle.Access, docs []bundle.Document, fields map[int64][]bundle.Editable, missing map[int64]bool) error {
	var ids []int64
	for _, doc := range docs {
		for _, field := range fields[doc.ID] {
			if field.Type != "image" {
				continue
			}
			id := payloadAssetID(field.Data)
			if _, seen := missing[id]; id > 0 && !seen {
				missing[id] = false
				ids = append(ids, id)
			}
		}
	}
	batch, ok := b.host.(bundle.AssetCheckHost)
	for chunk := range slices.Chunk(ids, bundle.AssetCheckBatchSize) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if ok {
			if results, err := batch.AssetAvailability(ctx, access, chunk); err == nil {
				for _, id := range chunk {
					available, known := results[id]
					missing[id] = known && !available
				}
				continue
			}
		}
		// Older hosts and failed batches keep the single-read behavior.
		for _, id := range chunk {
			if err := ctx.Err(); err != nil {
				return err
			}
			asset, err := b.host.GetAsset(ctx, access, id)
			missing[id] = err == nil && asset == nil
		}
	}
	return ctx.Err()
}

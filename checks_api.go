package tonkagoai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/tonkago/tonkago/bundle"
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
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	access, err := b.requestAccess(r)
	if err != nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	report, err := b.runSiteChecks(r.Context(), access)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (b *aiBundle) runSiteChecks(ctx context.Context, access bundle.Access) (*checkReport, error) {
	if b.host == nil {
		return nil, errNoHost
	}
	report := &checkReport{StartedAt: time.Now(), Findings: []checkFinding{}}

	// Every document the caller may view, page by page through the host.
	var documents []bundle.Document
	for page := 1; ; page++ {
		result, err := b.host.ListDocuments(ctx, access, bundle.DocumentFilter{Page: page, PerPage: 500})
		if err != nil {
			return nil, fmt.Errorf("documents: %w", err)
		}
		documents = append(documents, result.Items...)
		if int64(page*result.PerPage) >= result.Total || len(result.Items) == 0 {
			break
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

	assetExists := map[int64]bool{}
	for _, doc := range documents {
		if doc.Type == "folder" {
			continue
		}
		report.Scanned++
		if strings.TrimSpace(doc.SeoTitle) == "" {
			report.Findings = append(report.Findings, checkFinding{doc.Path, "warning", "seo_title_missing", "Kein SEO-Titel gesetzt."})
		}
		if strings.TrimSpace(doc.SeoDescription) == "" {
			report.Findings = append(report.Findings, checkFinding{doc.Path, "hint", "seo_description_missing", "Keine SEO-Beschreibung gesetzt."})
		}
		if !doc.Published {
			report.Findings = append(report.Findings, checkFinding{doc.Path, "hint", "unpublished", "Nicht veröffentlicht (im Entwurf)."})
		}

		// Link documents pointing at unpublished documents.
		if doc.Type == "link" && doc.LinkTarget != "" {
			if parsed, perr := url.Parse(doc.LinkTarget); perr == nil && parsed.Path != "" && !strings.HasPrefix(parsed.Path, "/_tonkago/") {
				if !publishedPaths[parsed.Path] {
					report.Findings = append(report.Findings, checkFinding{doc.Path, "error", "dead_link_target", "Linkziel " + parsed.Path + " ist nicht veröffentlicht oder fehlt."})
				}
			}
			continue
		}

		// Editable contents: empty text editables + internal link targets.
		editables, err := b.host.DocumentEditables(ctx, access, doc.ID)
		if err != nil {
			continue
		}
		for _, editable := range editables {
			name, typ, path := editable.Name, editable.Type, doc.Path
			payload := editable.Data
			if typ == "image" {
				// Broken image / missing alt text (accessibility).
				raw, _ := json.Marshal(payload)
				assetID, _ := payloadAssetID(raw)
				if assetID > 0 {
					exists, seen := assetExists[assetID]
					if !seen {
						asset, aerr := b.host.GetAsset(ctx, access, assetID)
						exists = aerr != nil || asset != nil // unreadable ≠ missing
						assetExists[assetID] = exists
					}
					if !exists {
						report.Findings = append(report.Findings, checkFinding{path, "error", "broken_image", "Bild-Editable „" + name + "“ verweist auf fehlendes Asset " + fmt.Sprint(assetID) + "."})
					}
				}
				if alt, _ := payload["alt"].(string); strings.TrimSpace(alt) == "" {
					report.Findings = append(report.Findings, checkFinding{path, "hint", "image_alt_missing", "Bild-Editable „" + name + "“ ohne Alt-Text (Barrierefreiheit)."})
				}
				continue
			}
			if strings.HasPrefix(typ, "core/") || typ == "video" || typ == "link" {
				continue
			}
			textValue, _ := payload["text"].(string)
			plain := htmlToText(textValue)
			if (typ == "text" || typ == "textarea" || typ == "wysiwyg" || typ == "input") && plain == "" {
				report.Findings = append(report.Findings, checkFinding{path, "warning", "empty_editable", "Leeres Editable „" + name + "“ (Typ " + typ + ")."})
			}
			// Accessibility hint: more than one top-level heading in one body.
			if strings.Count(textValue, "<h1") > 1 {
				report.Findings = append(report.Findings, checkFinding{path, "hint", "multiple_h1", "Mehrere H1 im Editable „" + name + "“ (Barrierefreiheit)."})
			}
			for _, m := range internalLinkPattern.FindAllStringSubmatch(textValue, -1) {
				var target int64
				if _, err := fmt.Sscan(m[1], &target); err != nil {
					continue
				}
				if !publishedByID[target] {
					report.Findings = append(report.Findings, checkFinding{path, "error", "dead_internal_link", "Interner Link auf nicht veröffentlichtes Dokument " + m[1] + " (Editable „" + name + "“)."})
				}
			}
		}
	}

	report.FinishedAt = time.Now()
	return report, nil
}

// payloadAssetID extracts the asset reference of an image editable
// payload ({"asset_id":123} or {"id":123}); 0 when absent.
func payloadAssetID(data []byte) (int64, error) {
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		return 0, err
	}
	for _, key := range []string{"asset_id", "id", "assetId"} {
		if v, ok := payload[key]; ok {
			switch n := v.(type) {
			case float64:
				return int64(n), nil
			case int64:
				return n, nil
			case string:
				var id int64
				if _, err := fmt.Sscan(n, &id); err == nil {
					return id, nil
				}
			}
		}
	}
	return 0, nil
}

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

	"github.com/jackc/pgx/v5"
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
	if _, err := b.Store(); err != nil {
		http.Error(w, "database unavailable", http.StatusInternalServerError)
		return
	}
	report, err := b.runSiteChecks(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (b *aiBundle) runSiteChecks(ctx context.Context) (*checkReport, error) {
	report := &checkReport{StartedAt: time.Now(), Findings: []checkFinding{}}

	rows, err := b.pool.Query(ctx, `
		SELECT d.id, d.path, d.type, d.published, d.language,
		       COALESCE(d.seo_title,''), COALESCE(d.seo_description,'')
		FROM documents d WHERE d.deleted_at IS NULL ORDER BY d.path`)
	if err != nil {
		return nil, fmt.Errorf("documents: %w", err)
	}
	defer rows.Close()

	type page struct {
		id                int64
		path, typ, lang   string
		published         bool
		seoTitle, seoDesc string
	}
	publishedByID := map[int64]bool{}
	publishedPaths := map[string]bool{}
	var pages []page
	for rows.Next() {
		var p page
		if err := rows.Scan(&p.id, &p.path, &p.typ, &p.published, &p.lang, &p.seoTitle, &p.seoDesc); err != nil {
			return nil, fmt.Errorf("documents: %w", err)
		}
		pages = append(pages, p)
		if p.published {
			publishedByID[p.id] = true
			publishedPaths[p.path] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("documents: %w", err)
	}

	for _, p := range pages {
		if p.typ == "folder" {
			continue
		}
		report.Scanned++
		if strings.TrimSpace(p.seoTitle) == "" {
			report.Findings = append(report.Findings, checkFinding{p.path, "warning", "seo_title_missing", "Kein SEO-Titel gesetzt."})
		}
		if strings.TrimSpace(p.seoDesc) == "" {
			report.Findings = append(report.Findings, checkFinding{p.path, "hint", "seo_description_missing", "Keine SEO-Beschreibung gesetzt."})
		}
		if !p.published {
			report.Findings = append(report.Findings, checkFinding{p.path, "hint", "unpublished", "Nicht veröffentlicht (im Entwurf)."})
		}
	}

	// Editable contents: empty text editables + internal link targets.
	erows, err := b.pool.Query(ctx, `
		SELECT e.document_id, d.path, e.name, e.type, e.data
		FROM document_editables e JOIN documents d ON d.id = e.document_id
		WHERE d.deleted_at IS NULL`)
	if err != nil {
		return nil, fmt.Errorf("editables: %w", err)
	}
	defer erows.Close()
	for erows.Next() {
		var docID int64
		var path, name, typ string
		var data []byte
		if err := erows.Scan(&docID, &path, &name, &typ, &data); err != nil {
			return nil, fmt.Errorf("editables: %w", err)
		}
		var payload map[string]any
		_ = json.Unmarshal(data, &payload)
		if typ == "image" {
			// Broken image / missing alt text (accessibility): the
			// payload carries the asset id and optionally alt text.
			assetID, _ := payloadAssetID(data)
			var exists bool
			if assetID > 0 {
				err := b.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM assets WHERE id = $1 AND deleted_at IS NULL)`, assetID).Scan(&exists)
				if err == nil && !exists {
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
	if err := erows.Err(); err != nil {
		return nil, fmt.Errorf("editables: %w", err)
	}

	// Link documents pointing at unpublished documents.
	lrows, err := b.pool.Query(ctx, `
		SELECT d.path, d.link_target FROM documents d
		WHERE d.type = 'link' AND d.deleted_at IS NULL AND COALESCE(d.link_target,'') <> ''`)
	if err == nil {
		defer lrows.Close()
		for lrows.Next() {
			var path, target string
			if err := lrows.Scan(&path, &target); err != nil {
				continue
			}
			if parsed, perr := url.Parse(target); perr == nil && parsed.Path != "" && !strings.HasPrefix(parsed.Path, "/_tonkago/") {
				if !publishedPaths[parsed.Path] {
					report.Findings = append(report.Findings, checkFinding{path, "error", "dead_link_target", "Linkziel " + parsed.Path + " ist nicht veröffentlicht oder fehlt."})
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

// ensure the pgx import stays referenced even if queries change.
var _ = pgx.ErrNoRows

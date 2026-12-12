package tonkagoai

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"time"
)

// Translation coverage (roadmap section 2): which installed languages
// exist for each translation group, and whether a translation lags
// behind its source. Read-only over the core documents table; the
// bundle never writes translations here — the translate actions and
// the admin translation page own that flow.

type translationGroupStatus struct {
	GroupID      *int64            `json:"group_id,omitempty"`
	Present      []string          `json:"present"`
	Missing      []string          `json:"missing"`
	Paths        map[string]string `json:"paths"`
	SourcePath   string            `json:"source_path"`
	SourceLang   string            `json:"source_language"`
	OutOfSync    bool              `json:"out_of_sync"`
	LatestUpdate time.Time         `json:"latest_update"`
}

type translationStatusReport struct {
	Languages []string                 `json:"languages"`
	Groups    []translationGroupStatus `json:"groups"`
}

type docLangRow struct {
	id        int64
	path      string
	language  string
	groupID   *int64
	updatedAt time.Time
}

// serveTranslationStatus handles GET /admin/plugins/ai/translate/status.
func (b *aiBundle) serveTranslationStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if _, err := b.Store(); err != nil {
		http.Error(w, "database unavailable", http.StatusInternalServerError)
		return
	}
	report, err := b.translationStatus(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (b *aiBundle) translationStatus(ctx context.Context) (*translationStatusReport, error) {
	rows, err := b.pool.Query(ctx, `
		SELECT code FROM languages ORDER BY sort_index, code`)
	if err != nil {
		return nil, fmt.Errorf("languages: %w", err)
	}
	var languages []string
	func() {
		defer rows.Close()
		for rows.Next() {
			var code string
			if err := rows.Scan(&code); err == nil && code != "" {
				languages = append(languages, code)
			}
		}
	}()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("languages: %w", err)
	}
	if len(languages) == 0 {
		return &translationStatusReport{Languages: []string{}, Groups: []translationGroupStatus{}}, nil
	}

	drows, err := b.pool.Query(ctx, `
		SELECT id, path, COALESCE(language,''), translation_group_id, updated_at
		FROM documents
		WHERE deleted_at IS NULL AND type <> 'folder' AND COALESCE(language,'') <> ''
		ORDER BY path`)
	if err != nil {
		return nil, fmt.Errorf("documents: %w", err)
	}
	defer drows.Close()

	byGroup := map[string][]docLangRow{}
	order := []string{}
	for drows.Next() {
		var d docLangRow
		if err := drows.Scan(&d.id, &d.path, &d.language, &d.groupID, &d.updatedAt); err != nil {
			return nil, fmt.Errorf("documents: %w", err)
		}
		key := fmt.Sprintf("id:%d", d.id)
		if d.groupID != nil {
			key = fmt.Sprintf("g:%d", *d.groupID)
		}
		if _, ok := byGroup[key]; !ok {
			order = append(order, key)
		}
		byGroup[key] = append(byGroup[key], d)
	}
	if err := drows.Err(); err != nil {
		return nil, fmt.Errorf("documents: %w", err)
	}

	groups := make([]translationGroupStatus, 0, len(order))
	for _, key := range order {
		members := byGroup[key]
		sort.Slice(members, func(i, j int) bool { return members[i].path < members[j].path })
		present := map[string]bool{}
		paths := map[string]string{}
		var latest time.Time
		var source docLangRow
		for _, m := range members {
			present[m.language] = true
			paths[m.language] = m.path
			if m.updatedAt.After(latest) {
				latest = m.updatedAt
				source = m
			}
		}
		var missing []string
		for _, lang := range languages {
			if !present[lang] {
				missing = append(missing, lang)
			}
		}
		if missing == nil {
			missing = []string{}
		}
		presentList := make([]string, 0, len(present))
		for lang := range present {
			presentList = append(presentList, lang)
		}
		sort.Strings(presentList)
		outOfSync := false
		if source.language != "" {
			srcLang := source.language
			for _, m := range members {
				if m.language != srcLang && m.updatedAt.Before(source.updatedAt) {
					outOfSync = true
				}
			}
		}
		var gid *int64
		if members[0].groupID != nil {
			gid = members[0].groupID
		}
		groups = append(groups, translationGroupStatus{
			GroupID:      gid,
			Present:      presentList,
			Missing:      missing,
			Paths:        paths,
			SourcePath:   source.path,
			SourceLang:   source.language,
			OutOfSync:    outOfSync,
			LatestUpdate: latest,
		})
	}
	return &translationStatusReport{Languages: languages, Groups: groups}, nil
}

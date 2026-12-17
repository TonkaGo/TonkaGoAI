package tonkagoai

import (
	"context"
	"fmt"
	"github.com/tonkago/tonkago/bundle"
	"net/http"
	"sort"
	"time"
)

// Translation coverage (roadmap section 2): which installed languages
// exist for each translation group, and whether a translation lags
// behind its source. Read-only through bundle.Host (rights-scoped); the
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
	access, err := b.requestAccess(r)
	if err != nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	report, err := b.translationStatus(r.Context(), access)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (b *aiBundle) translationStatus(ctx context.Context, access bundle.Access) (*translationStatusReport, error) {
	if b.host == nil {
		return nil, errNoHost
	}
	installed, err := b.host.Languages(ctx)
	if err != nil {
		return nil, fmt.Errorf("languages: %w", err)
	}
	var languages []string
	for _, language := range installed {
		if language.Code != "" {
			languages = append(languages, language.Code)
		}
	}
	if len(languages) == 0 {
		return &translationStatusReport{Languages: []string{}, Groups: []translationGroupStatus{}}, nil
	}

	byGroup := map[string][]docLangRow{}
	order := []string{}
	for page := 1; ; page++ {
		result, err := b.host.ListDocuments(ctx, access, bundle.DocumentFilter{ExcludeTypes: []string{"folder"}, Page: page, PerPage: 500})
		if err != nil {
			return nil, fmt.Errorf("documents: %w", err)
		}
		for _, doc := range result.Items {
			if doc.Language == "" {
				continue
			}
			d := docLangRow{id: doc.ID, path: doc.Path, language: doc.Language, groupID: doc.TranslationGroupID, updatedAt: doc.UpdatedAt}
			key := fmt.Sprintf("id:%d", d.id)
			if d.groupID != nil {
				key = fmt.Sprintf("g:%d", *d.groupID)
			}
			if _, ok := byGroup[key]; !ok {
				order = append(order, key)
			}
			byGroup[key] = append(byGroup[key], d)
		}
		if int64(page*result.PerPage) >= result.Total || len(result.Items) == 0 {
			break
		}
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

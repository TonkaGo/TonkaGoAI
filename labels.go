package tonkagoai

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// Labels implements tonkago.LabelProvider: the texts declared in
// the manifest, permissions, integration and image tools are
// English; the studio shows them in the language of the user.
func (b *aiBundle) Labels() map[string]map[string]string {
	out := map[string]map[string]string{"de": {}, "fr": {}, "it": {}, "es": {}}
	// Manifest translations override matching page labels.
	for _, catalog := range []map[string][4]string{adminLabels, aiLabels} {
		for text, row := range catalog {
			for i, language := range []string{"de", "fr", "it", "es"} {
				out[language][text] = row[i]
			}
		}
	}
	return out
}

// translateLabel returns one label for the bundle's own pages.
func translateLabel(language, text string) string {
	base, _, _ := strings.Cut(strings.ToLower(language), "-")
	index, ok := map[string]int{"de": 0, "fr": 1, "it": 2, "es": 3}[base]
	if row, known := aiLabels[text]; ok && known {
		return row[index]
	}
	return text
}

// Each row uses the same language order as the Studio translation catalog.
//
//go:embed translations/manifest.json
var manifestJSON []byte

//go:embed translations/studio.json
var studioJSON []byte

var (
	aiLabels    = decodeLabels(manifestJSON)
	adminLabels = decodeLabels(studioJSON)
)

func decodeLabels(data []byte) map[string][4]string {
	var rows map[string][4]string
	if err := json.Unmarshal(data, &rows); err != nil {
		panic(err)
	}
	return rows
}

package tonkagoai

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// Labels implements tonkago.LabelProvider: the texts declared in
// manifest.go, permissions.go, integration.go and images_api.go are
// English; the studio shows them in the language of the user.
func (b *aiBundle) Labels() map[string]map[string]string {
	out := map[string]map[string]string{"de": {}, "fr": {}, "it": {}, "es": {}}
	for text, row := range adminLabels {
		for i, language := range []string{"de", "fr", "it", "es"} {
			out[language][text] = row[i]
		}
	}
	for text, row := range aiLabels {
		for index, language := range []string{"de", "fr", "it", "es"} {
			out[language][text] = row[index]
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

// aiLabels: English text -> German, French, Italian, Spanish.
//
//go:embed translations/manifest.json
var aiLabelsJSON []byte

var aiLabels = func() map[string][4]string {
	var rows map[string][4]string
	if err := json.Unmarshal(aiLabelsJSON, &rows); err != nil {
		panic(err)
	}
	return rows
}()

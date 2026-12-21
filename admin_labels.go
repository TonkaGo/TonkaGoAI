package tonkagoai

import (
	_ "embed"
	"encoding/json"
)

// English source -> German, French, Italian and Spanish.
//
//go:embed translations/studio.json
var adminLabelsJSON []byte

var adminLabels = func() map[string][4]string {
	var rows map[string][4]string
	if err := json.Unmarshal(adminLabelsJSON, &rows); err != nil {
		panic(err)
	}
	return rows
}()

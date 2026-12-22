package tonkagoai

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/TonkaGo/TonkaGoAI/internal/automation"
	"github.com/TonkaGo/TonkaGoCore/bundle"
)

func TestLegacyDocumentTypes(t *testing.T) {
	for _, kind := range []string{"document.list", "document.create", "object.list"} {
		var n automation.Node
		if err := json.Unmarshal([]byte(`{"type":"`+kind+`","params":{"type":"page","query":"page"}}`), &n); err != nil {
			t.Fatal(err)
		}
		if n.Params["query"] != "page" {
			t.Fatal(n)
		}
		if kind == "object.list" {
			if n.Params["type"] != "page" {
				t.Fatal(n)
			}
			continue
		}
		if n.Params["type"] != bundle.DocumentTypeDocument {
			t.Fatal(n)
		}
		def, ok := automation.LookupNodeType(kind)
		if !ok {
			t.Fatal(kind)
		}
		found := false
		for _, param := range def.Params {
			if param.Key == "type" {
				found = true
				if !slices.Contains(param.Options, "document") || slices.Contains(param.Options, "page") || kind == "document.create" && param.Default != "document" {
					t.Fatal(param)
				}
			}
		}
		if !found {
			t.Fatal(kind)
		}
	}
	for _, v := range []string{"", "snippet", "email", "{{input.type}}"} {
		if automation.DocumentType(v) != v {
			t.Fatal(v)
		}
	}
}

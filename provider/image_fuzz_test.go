package provider

import (
	"bytes"
	"encoding/base64"
	"testing"
)

func FuzzParseDataURL(f *testing.F) {
	f.Add("data:image/png;base64,AAAA")
	f.Add("data:,")
	f.Add("data:image/png;base64,%%")
	f.Fuzz(func(t *testing.T, raw string) {
		data, mime, ok := parseDataURL(raw)
		if !ok {
			return
		}
		back, backMime, ok := parseDataURL("data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data))
		if !ok || backMime != mime || !bytes.Equal(back, data) {
			t.Fatalf("%q does not round-trip", raw)
		}
	})
}

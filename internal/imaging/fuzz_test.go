package imaging

import (
	"encoding/base64"
	"image"
	"testing"
)

func FuzzParseMask(f *testing.F) {
	picture := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	picture.Pix[3] = 255
	raw, err := EncodePNG(picture)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(raw)
	f.Add([]byte("no picture"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		mask, err := ParseMask("data:image/png;base64,"+base64.StdEncoding.EncodeToString(raw), 8, 5)
		if err != nil {
			return
		}
		if mask.Rect != image.Rect(0, 0, 8, 5) {
			t.Fatalf("mask has the size %v", mask.Rect)
		}
	})
}

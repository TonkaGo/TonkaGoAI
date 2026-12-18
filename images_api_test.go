package tonkagoai

import (
	"encoding/base64"
	"image"
	"image/color"
	"strings"
	"testing"
)

func solid(w, h int, c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	return img
}

func maskDataURL(t *testing.T, w, h int, painted image.Rectangle) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := painted.Min.Y; y < painted.Max.Y; y++ {
		for x := painted.Min.X; x < painted.Max.X; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 225, A: 255})
		}
	}
	data, err := encodePNG(img)
	if err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
}

func TestMaskCompositeKeepsOriginalOutsideMask(t *testing.T) {
	base := solid(400, 200, color.NRGBA{R: 255, A: 255})
	result := solid(200, 100, color.NRGBA{B: 255, A: 255}) // provider answers smaller
	// Studio mask at preview size (half), painted on the right half.
	mask, err := parseMask(maskDataURL(t, 200, 100, image.Rect(100, 0, 200, 100)), 400, 200)
	if err != nil {
		t.Fatal(err)
	}
	out := composite(base, result, mask)
	if out.Rect.Dx() != 400 || out.Rect.Dy() != 200 {
		t.Fatalf("composite size %v", out.Rect)
	}
	left := out.NRGBAAt(20, 100)
	right := out.NRGBAAt(380, 100)
	if left.R < 250 || left.B > 5 {
		t.Errorf("left (unmarked) changed: %+v", left)
	}
	if right.B < 250 || right.R > 5 {
		t.Errorf("right (marked) not edited: %+v", right)
	}
}

func TestMaskParsing(t *testing.T) {
	if _, err := parseMask(maskDataURL(t, 10, 10, image.Rectangle{}), 10, 10); err != errEmptyMask {
		t.Fatalf("empty mask: %v", err)
	}
	for _, bad := range []string{"data:image/jpeg;base64,AAAA", "https://evil.example/m.png", "data:image/png;base64,!!!"} {
		if _, err := parseMask(bad, 10, 10); err == nil {
			t.Errorf("bad mask %q accepted", bad)
		}
	}
	small := image.NewAlpha(image.Rect(0, 0, 2, 1))
	small.Pix[0] = 255
	data, err := openAIMask(small)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeImage(data)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.NRGBAAt(0, 0).A != 0 || decoded.NRGBAAt(1, 0).A != 255 {
		t.Fatalf("OpenAI mask must be transparent where painted: %v %v", decoded.NRGBAAt(0, 0), decoded.NRGBAAt(1, 0))
	}
}

func TestFitResultKeepsWorkingSizeForSameAspect(t *testing.T) {
	base := solid(1200, 800, color.NRGBA{A: 255})
	if got := fitResult(base, solid(1536, 1024, color.NRGBA{A: 255})); got.Rect.Dx() != 1200 || got.Rect.Dy() != 800 {
		t.Fatalf("same aspect: %v", got.Rect)
	}
	if got := fitResult(base, solid(1024, 1024, color.NRGBA{A: 255})); got.Rect.Dx() != 1024 {
		t.Fatalf("other aspect must stay: %v", got.Rect)
	}
}

func TestImagePromptAndTools(t *testing.T) {
	if _, err := imagePrompt(imageEditRequest{}); err == nil {
		t.Fatal("empty prompt accepted")
	}
	if _, err := imagePrompt(imageEditRequest{Preset: "unknown"}); err == nil {
		t.Fatal("unknown preset accepted")
	}
	if _, err := imagePrompt(imageEditRequest{Prompt: strings.Repeat("x", maxImagePrompt+1)}); err == nil {
		t.Fatal("overlong prompt accepted")
	}
	prompt, err := imagePrompt(imageEditRequest{Preset: "enhance", Prompt: "wärmer"})
	if err != nil || !strings.Contains(prompt, "wärmer") || !strings.Contains(prompt, "Improve") {
		t.Fatalf("prompt %q, %v", prompt, err)
	}
	if !presetNeedsMask("remove-object") || presetNeedsMask("enhance") {
		t.Fatal("mask presets wrong")
	}
	if !previewTokenPattern.MatchString(strings.Repeat("a", 48)) || previewTokenPattern.MatchString("../x") {
		t.Fatal("token pattern wrong")
	}
	if err := (&aiBundle{}).Integration().Validate(); err != nil {
		t.Fatalf("integration invalid: %v", err)
	}
}

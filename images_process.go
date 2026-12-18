package tonkagoai

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"  // decode provider answers
	_ "image/jpeg" // decode provider answers
	"image/png"
	"math"
	"strings"

	"encoding/base64"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // decode provider answers
)

// Image limits of the AI image editing.
const (
	// aiImageWorkSide caps the long side of the image the edit works on
	// (and stores); larger originals are scaled down for the edit.
	aiImageWorkSide = 4096
	// aiImageInputSide caps the image sent to the provider.
	aiImageInputSide = 1536
	// aiImageDisplaySide caps the preview the studio canvas loads.
	aiImageDisplaySide = 1600
	// aiImageMaxPixels refuses decompression bombs in provider answers
	// and masks.
	aiImageMaxPixels = 40_000_000
	aiMaskMaxBytes   = 8 << 20
)

var errEmptyMask = errors.New("empty mask")

// decodeImage decodes PNG/JPEG/GIF/WebP after checking the size.
func decodeImage(data []byte) (*image.NRGBA, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("Bild nicht lesbar: %w", err)
	}
	if config.Width < 1 || config.Height < 1 || config.Width*config.Height > aiImageMaxPixels {
		return nil, fmt.Errorf("Bildgröße %dx%d wird nicht unterstützt", config.Width, config.Height)
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("Bild nicht lesbar: %w", err)
	}
	return toNRGBA(decoded), nil
}

func toNRGBA(src image.Image) *image.NRGBA {
	if n, ok := src.(*image.NRGBA); ok && n.Rect.Min == (image.Point{}) {
		return n
	}
	bounds := src.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(out, out.Rect, src, bounds.Min, draw.Src)
	return out
}

// fitSide returns width x height scaled so the long side is <= limit.
func fitSide(width, height, limit int) (int, int) {
	if width <= limit && height <= limit {
		return width, height
	}
	if width >= height {
		return limit, max(1, int(math.Round(float64(height)*float64(limit)/float64(width))))
	}
	return max(1, int(math.Round(float64(width)*float64(limit)/float64(height)))), limit
}

// scaleImage resizes with Catmull-Rom (same size returns src).
func scaleImage(src *image.NRGBA, width, height int) *image.NRGBA {
	if src.Rect.Dx() == width && src.Rect.Dy() == height {
		return src
	}
	out := image.NewNRGBA(image.Rect(0, 0, width, height))
	xdraw.CatmullRom.Scale(out, out.Rect, src, src.Rect, xdraw.Src, nil)
	return out
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// parseMask reads the studio mask (PNG data URL; painted pixels are
// opaque) and scales its alpha to width x height. errEmptyMask when
// nothing is painted.
func parseMask(dataURL string, width, height int) (*image.Alpha, error) {
	meta, encoded, ok := strings.Cut(strings.TrimPrefix(dataURL, "data:"), ",")
	if !ok || !strings.HasPrefix(dataURL, "data:image/png;base64,") || meta != "image/png;base64" {
		return nil, fmt.Errorf("Maske muss ein PNG sein")
	}
	if len(encoded) > aiMaskMaxBytes*4/3+4 {
		return nil, fmt.Errorf("Maske ist zu groß")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("Maske nicht lesbar")
	}
	config, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 4096 || config.Height > 4096 {
		return nil, fmt.Errorf("Maske nicht lesbar")
	}
	decoded, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("Maske nicht lesbar")
	}
	small := image.NewAlpha(image.Rect(0, 0, config.Width, config.Height))
	painted := false
	for y := 0; y < config.Height; y++ {
		for x := 0; x < config.Width; x++ {
			_, _, _, a := decoded.At(x+decoded.Bounds().Min.X, y+decoded.Bounds().Min.Y).RGBA()
			if a > 0x1000 {
				small.Pix[y*small.Stride+x] = 255
				painted = true
			}
		}
	}
	if !painted {
		return nil, errEmptyMask
	}
	return scaleAlpha(small, width, height), nil
}

func scaleAlpha(src *image.Alpha, width, height int) *image.Alpha {
	if src.Rect.Dx() == width && src.Rect.Dy() == height {
		return src
	}
	out := image.NewAlpha(image.Rect(0, 0, width, height))
	xdraw.ApproxBiLinear.Scale(out, out.Rect, src, src.Rect, xdraw.Src, nil)
	return out
}

// openAIMask turns a painted mask into the OpenAI edit mask: the image
// size, transparent where the model may paint, opaque elsewhere.
func openAIMask(mask *image.Alpha) ([]byte, error) {
	out := image.NewNRGBA(mask.Rect)
	for i, a := range mask.Pix {
		out.Pix[i*4+3] = 255 - a
	}
	return encodePNG(out)
}

// markedImage tints the painted area red (for models without masks).
func markedImage(img *image.NRGBA, mask *image.Alpha) ([]byte, error) {
	out := image.NewNRGBA(img.Rect)
	copy(out.Pix, img.Pix)
	tint := color.NRGBA{R: 225, G: 29, B: 72, A: 255}
	for y := 0; y < out.Rect.Dy(); y++ {
		for x := 0; x < out.Rect.Dx(); x++ {
			a := float64(mask.Pix[y*mask.Stride+x]) / 255 * 0.55
			if a == 0 {
				continue
			}
			i := y*out.Stride + x*4
			out.Pix[i] = uint8(float64(out.Pix[i])*(1-a) + float64(tint.R)*a)
			out.Pix[i+1] = uint8(float64(out.Pix[i+1])*(1-a) + float64(tint.G)*a)
			out.Pix[i+2] = uint8(float64(out.Pix[i+2])*(1-a) + float64(tint.B)*a)
		}
	}
	return encodePNG(out)
}

// featherMask softens the mask edge (box blur, two passes) so the
// edited area blends into the original.
func featherMask(mask *image.Alpha) *image.Alpha {
	w, h := mask.Rect.Dx(), mask.Rect.Dy()
	radius := max(2, int(math.Round(float64(max(w, h))*0.004)))
	tmp := make([]int, w*h)
	out := image.NewAlpha(mask.Rect)
	for pass := 0; pass < 2; pass++ {
		src := mask.Pix
		if pass == 1 {
			src = out.Pix
		}
		// horizontal
		for y := 0; y < h; y++ {
			sum, count := 0, 0
			for x := -radius; x < w; x++ {
				if x+radius < w {
					sum += int(src[y*mask.Stride+x+radius])
					count++
				}
				if x-radius-1 >= 0 {
					sum -= int(src[y*mask.Stride+x-radius-1])
					count--
				}
				if x >= 0 {
					tmp[y*w+x] = sum / max(1, count)
				}
			}
		}
		// vertical
		for x := 0; x < w; x++ {
			sum, count := 0, 0
			for y := -radius; y < h; y++ {
				if y+radius < h {
					sum += tmp[(y+radius)*w+x]
					count++
				}
				if y-radius-1 >= 0 {
					sum -= tmp[(y-radius-1)*w+x]
					count--
				}
				if y >= 0 {
					out.Pix[y*out.Stride+x] = uint8(sum / max(1, count))
				}
			}
		}
	}
	return out
}

// composite keeps the original outside the (feathered) mask and takes
// the provider result inside it, at the original resolution.
func composite(base, result *image.NRGBA, mask *image.Alpha) *image.NRGBA {
	scaled := scaleImage(result, base.Rect.Dx(), base.Rect.Dy())
	out := image.NewNRGBA(base.Rect)
	copy(out.Pix, base.Pix)
	draw.DrawMask(out, out.Rect, scaled, image.Point{}, featherMask(mask), image.Point{}, draw.Over)
	return out
}

// fitResult brings a whole-image result back to the working size when
// the aspect ratio is (nearly) unchanged; otherwise it stays as is,
// capped at the working size.
func fitResult(base, result *image.NRGBA) *image.NRGBA {
	bw, bh := float64(base.Rect.Dx()), float64(base.Rect.Dy())
	rw, rh := float64(result.Rect.Dx()), float64(result.Rect.Dy())
	if math.Abs(bw/bh-rw/rh)/(bw/bh) < 0.03 {
		return scaleImage(result, base.Rect.Dx(), base.Rect.Dy())
	}
	w, h := fitSide(result.Rect.Dx(), result.Rect.Dy(), aiImageWorkSide)
	return scaleImage(result, w, h)
}

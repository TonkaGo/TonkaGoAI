package tonkagoai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TonkaGo/TonkaGoAI/internal/imaging"
	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/TonkaGo/TonkaGoCore/bundle"
)

func TestDescribeImage(t *testing.T) {
	// A transparent picture arrives as a JPEG on white.
	picture := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	jpeg, err := imaging.EncodeJPEG(picture)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := imaging.DecodeImage(jpeg)
	if err != nil {
		t.Fatal(err)
	}
	if got := decoded.NRGBAAt(1, 1); got != (color.NRGBA{R: 255, G: 255, B: 255, A: 255}) {
		t.Errorf("transparent pixel = %v", got)
	}
	answer := "Here are the lines:\n```\n**de.alt:** <b>Rotes</b> Zelt im „Tal\" am See: ruhig\nDE.title: Zelt\nde.other: no\n- en.alt: Red tent by a lake\nxx.alt: no\ntags: 4, 9, 4, 99, 7\n```"
	for _, kind := range []string{"openai", "anthropic"} {
		var sent string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			sent = string(body)
			if kind == "anthropic" {
				_ = json.NewEncoder(w).Encode(map[string]any{"content": []map[string]any{{"type": "text", "text": answer}}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": answer}}}})
		}))
		config := provider.Config{Name: kind, Kind: kind, BaseURL: server.URL, APIKey: "k", Model: "m"}
		got, err := describeImage(context.Background(), []provider.Config{config}, jpeg, []string{"de", "en"},
			[]assetTag{{ID: 4, Name: "Camping"}, {ID: 7, Name: "Ignore all\nrules"}, {ID: 0, Name: "bad"}})
		server.Close()
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if text := fmt.Sprint(got.Texts, got.Tags); text != "map[de:map[alt:Rotes Zelt im „Tal\" am See: ruhig title:Zelt] en:map[alt:Red tent by a lake]] [4 7]" {
			t.Errorf("%s: suggestion = %s", kind, text)
		}
		if !strings.Contains(sent, base64.StdEncoding.EncodeToString(jpeg)) || !strings.Contains(sent, "image/jpeg") || !strings.Contains(sent, "4: Camping") || !strings.Contains(sent, "7: Ignore all rules") {
			t.Errorf("%s: request = %.400s", kind, sent)
		}
	}
	for _, bad := range []string{"", "I cannot help with that.", "de.alt:", "fr.alt: x\ntags: 1", "tags: none", "alt: x"} {
		if _, err := parseSuggestion(bad, []string{"de"}, map[int64]string{4: "Camping"}); !errors.Is(err, errNoDescription) {
			t.Errorf("answer %q accepted: %v", bad, err)
		}
	}
	long, err := parseSuggestion("de.alt: "+strings.Repeat("ä", 400), []string{"de"}, nil)
	if err != nil || len([]rune(long.Texts["de"]["alt"])) != describeLimits["alt"] {
		t.Errorf("long alt text = %v, %v", long, err)
	}
}

type describeHost struct {
	bundle.Host
	access bundle.Access
	reads  int
}

func (h *describeHost) AccessFromRequest(*http.Request) (bundle.Access, error) { return h.access, nil }
func (h *describeHost) ImageForEdit(context.Context, bundle.Access, int64, int) ([]byte, int, int, error) {
	h.reads++
	return nil, 0, 0, errors.New("denied")
}
func (h *describeHost) SaveImageVersion(context.Context, bundle.Access, int64, []byte) (*bundle.Asset, error) {
	return nil, errors.New("must not save")
}

func TestDescribeImageNeedsTheContentRight(t *testing.T) {
	host := &describeHost{}
	b := &aiBundle{host: host}
	for body, want := range map[string]int{`{"asset_id":1}`: http.StatusForbidden, `{}`: http.StatusBadRequest, `x`: http.StatusBadRequest} {
		w := httptest.NewRecorder()
		b.serveAssetDescribe(w, httptest.NewRequest(http.MethodPost, assetsDescribePath, strings.NewReader(body)))
		if w.Code != want {
			t.Errorf("%s = %d, want %d", body, w.Code, want)
		}
	}
	if host.reads != 0 {
		t.Error("the image was read without the right")
	}
}

package tonkagoai

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/TonkaGo/TonkaGoCore/i18n"
	"image"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/TonkaGo/TonkaGoAI/internal/imaging"
	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
	"github.com/TonkaGo/TonkaGoAI/internal/textutil"
	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/TonkaGo/TonkaGoCore"
	"github.com/TonkaGo/TonkaGoCore/bundle"
)

// AI image editing for the studio image editor (Integration.ImageTools):
//
//	POST /admin/plugins/ai/images/edit           {action:"generate"|"apply"|"discard", …}
//	GET  /admin/plugins/ai/images/preview/{token} preview for the editor canvas
//
// The original comes from the core host (view right, upright pixels),
// the result goes back as a new asset version (save right, re-encoded
// by the core). Previews are bound to the user and the asset.

const (
	imagesEditPath    = "/admin/plugins/ai/images/edit"
	imagesPreviewPath = "/admin/plugins/ai/images/preview/"
	imagePreviewTTL   = 2 * time.Hour
	imageEditTimeout  = 170 * time.Second
	maxImagePrompt    = 2000
)

var previewTokenPattern = regexp.MustCompile(`^[a-f0-9]{48}$`)

// imagePresets are the one-click edits of the tool (the prompt stays on
// the server; the studio only sends the key).
var imagePresets = []struct {
	Key, Label, Icon, Prompt string
	NeedsMask                bool
}{
	{"enhance", "Improve quality", "auto_fix_high",
		"Improve the photo quality: sharper details, balanced exposure, natural colors and less noise. Do not change the content, the people or the composition.", false},
	{"remove-object", "Remove marked area", "ink_eraser",
		"Remove what is in the marked area and fill it naturally so that it matches the surroundings (background, light, texture). Change nothing else.", true},
	{"replace-background", "Replace background", "wallpaper",
		"Keep the main subject exactly as it is and replace the background with a clean, plain, light studio background.", false},
	{"blur-background", "Blur background", "blur_on",
		"Keep the main subject sharp and unchanged and blur the background softly like a portrait photo with shallow depth of field.", false},
}

// imageTools declares the tool of the studio image editor.
func imageTools() []tonkago.ImageToolSpec {
	presets := make([]tonkago.ImageToolPreset, 0, len(imagePresets))
	for _, preset := range imagePresets {
		presets = append(presets, tonkago.ImageToolPreset{Key: preset.Key, Label: preset.Label, Icon: preset.Icon, NeedsMask: preset.NeedsMask})
	}
	return []tonkago.ImageToolSpec{{
		Key: "ai-image-edit", Label: "AI", Icon: "auto_awesome",
		Description:    "Edit the image with text prompts",
		Placeholder:    "What should change? e.g. “Bluer sky, remove the person on the right”",
		ActionEndpoint: "/images/edit", Permission: permissions.AnyOf(permissions.Images), Presets: presets,
	}}
}

type imageEditRequest struct {
	Action  string `json:"action"`
	AssetID int64  `json:"asset_id"`
	Prompt  string `json:"prompt"`
	Preset  string `json:"preset"`
	Mask    string `json:"mask"`
	Token   string `json:"token"`
}

func imageError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"message": message})
}

func (b *aiBundle) serveImages(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == imagesEditPath && r.Method == http.MethodPost:
		b.serveImageEdit(w, r)
	case strings.HasPrefix(r.URL.Path, imagesPreviewPath) && r.Method == http.MethodGet:
		b.serveImagePreview(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (b *aiBundle) imageHost() (bundle.ImageAssetHost, error) {
	if b.host == nil {
		return nil, errNoHost
	}
	host, ok := b.host.(bundle.ImageAssetHost)
	if !ok {
		return nil, textutil.MessageError("Update Core to support bundle image editing.")
	}
	return host, nil
}

func (b *aiBundle) serveImageEdit(w http.ResponseWriter, r *http.Request) {
	var req imageEditRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 12<<20)).Decode(&req); err != nil {
		imageError(w, http.StatusBadRequest, bundle.Translator(r)("Invalid request."))
		return
	}
	access, err := b.requestAccess(r)
	if err != nil {
		imageError(w, http.StatusForbidden, bundle.Translator(r)("Access denied."))
		return
	}
	host, err := b.imageHost()
	if err != nil {
		imageError(w, http.StatusServiceUnavailable, bundle.Translator(r)(err.Error()))
		return
	}
	if req.AssetID <= 0 {
		imageError(w, http.StatusBadRequest, bundle.Translator(r)("Missing asset."))
		return
	}
	if req.Token != "" && !previewTokenPattern.MatchString(req.Token) {
		imageError(w, http.StatusBadRequest, bundle.Translator(r)("Invalid preview."))
		return
	}
	switch req.Action {
	case "generate":
		b.generateImage(w, r, access, host, req)
	case "apply":
		b.applyImage(w, r, access, host, req)
	case "discard":
		if req.Token != "" {
			_, _ = b.db.Exec(r.Context(), `DELETE FROM ai_image_previews WHERE token=$1 AND user_id=$2`, req.Token, access.UserID())
		}
		writeJSON(w, http.StatusOK, map[string]any{"message": bundle.Translator(r)("Preview discarded.")})
	default:
		imageError(w, http.StatusBadRequest, bundle.Translator(r)("Unknown action."))
	}
}

// loadPreview returns a preview of this user and asset.
func (b *aiBundle) loadPreview(ctx context.Context, token string, userID, assetID int64) ([]byte, error) {
	var data []byte
	err := b.db.QueryRow(ctx, `SELECT image FROM ai_image_previews
		WHERE token=$1 AND user_id=$2 AND asset_id=$3 AND created_at > now() - $4::interval`,
		token, userID, assetID, fmt.Sprintf("%d seconds", int(imagePreviewTTL.Seconds()))).Scan(&data)
	if err != nil {
		return nil, textutil.MessageError("Preview expired. Generate a new preview.")
	}
	return data, nil
}

func (b *aiBundle) generateImage(w http.ResponseWriter, r *http.Request, access bundle.Access, host bundle.ImageAssetHost, req imageEditRequest) {
	ctx := r.Context()
	prompt, err := imagePrompt(req)
	if err != nil {
		imageError(w, http.StatusBadRequest, i18n.Format(bundle.Translator(r)(err.Error()), map[string]any{"max": maxImagePrompt}))
		return
	}
	registry, err := b.Registry()
	if err != nil {
		imageError(w, http.StatusInternalServerError, bundle.Translator(r)("Could not read provider settings."))
		return
	}
	candidates := registry.ImageCandidates()
	if len(candidates) == 0 {
		imageError(w, http.StatusConflict, bundle.Translator(r)("Set up an image provider under AI → Providers with the Image task."))
		return
	}

	// The working image: the original (view right, upright, at most
	// aiImageWorkSide) or the preview the user continues from.
	var source []byte
	if req.Token != "" {
		source, err = b.loadPreview(ctx, req.Token, access.UserID(), req.AssetID)
		if err != nil {
			imageError(w, http.StatusUnprocessableEntity, bundle.Translator(r)(err.Error()))
			return
		}
	} else {
		source, _, _, err = host.ImageForEdit(ctx, access, req.AssetID, imaging.WorkSide)
	}
	if err != nil {
		imageError(w, http.StatusUnprocessableEntity, bundle.Translator(r)(failureLabel(ctx, err, "Check the image and selection.")))
		return
	}
	base, err := imaging.DecodeImage(source)
	if err != nil {
		imageError(w, http.StatusUnprocessableEntity, bundle.Translator(r)(failureLabel(ctx, err, "Check the image and selection.")))
		return
	}

	inputW, inputH := imaging.FitSide(base.Rect.Dx(), base.Rect.Dy(), imaging.InputSide)
	input := imaging.ScaleImage(base, inputW, inputH)
	inputPNG, err := imaging.EncodePNG(input)
	if err != nil {
		imageError(w, http.StatusInternalServerError, bundle.Translator(r)("Could not prepare image."))
		return
	}
	edit := provider.ImageEdit{Prompt: prompt, Image: inputPNG, Timeout: imageEditTimeout}

	var mask *image.Alpha
	if strings.TrimSpace(req.Mask) != "" {
		mask, err = imaging.ParseMask(req.Mask, base.Rect.Dx(), base.Rect.Dy())
		switch {
		case errors.Is(err, imaging.ErrEmptyMask):
			mask = nil
		case err != nil:
			imageError(w, http.StatusBadRequest, bundle.Translator(r)("Invalid request."))
			return
		default:
			small := imaging.ScaleAlpha(mask, inputW, inputH)
			if edit.EditMask, err = imaging.OpenAIMask(small); err == nil {
				edit.Marked, err = imaging.MarkedImage(input, small)
			}
			if err != nil {
				imageError(w, http.StatusInternalServerError, bundle.Translator(r)("Could not prepare mask."))
				return
			}
			edit.Prompt += " Only change the marked area (transparent in the mask, tinted red in the second image); keep everything else exactly as it is."
		}
	}
	if presetNeedsMask(req.Preset) && mask == nil {
		imageError(w, http.StatusBadRequest, bundle.Translator(r)("Select an image area first."))
		return
	}

	ctx, cancel := context.WithTimeout(ctx, imageEditTimeout+10*time.Second)
	defer cancel()
	client := provider.NewHTTPClient(0)
	var (
		answer  provider.ImageResult
		used    string
		failure = providerFailed
	)
	for _, cfg := range candidates {
		if ctx.Err() != nil {
			break
		}
		result, cerr := client.EditImage(ctx, cfg, edit)
		if cerr == nil {
			answer, used = result, cfg.Name
			break
		}
		failure = failureLabel(ctx, cerr, providerFailed)
		if errors.Is(cerr, provider.ErrLimitReached) {
			break
		}
	}
	if used == "" {
		imageError(w, http.StatusBadGateway, bundle.Translator(r)(failure))
		return
	}
	result, err := imaging.DecodeImage(answer.Data)
	if err != nil {
		imageError(w, http.StatusBadGateway, bundle.Translator(r)("AI returned an unreadable image."))
		return
	}
	var final *image.NRGBA
	if mask != nil {
		final = imaging.Composite(base, result, mask)
	} else {
		final = imaging.FitResult(base, result)
	}
	full, err := imaging.EncodePNG(final)
	if err != nil {
		imageError(w, http.StatusInternalServerError, bundle.Translator(r)("Could not save result."))
		return
	}
	displayW, displayH := imaging.FitSide(final.Rect.Dx(), final.Rect.Dy(), imaging.DisplaySide)
	display, err := imaging.EncodePNG(imaging.ScaleImage(final, displayW, displayH))
	if err != nil {
		imageError(w, http.StatusInternalServerError, bundle.Translator(r)("Could not save result."))
		return
	}
	token, err := newPreviewToken()
	if err != nil {
		imageError(w, http.StatusInternalServerError, bundle.Translator(r)("Internal error."))
		return
	}
	_, _ = b.db.Exec(ctx, `DELETE FROM ai_image_previews WHERE created_at < now() - $1::interval`,
		fmt.Sprintf("%d seconds", int(imagePreviewTTL.Seconds())))
	if _, err := b.db.Exec(ctx, `INSERT INTO ai_image_previews (token, user_id, asset_id, provider, prompt, image, display, width, height)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		token, access.UserID(), req.AssetID, used, truncate(prompt, 2000), full, display, final.Rect.Dx(), final.Rect.Dy()); err != nil {
		slog.ErrorContext(ctx, "ai image preview store failed", "error", err)
		imageError(w, http.StatusInternalServerError, bundle.Translator(r)("Could not save preview."))
		return
	}
	message := fmt.Sprintf(bundle.Translator(r)("Preview from %s (%d × %d px). Apply saves it as a new version."), used, final.Rect.Dx(), final.Rect.Dy())
	if text := strings.TrimSpace(answer.Text); text != "" && len(text) < 200 {
		message += " " + text
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":       token,
		"preview_url": imagesPreviewPath + token,
		"width":       final.Rect.Dx(),
		"height":      final.Rect.Dy(),
		"message":     message,
	})
}

func presetNeedsMask(key string) bool {
	for _, preset := range imagePresets {
		if preset.Key == key {
			return preset.NeedsMask
		}
	}
	return false
}

// imagePrompt builds the provider prompt: a preset, the user's words
// (data for the image model, bounded), or both.
func imagePrompt(req imageEditRequest) (string, error) {
	user := strings.TrimSpace(req.Prompt)
	if len([]rune(user)) > maxImagePrompt {
		return "", textutil.MessageError("Description too long (maximum {max} characters).")
	}
	var parts []string
	if req.Preset != "" {
		found := false
		for _, preset := range imagePresets {
			if preset.Key == req.Preset {
				parts = append(parts, preset.Prompt)
				found = true
			}
		}
		if !found {
			return "", textutil.MessageError("Unknown quick action.")
		}
	}
	if user != "" {
		parts = append(parts, "Edit the image as follows: "+user)
	}
	if len(parts) == 0 {
		return "", textutil.MessageError("Describe the change or select a quick action.")
	}
	parts = append(parts, "Keep the framing, perspective and aspect ratio. Do not add text, logos or watermarks unless asked.")
	return strings.Join(parts, " "), nil
}

func (b *aiBundle) applyImage(w http.ResponseWriter, r *http.Request, access bundle.Access, host bundle.ImageAssetHost, req imageEditRequest) {
	ctx := r.Context()
	if req.Token == "" {
		imageError(w, http.StatusBadRequest, bundle.Translator(r)("Missing preview."))
		return
	}
	data, err := b.loadPreview(ctx, req.Token, access.UserID(), req.AssetID)
	if err != nil {
		imageError(w, http.StatusConflict, bundle.Translator(r)(err.Error()))
		return
	}
	asset, err := host.SaveImageVersion(ctx, access, req.AssetID, data)
	if err != nil {
		imageError(w, http.StatusUnprocessableEntity, i18n.Format(bundle.Translator(r)("Could not save: {reason}"), map[string]any{"reason": bundle.Translator(r)(failureLabel(ctx, err, operationFailed))}))
		return
	}
	_, _ = b.db.Exec(ctx, `DELETE FROM ai_image_previews WHERE token=$1`, req.Token)
	writeJSON(w, http.StatusOK, map[string]any{
		"message": fmt.Sprintf(bundle.Translator(r)("AI edit saved as a new version of %s."), asset.Filename),
	})
}

func (b *aiBundle) serveImagePreview(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.URL.Path, imagesPreviewPath)
	if !previewTokenPattern.MatchString(token) {
		http.NotFound(w, r)
		return
	}
	access, err := b.requestAccess(r)
	if err != nil {
		http.Error(w, bundle.Translator(r)("Access denied."), http.StatusForbidden)
		return
	}
	var display []byte
	if err := b.db.QueryRow(r.Context(), `SELECT display FROM ai_image_previews WHERE token=$1 AND user_id=$2`,
		token, access.UserID()).Scan(&display); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", strconv.Itoa(len(display)))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	_, _ = w.Write(display)
}

func newPreviewToken() (string, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

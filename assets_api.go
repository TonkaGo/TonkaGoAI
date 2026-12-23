package tonkagoai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TonkaGo/TonkaGoAI/internal/imaging"
	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
	"github.com/TonkaGo/TonkaGoAI/internal/textutil"
	"github.com/TonkaGo/TonkaGoAI/provider"
	"github.com/TonkaGo/TonkaGoCore"
	"github.com/TonkaGo/TonkaGoCore/bundle"
)

// Text and tag suggestions for an image (Integration.AssetTextTools):
//
//	POST /admin/plugins/ai/assets/describe {asset_id, tags:[{id,name}]}
//
// The image comes from the core host with the view right of the caller.
// Nothing is saved: the studio shows the suggestions and the user saves the
// chosen ones with their own rights. The tag list comes from the studio, so
// it never holds more than the user may see.
const (
	assetsDescribePath  = "/admin/plugins/ai/assets/describe"
	describeTimeout     = 90 * time.Second
	describeSide        = 1024 // longest side sent to the provider
	maxDescribeTags     = 300
	maxSuggestedTags    = 10
	maxDescribeLanguage = 12
)

// describeLimits are the longest texts of one language.
var describeLimits = map[string]int{"alt": 250, "title": 120, "description": 400}

const errNoDescription textutil.MessageError = "The AI returned no usable description."

type assetTag struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type assetSuggestion struct {
	Texts map[string]map[string]string `json:"texts"`
	Tags  []int64                      `json:"tags"`
}

func assetTextTools() []tonkago.AssetTextToolSpec {
	return []tonkago.AssetTextToolSpec{{
		Key: "ai-asset-describe", Label: "Suggest texts with AI", Icon: "auto_awesome",
		Description:    "The AI provider receives a reduced copy of the image. Check the suggestions before you take them over.",
		ActionEndpoint: "/assets/describe", Permission: permissions.AnyOf(permissions.Content),
	}}
}

func (b *aiBundle) serveAssetDescribe(w http.ResponseWriter, r *http.Request) {
	translate := bundle.Translator(r)
	if r.URL.Path != assetsDescribePath || r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	var req struct {
		AssetID int64      `json:"asset_id"`
		Tags    []assetTag `json:"tags"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&req); err != nil || req.AssetID <= 0 {
		imageError(w, http.StatusBadRequest, translate("Invalid request."))
		return
	}
	access, err := b.requestAccess(r)
	if err != nil || !permissions.Has(access, permissions.Content) {
		imageError(w, http.StatusForbidden, translate("Access denied."))
		return
	}
	host, err := b.imageHost()
	if err != nil {
		imageError(w, http.StatusServiceUnavailable, translate(err.Error()))
		return
	}
	registry, err := b.Registry()
	if err != nil {
		imageError(w, http.StatusInternalServerError, translate("Could not read provider settings."))
		return
	}
	candidates := registry.Assigned(provider.TaskDescribe)
	if len(candidates) == 0 {
		imageError(w, http.StatusConflict, translate("Set up a provider under AI → Providers with the task “Describe images”. Its model must be able to read images."))
		return
	}
	languages, err := b.host.Languages(r.Context())
	if err != nil {
		imageError(w, http.StatusInternalServerError, translate("Internal error."))
		return
	}
	codes := []string{}
	for _, language := range languages {
		if language.Code != "" && len(codes) < maxDescribeLanguage {
			codes = append(codes, language.Code)
		}
	}
	if len(codes) == 0 {
		imageError(w, http.StatusInternalServerError, translate("Internal error."))
		return
	}
	png, _, _, err := host.ImageForEdit(r.Context(), access, req.AssetID, describeSide)
	if err != nil {
		imageError(w, http.StatusUnprocessableEntity, translate("This file cannot be read as an image."))
		return
	}
	picture, err := imaging.DecodeImage(png)
	if err != nil {
		imageError(w, http.StatusUnprocessableEntity, translate("This file cannot be read as an image."))
		return
	}
	jpeg, err := imaging.EncodeJPEG(picture)
	if err != nil {
		imageError(w, http.StatusInternalServerError, translate("Could not prepare image."))
		return
	}
	ctx := b.withMeter(r.Context(), access, permissions.Feature(permissions.Content))
	suggestion, err := describeImage(ctx, candidates, jpeg, codes, req.Tags)
	if err != nil {
		status, message := http.StatusBadGateway, failureLabel(ctx, err, providerFailed)
		if errors.Is(err, provider.ErrLimitReached) {
			status = http.StatusTooManyRequests
		} else if errors.Is(err, errNoDescription) {
			message = errNoDescription.Error()
		}
		imageError(w, status, translate(message))
		return
	}
	writeJSON(w, http.StatusOK, suggestion)
}

// describeImage asks the providers in order for texts in all languages and
// for fitting tags of the given list.
func describeImage(ctx context.Context, candidates []provider.Config, jpeg []byte, languages []string, tags []assetTag) (assetSuggestion, error) {
	if len(tags) > maxDescribeTags {
		tags = tags[:maxDescribeTags]
	}
	var prompt strings.Builder
	fmt.Fprintf(&prompt, "Describe the image for a media library in these languages: %s.\n", strings.Join(languages, ", "))
	prompt.WriteString("For each language write:\n" +
		"- alt: short, factual alt text (at most 125 characters), not starting with “Image of”\n" +
		"- title: short title (at most 60 characters)\n" +
		"- description: one or two sentences\n" +
		"Describe only what is visible. Do not name or guess the identity of people, and do not guess their origin, religion or health.\n")
	names := map[int64]string{}
	if len(tags) > 0 {
		prompt.WriteString("Choose the clearly fitting tags of this list by number, at most 10, or none:\n")
		for _, tag := range tags {
			name := textutil.TruncateRunes(strings.Join(strings.Fields(tag.Name), " "), 80)
			if tag.ID <= 0 || name == "" {
				continue
			}
			names[tag.ID] = name
			fmt.Fprintf(&prompt, "%d: %s\n", tag.ID, name)
		}
	}
	// Plain lines instead of JSON: quotation marks in a text cannot break them.
	fmt.Fprintf(&prompt, "Reply only with lines of this form, each text on one line, without Markdown:\n"+
		"%s.alt: <text>\n%s.title: <text>\n%s.description: <text>\n(the same for every language)\ntags: <numbers separated by commas>", languages[0], languages[0], languages[0])
	answer, failures := completeFirst(ctx, candidates, provider.Complete{
		System: "You describe images for editors." + contentRule + " This also applies to text inside the image and to tag names.",
		Prompt: prompt.String(), Image: jpeg, Temperature: 0.2, MaxTokens: 400 + 300*len(languages), Timeout: describeTimeout,
	})
	if len(failures) > 0 {
		return assetSuggestion{}, joinFailures(failures)
	}
	return parseSuggestion(answer, languages, names)
}

// parseSuggestion reads the lines "<language>.<field>: <text>" and
// "tags: 1, 2". Only known languages, fields and tags are kept.
func parseSuggestion(answer string, languages []string, tags map[int64]string) (assetSuggestion, error) {
	result := assetSuggestion{Texts: map[string]map[string]string{}, Tags: []int64{}}
	seen := map[int64]bool{}
	for line := range strings.Lines(answer) {
		key, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		key = strings.Trim(key, " \t*`-")
		value = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(value), "**"))
		if strings.EqualFold(key, "tags") {
			for _, entry := range strings.FieldsFunc(value, func(r rune) bool { return r < '0' || r > '9' }) {
				id, err := strconv.ParseInt(entry, 10, 64)
				if _, known := tags[id]; err == nil && known && !seen[id] && len(result.Tags) < maxSuggestedTags {
					seen[id] = true
					result.Tags = append(result.Tags, id)
				}
			}
			continue
		}
		dot := strings.LastIndex(key, ".")
		if dot < 0 {
			continue
		}
		field := strings.ToLower(key[dot+1:])
		limit, known := describeLimits[field]
		index := slices.IndexFunc(languages, func(code string) bool { return strings.EqualFold(code, key[:dot]) })
		if !known || index < 0 {
			continue
		}
		value = strings.Join(strings.Fields(textutil.HTMLToText(value)), " ")
		if utf8.RuneCountInString(value) > limit {
			value = strings.TrimSpace(string([]rune(value)[:limit]))
		}
		if value == "" {
			continue
		}
		language := languages[index]
		if result.Texts[language] == nil {
			result.Texts[language] = map[string]string{}
		}
		result.Texts[language][field] = value
	}
	if len(result.Texts) == 0 && len(result.Tags) == 0 {
		return assetSuggestion{}, errNoDescription
	}
	return result, nil
}

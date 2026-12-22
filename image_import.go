package tonkagoai

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TonkaGo/TonkaGoAI/internal/permissions"
	"github.com/TonkaGo/TonkaGoCore/bundle"
	"github.com/TonkaGo/TonkaGoCore/bundle/outbound"
)

// Images from outside for the page builder. The model only names what it
// wants (search words, or an address the editor wrote in the request);
// this file searches, downloads and hands the bytes to the core, which
// checks and re-encodes them and creates an asset with its copyright.

const (
	imageImportFolder   = "/external-images"
	imageImportMax      = 6
	imageImportMaxBytes = 30 << 20
	imageImportMaxSide  = 8192
	imageImportMinSide  = 600
	imageImportAgent    = "TonkaGoAI/1.0 (+https://github.com/TonkaGo)"

	videoImportFolder   = "/external-videos"
	videoImportMax      = 2
	videoImportMaxBytes = 100 << 20
	videoImportTimeout  = 3 * time.Minute
)

// imageImportClient refuses every internal target (SSRF guard). It is a
// variable for the tests.
var imageImportClient = func() *http.Client {
	return outbound.PublicClient(60 * time.Second)
}

// externalImage is an image outside the CMS with its rights.
type externalImage struct {
	URL     string
	Title   string
	Creator string
	// License is the display name ("CC BY-SA 4.0"); "" = unknown.
	License string
	// Page is the source page that shows the license.
	Page string
	// Free images (CC0, public domain) need no credit on the page.
	Free   bool
	Width  int
	Height int
}

// credit is the line shown with the image.
func (i externalImage) credit() string {
	parts := make([]string, 0, 2)
	for _, part := range []string{i.Creator, i.License} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return strings.Join(parts, ", ")
}

// copyright is the text stored with the asset: credit and source.
func (i externalImage) copyright() string {
	source := orDefault(i.Page, i.URL)
	if credit := i.credit(); credit != "" {
		return credit + " – " + source
	}
	return "Quelle: " + source + " (Rechte ungeprüft)"
}

func licenseName(key, version string) string {
	switch key {
	case "cc0":
		return "CC0"
	case "pdm":
		return "Public Domain"
	}
	return strings.TrimSpace("CC " + strings.ToUpper(key) + " " + version)
}

// commonsFile matches the path of a file in Wikimedia Commons, as page or
// as image address (also the thumbnail form).
var commonsFile = regexp.MustCompile(`^(?:/wiki/File:([^/]+)|/wikipedia/commons/(?:thumb/)?[0-9a-f]/[0-9a-f]{2}/([^/]+))`)

// commonsFileName is the file an address of the Commons of the source
// points to: on its own host or a sister host, where the images lie.
func commonsFileName(source mediaSource, address string) string {
	api, err := url.Parse(source.URL)
	target, targetErr := url.Parse(address)
	if source.Kind != "commons" || source.Problem != "" || err != nil || targetErr != nil {
		return ""
	}
	_, domain, _ := strings.Cut(api.Hostname(), ".")
	if target.Host != api.Host && (!strings.Contains(domain, ".") || !strings.HasSuffix(target.Hostname(), "."+domain)) {
		return ""
	}
	match := commonsFile.FindStringSubmatch(target.EscapedPath())
	if match == nil {
		return ""
	}
	return orDefault(match[1], match[2])
}

// imageFromURL describes an address the editor gave. Wikimedia Commons, if
// it is a source, knows creator and license; for every other address they
// are unknown.
func imageFromURL(ctx context.Context, sources []mediaSource, address string) (externalImage, error) {
	index := slices.IndexFunc(sources, func(source mediaSource) bool { return commonsFileName(source, address) != "" })
	if index < 0 {
		return externalImage{URL: address}, nil
	}
	name, err := url.PathUnescape(commonsFileName(sources[index], address))
	if err != nil {
		return externalImage{}, fmt.Errorf("ungültige Adresse")
	}
	images, err := commonsImages(ctx, sources[index], url.Values{"titles": {"File:" + name}})
	if err != nil {
		return externalImage{}, fmt.Errorf("%s: %w", sources[index].Name, err)
	}
	if len(images) == 0 {
		return externalImage{}, fmt.Errorf("%s kennt das Bild nicht", sources[index].Name)
	}
	return images[0], nil
}

// commonsImages describes the files a query of Wikimedia Commons selects,
// in its order. With iiurlwidth the address is a scaled copy.
func commonsImages(ctx context.Context, source mediaSource, params url.Values) ([]externalImage, error) {
	type value struct {
		Value string `json:"value"`
	}
	type commonsPage struct {
		Index     int `json:"index"`
		ImageInfo []struct {
			URL    string `json:"url"`
			Thumb  string `json:"thumburl"`
			Page   string `json:"descriptionurl"`
			Width  int    `json:"width"`
			Height int    `json:"height"`
			Meta   struct {
				Name    value `json:"ObjectName"`
				Artist  value `json:"Artist"`
				License value `json:"LicenseShortName"`
			} `json:"extmetadata"`
		} `json:"imageinfo"`
	}
	var result struct {
		Query struct {
			Pages map[string]commonsPage `json:"pages"`
		} `json:"query"`
	}
	for name, value := range map[string]string{"action": "query", "format": "json", "prop": "imageinfo", "iiprop": "url|size|extmetadata"} {
		params.Set(name, value)
	}
	if err := source.get(ctx, source.URL+"?"+params.Encode(), nil, &result); err != nil {
		return nil, err
	}
	var out []externalImage
	for _, page := range slices.SortedFunc(maps.Values(result.Query.Pages), func(a, b commonsPage) int { return a.Index - b.Index }) {
		if len(page.ImageInfo) == 0 {
			continue
		}
		info := page.ImageInfo[0]
		license := pageBuilderPlain(info.Meta.License.Value, 60)
		out = append(out, externalImage{
			URL: orDefault(info.Thumb, info.URL), Title: pageBuilderPlain(info.Meta.Name.Value, 150),
			Creator: strings.Join(strings.Fields(pageBuilderPlain(info.Meta.Artist.Value, 120)), " "),
			License: license, Page: webURL(info.Page), Width: info.Width, Height: info.Height,
			Free: strings.HasPrefix(license, "CC0") || strings.EqualFold(license, "Public domain"),
		})
	}
	return out, nil
}

func webURL(value string) string {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil {
		return ""
	}
	return parsed.String()
}

// getExternal loads an address. The client decides which targets and
// redirects are allowed.
func getExternal(ctx context.Context, client *http.Client, address, accept string, header http.Header) (*http.Response, error) {
	parsed := webURL(address)
	if parsed == "" {
		return nil, fmt.Errorf("nur http- und https-Adressen sind erlaubt")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed, nil)
	if err != nil {
		return nil, fmt.Errorf("ungültige Adresse")
	}
	maps.Copy(request.Header, header)
	request.Header.Set("User-Agent", imageImportAgent)
	request.Header.Set("Accept", accept)
	response, err := client.Do(request)
	if err != nil {
		var failure *url.Error
		if errors.As(err, &failure) {
			err = failure.Err // without the address
		}
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		_ = response.Body.Close()
		return nil, newStatusError(response)
	}
	return response, nil
}

// get asks the library. A request with a key never follows a redirect, so
// the key only goes to the address in the file.
func (s mediaSource) get(ctx context.Context, address string, header http.Header, target any) error {
	client := *imageImportClient()
	if s.key != "" {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	response, err := getExternal(ctx, &client, address, "application/json", header)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	return json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(target)
}

func downloadImage(ctx context.Context, address string) ([]byte, error) {
	response, err := getExternal(ctx, imageImportClient(), address, "image/jpeg,image/png,image/webp,image/gif", nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(response.Body, imageImportMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > imageImportMaxBytes {
		return nil, fmt.Errorf("das Bild ist größer als %d MB", imageImportMaxBytes>>20)
	}
	// The bytes decide, not the header; the core decodes them afterwards.
	if !strings.HasPrefix(http.DetectContentType(data), "image/") {
		return nil, fmt.Errorf("die Adresse liefert kein Bild (nötig ist die direkte Bildadresse)")
	}
	return data, nil
}

// importVideo streams a video into an asset. The bytes decide about the
// type, not the header.
func (i *imageImporter) importVideo(ctx context.Context, video externalImage, wish imageWish) (*bundle.Asset, error) {
	client := *imageImportClient()
	client.Timeout = videoImportTimeout
	response, err := getExternal(ctx, &client, video.URL, "video/mp4,video/webm", nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.ContentLength > videoImportMaxBytes {
		return nil, fmt.Errorf("das Video ist größer als %d MB", videoImportMaxBytes>>20)
	}
	content := bufio.NewReader(response.Body)
	head, _ := content.Peek(512)
	if !strings.HasPrefix(http.DetectContentType(head), "video/") {
		return nil, fmt.Errorf("die Adresse liefert kein Video")
	}
	asset, err := i.videoHost.ImportVideo(ctx, i.access, bundle.VideoImport{
		Folder: videoImportFolder, Filename: imageFilename(video, wish), Content: content,
		Language: i.language, Title: orDefault(wish.Alt, video.Title), Copyright: video.copyright(), SourceURL: orDefault(video.Page, video.URL),
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errImageStore, err)
	}
	return asset, nil
}

func (i *imageImporter) importImage(ctx context.Context, image externalImage, wish imageWish) (*bundle.Asset, error) {
	data, err := downloadImage(ctx, image.URL)
	if err != nil {
		return nil, err
	}
	asset, err := i.host.ImportImage(ctx, i.access, bundle.ImageImport{
		Folder: imageImportFolder, Filename: imageFilename(image, wish), Data: data,
		Language: i.language, Alt: orDefault(wish.Alt, image.Title), Title: image.Title,
		Copyright: image.copyright(), SourceURL: orDefault(image.Page, image.URL),
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errImageStore, err)
	}
	return asset, nil
}

// imageWish is what the model asks for in an image field.
type imageWish struct {
	Search string
	URL    string
	Alt    string
	Credit string
}

func parseImageWish(value any) (imageWish, bool) {
	if address, ok := value.(string); ok {
		value = map[string]any{"url": address}
	}
	fields, ok := value.(map[string]any)
	if !ok {
		return imageWish{}, false
	}
	text := func(name string, maxLen int) string {
		entry, _ := fields[name].(string)
		return strings.Join(strings.Fields(pageBuilderPlain(entry, maxLen)), " ")
	}
	address, _ := fields["url"].(string)
	wish := imageWish{Search: text("search", 100), URL: strings.TrimSpace(address), Alt: text("alt", 200), Credit: text("credit", 200)}
	return wish, wish.Search != "" || wish.URL != ""
}

// importedImage is an asset created for the answer. Only code creates
// this type, so an answer can never point at an existing asset.
type importedImage struct {
	AssetID int64
	Credit  string // to show with the image ("" = none needed)
}

// imageImporter resolves the image and video wishes of one request.
type imageImporter struct {
	host bundle.ImageImportHost
	// videoHost is nil when videos cannot be imported.
	videoHost bundle.VideoImportHost
	sources   []mediaSource
	search    *mediaSearch
	videos    int
	access    bundle.Access
	prompt    string // the editor's request: only its addresses are loaded
	language  string
	count     int
	used      map[string]bool
	// present are the assets the page already shows: a search for "another
	// picture" must not find the same one again.
	present map[int64]bool
	notes   []string
}

func (b *aiBundle) newImageImporter(access bundle.Access, req pageBuilderRequest, language string) *imageImporter {
	host, ok := b.host.(bundle.ImageImportHost)
	if !ok || !permissions.Has(access, permissions.Import) {
		return nil
	}
	videoHost, _ := b.host.(bundle.VideoImportHost)
	return &imageImporter{
		host: host, videoHost: videoHost, sources: mediaSources(), search: &b.media,
		access: access, prompt: req.Prompt, language: language, used: map[string]bool{},
	}
}

// offers tells which kinds of fields can be filled.
func (i *imageImporter) offers(media string) bool {
	if i == nil || (media == mediaVideo && i.videoHost == nil) {
		return false
	}
	// An address in the request works without any library.
	return media == mediaImage || slices.ContainsFunc(i.sources, func(source mediaSource) bool { return source.offers(media) })
}

// sourceProblems lists the sources that are set up wrongly.
func (i *imageImporter) sourceProblems() []string {
	var problems []string
	for _, source := range i.sources {
		if source.Problem != "" {
			problems = append(problems, source.Name+": "+source.Problem)
		}
	}
	return problems
}

// pageAssets collects the assets in the blocks of a page.
func pageAssets(editables []bundle.Editable) map[int64]bool {
	out := map[int64]bool{}
	add := func(value any) {
		switch id := value.(type) {
		case string:
			if number, err := strconv.ParseInt(id, 10, 64); err == nil {
				out[number] = true
			}
		case float64:
			out[int64(id)] = true
		}
	}
	for _, editable := range editables {
		area, ok := strings.CutPrefix(editable.Name, "areas:")
		if !ok {
			continue
		}
		for _, brick := range pageBuilderAreaBricks(editables, area) {
			for name, value := range brick.Data {
				if !strings.Contains(name, "asset") && !strings.Contains(name, "image") {
					continue
				}
				if list, ok := value.([]any); ok {
					for _, entry := range list {
						add(entry)
					}
					continue
				}
				add(value)
			}
		}
	}
	return out
}

// resolve replaces the wishes in an answer with imported assets. Wishes
// that fail are removed; the notes say why.
func (i *imageImporter) resolve(ctx context.Context, answer *pageBuilderAnswer, catalog map[string]pageBuilderBrick, current []pageBuilderStored) {
	for index := range answer.Bricks {
		item := &answer.Bricks[index]
		brickType := item.Type
		if id := orDefault(item.ID, item.Keep); id != "" {
			found := slices.IndexFunc(current, func(brick pageBuilderStored) bool { return brick.ID == id })
			if found < 0 {
				continue
			}
			brickType = current[found].Type
		}
		for _, field := range catalog[brickType].Fields {
			value, ok := item.Fields[field.Name]
			if !ok || (field.Type != "asset" && field.Type != "assetlist") {
				continue
			}
			wishes, isList := value.([]any)
			if !isList {
				wishes = []any{value}
			}
			if field.Type == "asset" && len(wishes) > 1 {
				wishes = wishes[:1]
			}
			media, label := mediaImage, "Bild"
			if isVideoField(catalog[brickType], field) {
				media, label = mediaVideo, "Video"
			}
			var images []importedImage
			for _, entry := range wishes {
				wish, ok := parseImageWish(entry)
				if !ok {
					continue
				}
				image, err := i.load(ctx, media, wish)
				if err != nil {
					reason := providerFailed
					if err == errUnrequestedURL || err == errVideoLimit || err == errImageLimit || err == errVideoSearch {
						reason = err.Error()
					} else {
						reason = failureLabel(ctx, err, providerFailed)
					}
					i.notes = append(i.notes, label+": "+reason)
					continue
				}
				images = append(images, image)
			}
			if len(images) == 0 {
				delete(item.Fields, field.Name)
				continue
			}
			item.Fields[field.Name] = images
			i.addCredit(item.Fields, catalog[brickType], media, images)
		}
	}
	// A new block that only had an image which failed would stay empty.
	answer.Bricks = slices.DeleteFunc(answer.Bricks, func(item pageBuilderAnswerBrick) bool {
		return orDefault(item.ID, item.Keep) == "" && len(item.Fields) == 0 && hasImageField(catalog[item.Type])
	})
}

func hasImageField(brick pageBuilderBrick) bool {
	return slices.ContainsFunc(brick.Fields, func(field pageBuilderField) bool { return field.Type == "asset" || field.Type == "assetlist" })
}

// creditFields are text fields of a block that can show the credit.
var creditFields = []string{"copyright", "credit", "caption"}

func (i *imageImporter) addCredit(fields map[string]any, brick pageBuilderBrick, media string, images []importedImage) {
	var credits []string
	for _, image := range images {
		if image.Credit != "" && !slices.Contains(credits, image.Credit) {
			credits = append(credits, image.Credit)
		}
	}
	if len(credits) == 0 {
		return
	}
	credit := map[string]string{mediaImage: "Foto: ", mediaVideo: "Video: "}[media] + strings.Join(credits, "; ")
	for _, name := range creditFields {
		index := slices.IndexFunc(brick.Fields, func(field pageBuilderField) bool { return field.Name == name })
		if index < 0 || pageBuilderTextTypes[brick.Fields[index].Type] == 0 {
			continue
		}
		text, _ := fields[name].(string)
		if text = strings.TrimSpace(text); text != "" {
			credit = text + " – " + credit
		}
		fields[name] = credit
		return
	}
	i.notes = append(i.notes, "Dieser Block zeigt keinen Urhebernachweis. Bitte auf der Seite nennen: "+credit+".")
}

var (
	errUnrequestedURL = errors.New("die Adresse steht nicht im Auftrag")
	errVideoLimit     = fmt.Errorf("höchstens %d Videos pro Auftrag", videoImportMax)
	errImageLimit     = fmt.Errorf("höchstens %d Bilder pro Auftrag", imageImportMax)
	errVideoSearch    = errors.New("Videos gibt es nur über die Suche")
)

func (i *imageImporter) load(ctx context.Context, media string, wish imageWish) (importedImage, error) {
	if media == mediaVideo {
		if i.videos >= videoImportMax {
			return importedImage{}, errVideoLimit
		}
		i.videos++
		if wish.Search == "" {
			return importedImage{}, errVideoSearch
		}
		return i.find(ctx, media, wish)
	}
	if i.count >= imageImportMax {
		return importedImage{}, errImageLimit
	}
	i.count++
	if wish.URL == "" {
		return i.find(ctx, media, wish)
	}
	// The model must not choose addresses: neither invented ones nor any
	// from texts of the page.
	if webURL(wish.URL) == "" || !containsAddress(i.prompt, wish.URL) {
		return importedImage{}, errUnrequestedURL
	}
	image, err := imageFromURL(ctx, i.sources, wish.URL)
	if err != nil {
		return importedImage{}, err
	}
	if image.License == "" && wish.Credit != "" && strings.Contains(strings.ToLower(i.prompt), strings.ToLower(wish.Credit)) {
		image.Creator = wish.Credit
	}
	return i.store(ctx, media, image, wish)
}

// find asks the sources in their order until one has a usable hit.
func (i *imageImporter) find(ctx context.Context, media string, wish imageWish) (importedImage, error) {
	label, maxTries := "Bild", 8
	if media == mediaVideo {
		label, maxTries = "Video", 3
	}
	var problems []string
	present, asked := false, false
	for _, source := range i.sources {
		if !source.offers(media) {
			continue
		}
		asked = true
		hits, err := i.search.find(ctx, source, media, wish.Search)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		tries := 0
		var failure error
		for _, hit := range hits {
			if i.used[hit.URL] {
				continue
			}
			if tries++; tries > maxTries || ctx.Err() != nil {
				break
			}
			imported, err := i.store(ctx, media, hit, wish)
			switch {
			case err == nil:
				return imported, nil
			case errors.Is(err, errImagePresent):
				i.used[hit.URL], present = true, true
			case errors.Is(err, errImageStore):
				// Rights or storage problems do not get better with another hit.
				return importedImage{}, err
			default:
				failure = err
			}
		}
		if failure != nil {
			problems = append(problems, source.Name+": "+failure.Error())
		}
	}
	text := "kein passendes " + label + " mit freier Lizenz gefunden"
	if present {
		text = "kein weiteres passendes " + label + " gefunden"
	}
	if !asked {
		text = "keine Quelle für " + label + "er eingerichtet (" + mediaFilePath() + ")"
		if media == mediaVideo {
			text = "keine Quelle für Videos eingerichtet (" + mediaFilePath() + ")"
		}
	}
	if problems = append(problems, i.sourceProblems()...); len(problems) > 0 {
		text += " (" + strings.Join(problems, "; ") + ")"
	}
	return importedImage{}, errors.New(text)
}

// containsAddress looks for a whole address in the request, so that the
// beginning of a longer one does not count.
func containsAddress(prompt, address string) bool {
	for _, word := range strings.FieldsFunc(prompt, func(r rune) bool { return strings.ContainsRune(" \t\r\n<>\"'„“”«»", r) }) {
		if word == address || strings.TrimRight(word, ".,;:!?)]") == address {
			return true
		}
	}
	return false
}

var errImagePresent = errors.New("das Bild ist schon auf der Seite")

var errImageStore = errors.New("Asset anlegen")

func (i *imageImporter) store(ctx context.Context, media string, image externalImage, wish imageWish) (importedImage, error) {
	load, label := i.importImage, "Bild"
	if media == mediaVideo {
		load, label = i.importVideo, "Video"
	}
	asset, err := load(ctx, image, wish)
	if err != nil {
		return importedImage{}, err
	}
	if wish.URL == "" && i.present[asset.ID] {
		return importedImage{}, errImagePresent
	}
	i.used[image.URL] = true
	note := label + " als Asset " + asset.Path + " angelegt"
	if credit := image.credit(); credit != "" {
		note += " (" + credit + ")"
	}
	if image.License == "" {
		note += ". Lizenz unbekannt, bitte die Nutzungsrechte prüfen"
	}
	i.notes = append(i.notes, note+".")
	imported := importedImage{AssetID: asset.ID}
	if !image.Free {
		imported.Credit = image.credit()
	}
	return imported, nil
}

var imageNameUnsafe = regexp.MustCompile(`[^a-z0-9]+`)

// imageFilename is readable and the same for the same source.
func imageFilename(image externalImage, wish imageWish) string {
	name := strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "é", "e", "è", "e", "à", "a", "ç", "c").
		Replace(strings.ToLower(orDefault(image.Title, orDefault(wish.Alt, wish.Search))))
	name = strings.Trim(pageBuilderCut(strings.Trim(imageNameUnsafe.ReplaceAllString(name, "-"), "-"), 60), "-")
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(orDefault(image.Page, image.URL)))
	return fmt.Sprintf("%s-%08x", orDefault(name, "image"), hash.Sum32())
}

// isImageField reports whether an asset field of a block takes images.
// Without declared types the names decide (a video brick also uses a
// plain asset field).
func isImageField(brick pageBuilderBrick, field pageBuilderField) bool {
	if field.Type != "asset" && field.Type != "assetlist" {
		return false
	}
	if len(field.AssetTypes) > 0 {
		return slices.Contains(field.AssetTypes, "image")
	}
	name := strings.ToLower(brick.Key + " " + field.Name + " " + field.Label)
	return !slices.ContainsFunc([]string{"video", "audio", "download", "file", "document", "datei"}, func(word string) bool { return strings.Contains(name, word) })
}

// isVideoField reports whether an asset field of a block takes a video.
func isVideoField(brick pageBuilderBrick, field pageBuilderField) bool {
	if field.Type != "asset" || isImageField(brick, field) {
		return false
	}
	if len(field.AssetTypes) > 0 {
		return slices.Contains(field.AssetTypes, "video")
	}
	has := func(text string, words ...string) bool {
		return slices.ContainsFunc(words, func(word string) bool { return strings.Contains(strings.ToLower(text), word) })
	}
	return has(brick.Key+" "+field.Name+" "+field.Label, "video") &&
		!has(field.Name+" "+field.Label, "poster", "thumb", "image", "bild", "audio", "subtitle", "caption")
}

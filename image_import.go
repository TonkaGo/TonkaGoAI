package tonkagoai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tonkago/tonkago/bundle"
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
)

// Endpoints of the free image libraries (variables for the tests).
var (
	openverseURL = "https://api.openverse.org/v1/images/"
	commonsURL   = "https://commons.wikimedia.org/w/api.php"
	// imageImportClient refuses every internal target (SSRF guard).
	imageImportClient = func() *http.Client {
		client := safeHTTPClient(false)
		client.Timeout = 60 * time.Second
		return client
	}
)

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

// searchImages looks for images that may be used commercially and
// changed. Only the search words leave the CMS.
func searchImages(ctx context.Context, query string) ([]externalImage, error) {
	params := url.Values{
		"q": {query}, "license_type": {"commercial,modification"}, "mature": {"false"},
		"category": {"photograph"}, "page_size": {"20"},
	}
	var result struct {
		Results []struct {
			Title    string `json:"title"`
			URL      string `json:"url"`
			Creator  string `json:"creator"`
			License  string `json:"license"`
			Version  string `json:"license_version"`
			Page     string `json:"foreign_landing_url"`
			FileType string `json:"filetype"`
			Width    int    `json:"width"`
			Height   int    `json:"height"`
			Mature   bool   `json:"mature"`
		} `json:"results"`
	}
	if err := getImageJSON(ctx, openverseURL+"?"+params.Encode(), &result); err != nil {
		return nil, fmt.Errorf("Bildsuche: %w", err)
	}
	var out []externalImage
	for _, hit := range result.Results {
		// The license decides here, not the filter of the service.
		if hit.Mature || !slices.Contains([]string{"cc0", "pdm", "by", "by-sa"}, hit.License) || strings.EqualFold(hit.FileType, "svg") {
			continue
		}
		if max(hit.Width, hit.Height) > imageImportMaxSide || (hit.Width > 0 && max(hit.Width, hit.Height) < imageImportMinSide) {
			continue
		}
		out = append(out, externalImage{
			URL: hit.URL, Title: pageBuilderPlain(hit.Title, 150), Creator: pageBuilderPlain(hit.Creator, 120),
			License: licenseName(hit.License, hit.Version), Page: webURL(hit.Page),
			Free: hit.License == "cc0" || hit.License == "pdm", Width: hit.Width, Height: hit.Height,
		})
	}
	return out, nil
}

// commonsFile matches a Wikimedia Commons file, as page or as image
// address (also the thumbnail form).
var commonsFile = regexp.MustCompile(`^https://(?:commons\.wikimedia\.org/wiki/File:([^?#/]+)|upload\.wikimedia\.org/wikipedia/commons/(?:thumb/)?[0-9a-f]/[0-9a-f]{2}/([^?#/]+))`)

// imageFromURL describes an address the editor gave. Wikimedia Commons
// knows creator and license; for every other address they are unknown.
func imageFromURL(ctx context.Context, address string) (externalImage, error) {
	match := commonsFile.FindStringSubmatch(address)
	if match == nil {
		return externalImage{URL: address}, nil
	}
	name, err := url.PathUnescape(orDefault(match[1], match[2]))
	if err != nil {
		return externalImage{}, fmt.Errorf("ungültige Adresse")
	}
	type value struct {
		Value string `json:"value"`
	}
	var result struct {
		Query struct {
			Pages map[string]struct {
				ImageInfo []struct {
					URL    string `json:"url"`
					Page   string `json:"descriptionurl"`
					Width  int    `json:"width"`
					Height int    `json:"height"`
					Meta   struct {
						Name    value `json:"ObjectName"`
						Artist  value `json:"Artist"`
						License value `json:"LicenseShortName"`
					} `json:"extmetadata"`
				} `json:"imageinfo"`
			} `json:"pages"`
		} `json:"query"`
	}
	params := url.Values{"action": {"query"}, "format": {"json"}, "prop": {"imageinfo"}, "iiprop": {"url|size|extmetadata"}, "titles": {"File:" + name}}
	if err := getImageJSON(ctx, commonsURL+"?"+params.Encode(), &result); err != nil {
		return externalImage{}, fmt.Errorf("Wikimedia Commons: %w", err)
	}
	for _, page := range result.Query.Pages {
		if len(page.ImageInfo) == 0 {
			continue
		}
		info := page.ImageInfo[0]
		license := pageBuilderPlain(info.Meta.License.Value, 60)
		return externalImage{
			URL: info.URL, Title: pageBuilderPlain(info.Meta.Name.Value, 150),
			Creator: strings.Join(strings.Fields(pageBuilderPlain(info.Meta.Artist.Value, 120)), " "),
			License: license, Page: webURL(info.Page), Width: info.Width, Height: info.Height,
			Free: strings.HasPrefix(license, "CC0") || strings.EqualFold(license, "Public domain"),
		}, nil
	}
	return externalImage{}, fmt.Errorf("das Bild gibt es auf Wikimedia Commons nicht")
}

func webURL(value string) string {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil {
		return ""
	}
	return parsed.String()
}

func getExternal(ctx context.Context, address, accept string) (*http.Response, error) {
	parsed := webURL(address)
	if parsed == "" {
		return nil, fmt.Errorf("nur http- und https-Adressen sind erlaubt")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed, nil)
	if err != nil {
		return nil, fmt.Errorf("ungültige Adresse")
	}
	request.Header.Set("User-Agent", imageImportAgent)
	request.Header.Set("Accept", accept)
	response, err := imageImportClient().Do(request)
	if err != nil {
		var failure *url.Error
		if errors.As(err, &failure) {
			err = failure.Err // without the address
		}
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		_ = response.Body.Close()
		return nil, fmt.Errorf("HTTP-Status %d", response.StatusCode)
	}
	return response, nil
}

func getImageJSON(ctx context.Context, address string, target any) error {
	response, err := getExternal(ctx, address, "application/json")
	if err != nil {
		return err
	}
	defer response.Body.Close()
	return json.NewDecoder(io.LimitReader(response.Body, 4<<20)).Decode(target)
}

func downloadImage(ctx context.Context, address string) ([]byte, error) {
	response, err := getExternal(ctx, address, "image/jpeg,image/png,image/webp,image/gif")
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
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

// imageImporter resolves the image wishes of one request.
type imageImporter struct {
	host     bundle.ImageImportHost
	access   bundle.Access
	prompt   string // the editor's request: only its addresses are loaded
	language string
	count    int
	used     map[string]bool
	// present are the assets the page already shows: a search for "another
	// picture" must not find the same one again.
	present map[int64]bool
	notes   []string
}

func (b *aiBundle) newImageImporter(access bundle.Access, req pageBuilderRequest, language string) *imageImporter {
	host, ok := b.host.(bundle.ImageImportHost)
	if !ok || !hasAI(access, permImport) {
		return nil
	}
	return &imageImporter{host: host, access: access, prompt: req.Prompt, language: language, used: map[string]bool{}}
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
			var images []importedImage
			for _, entry := range wishes {
				wish, ok := parseImageWish(entry)
				if !ok {
					continue
				}
				image, err := i.load(ctx, wish)
				if err != nil {
					i.notes = append(i.notes, fmt.Sprintf("Bild „%s“ nicht geladen: %s.", orDefault(wish.Search, pageBuilderCut(wish.URL, 120)), err))
					continue
				}
				images = append(images, image)
			}
			if len(images) == 0 {
				delete(item.Fields, field.Name)
				continue
			}
			item.Fields[field.Name] = images
			i.addCredit(item.Fields, catalog[brickType], images)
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

func (i *imageImporter) addCredit(fields map[string]any, brick pageBuilderBrick, images []importedImage) {
	var credits []string
	for _, image := range images {
		if image.Credit != "" && !slices.Contains(credits, image.Credit) {
			credits = append(credits, image.Credit)
		}
	}
	if len(credits) == 0 {
		return
	}
	credit := "Foto: " + strings.Join(credits, "; ")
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
	i.notes = append(i.notes, "Dieser Block zeigt keinen Bildnachweis. Bitte auf der Seite nennen: "+credit+".")
}

func (i *imageImporter) load(ctx context.Context, wish imageWish) (importedImage, error) {
	if i.count >= imageImportMax {
		return importedImage{}, fmt.Errorf("höchstens %d Bilder pro Auftrag", imageImportMax)
	}
	i.count++
	if wish.URL != "" {
		// The model must not choose addresses: neither invented ones nor
		// any from texts of the page.
		if webURL(wish.URL) == "" || !containsAddress(i.prompt, wish.URL) {
			return importedImage{}, fmt.Errorf("die Adresse steht nicht im Auftrag")
		}
		image, err := imageFromURL(ctx, wish.URL)
		if err != nil {
			return importedImage{}, err
		}
		if image.License == "" && wish.Credit != "" && strings.Contains(strings.ToLower(i.prompt), strings.ToLower(wish.Credit)) {
			image.Creator = wish.Credit
		}
		return i.store(ctx, image, wish)
	}
	images, err := searchImages(ctx, wish.Search)
	if err != nil {
		return importedImage{}, err
	}
	err = errors.New("kein passendes Bild mit freier Lizenz gefunden")
	tries := 0
	for _, image := range images {
		if i.used[image.URL] {
			continue
		}
		if tries++; tries > 8 || ctx.Err() != nil {
			break
		}
		var imported importedImage
		if imported, err = i.store(ctx, image, wish); err == nil {
			return imported, nil
		}
		if errors.Is(err, errImagePresent) {
			i.used[image.URL] = true
			err = errors.New("kein weiteres passendes Bild gefunden")
			continue
		}
		// Rights or storage problems do not get better with another image.
		if errors.Is(err, errImageStore) {
			break
		}
	}
	return importedImage{}, err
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

func (i *imageImporter) store(ctx context.Context, image externalImage, wish imageWish) (importedImage, error) {
	data, err := downloadImage(ctx, image.URL)
	if err != nil {
		return importedImage{}, err
	}
	asset, err := i.host.ImportImage(ctx, i.access, bundle.ImageImport{
		Folder: imageImportFolder, Filename: imageFilename(image, wish), Data: data,
		Language: i.language, Alt: orDefault(wish.Alt, image.Title), Title: image.Title,
		Copyright: image.copyright(), SourceURL: orDefault(image.Page, image.URL),
	})
	if err != nil {
		return importedImage{}, fmt.Errorf("%w: %w", errImageStore, err)
	}
	if wish.URL == "" && i.present[asset.ID] {
		return importedImage{}, errImagePresent
	}
	i.used[image.URL] = true
	note := "Bild als Asset " + asset.Path + " angelegt"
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

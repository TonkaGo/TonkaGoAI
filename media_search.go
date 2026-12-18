package tonkagoai

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Search in the free image and video libraries. The addresses are fixed
// here, so a key is never sent anywhere else.

var (
	pexelsURL  = "https://api.pexels.com/v1"
	pixabayURL = "https://pixabay.com/api/"
)

const (
	mediaCacheEntries = 500
	mediaPauseDefault = time.Hour
	mediaPauseMax     = 24 * time.Hour
	// videoImportSide is the short side of a full HD video.
	videoImportSide       = 1080
	videoImportMaxSeconds = 60
)

type mediaSearchFunc func(ctx context.Context, key, query string) ([]externalImage, error)

type mediaLibrary struct {
	types    []string
	needsKey bool
	cache    time.Duration
	images   mediaSearchFunc
	videos   mediaSearchFunc
}

var mediaLibraries = map[string]mediaLibrary{
	"openverse": {types: []string{mediaImage}, cache: 6 * time.Hour, images: searchOpenverse},
	"commons":   {types: []string{mediaImage}, cache: 6 * time.Hour, images: searchCommons},
	"pexels":    {types: []string{mediaImage, mediaVideo}, needsKey: true, cache: 6 * time.Hour, images: searchPexels, videos: searchPexelsVideos},
	// Pixabay asks for a cache of 24 hours.
	"pixabay": {types: []string{mediaImage, mediaVideo}, needsKey: true, cache: 24 * time.Hour, images: searchPixabay, videos: searchPixabayVideos},
}

// mediaSearch remembers results and the limits of the libraries. The zero
// value is ready.
type mediaSearch struct {
	mu     sync.Mutex
	cache  map[string]mediaHits
	paused map[string]time.Time
}

type mediaHits struct {
	hits  []externalImage
	until time.Time
}

// find asks one library. A library at its limit is not asked again until
// it allows it.
func (m *mediaSearch) find(ctx context.Context, source mediaSource, media, query string) ([]externalImage, error) {
	library := mediaLibraries[source.Kind]
	search := library.images
	if media == mediaVideo {
		search = library.videos
	}
	if search == nil {
		return nil, fmt.Errorf("%s: keine Suche für diese Art", source.Name)
	}
	account := source.Kind + "|" + source.key
	entry := strings.Join([]string{source.Kind, media, strings.ToLower(query)}, "|")
	now := time.Now()
	m.mu.Lock()
	cached, known := m.cache[entry]
	paused := m.paused[account]
	m.mu.Unlock()
	if known && now.Before(cached.until) {
		return cached.hits, nil
	}
	if now.Before(paused) {
		return nil, limitError(source.Name, paused.Sub(now))
	}
	hits, err := search(ctx, source.key, query)
	var status *httpStatusError
	if errors.As(err, &status) {
		switch status.code {
		case http.StatusTooManyRequests:
			wait := min(cmp.Or(status.wait, mediaPauseDefault), mediaPauseMax)
			m.mu.Lock()
			if m.paused == nil {
				m.paused = map[string]time.Time{}
			}
			m.paused[account] = now.Add(wait)
			m.mu.Unlock()
			return nil, limitError(source.Name, wait)
		case http.StatusUnauthorized, http.StatusForbidden:
			if library.needsKey {
				return nil, fmt.Errorf("%s lehnt den API-Key ab", source.Name)
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", source.Name, err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cache == nil || len(m.cache) >= mediaCacheEntries {
		m.cache = map[string]mediaHits{}
	}
	m.cache[entry] = mediaHits{hits: hits, until: now.Add(library.cache)}
	return hits, nil
}

func limitError(name string, wait time.Duration) error {
	unit, amount := "Minuten", math.Ceil(wait.Minutes())
	if amount > 90 {
		unit, amount = "Stunden", math.Ceil(wait.Hours())
	}
	if amount <= 1 {
		return fmt.Errorf("Suchlimit von %s erreicht, wieder möglich in einer Minute", name)
	}
	return fmt.Errorf("Suchlimit von %s erreicht, wieder möglich in etwa %.0f %s", name, amount, unit)
}

// httpStatusError is an answer other than 200.
type httpStatusError struct {
	code int
	// wait is how long the service wants to be left alone (0 = unknown).
	wait time.Duration
}

func (e *httpStatusError) Error() string { return fmt.Sprintf("HTTP-Status %d", e.code) }

func newStatusError(response *http.Response) error {
	failure := &httpStatusError{code: response.StatusCode}
	for _, name := range []string{"Retry-After", "X-RateLimit-Reset"} {
		value := response.Header.Get(name)
		if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 && seconds <= int(mediaPauseMax.Seconds()) {
			failure.wait = time.Duration(seconds) * time.Second
			break
		}
		if date, err := http.ParseTime(value); err == nil && time.Until(date) > 0 {
			failure.wait = time.Until(date)
			break
		}
	}
	return failure
}

// usableImageSize drops images that are too small for a page or too large
// for the import.
func usableImageSize(width, height int) bool {
	long := max(width, height)
	return long <= imageImportMaxSide && (width <= 0 || long >= imageImportMinSide)
}

// searchOpenverse looks for images that may be used commercially and
// changed.
func searchOpenverse(ctx context.Context, _, query string) ([]externalImage, error) {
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
	if err := getImageJSON(ctx, openverseURL+"?"+params.Encode(), "", &result); err != nil {
		return nil, err
	}
	var out []externalImage
	for _, hit := range result.Results {
		// The license decides here, not the filter of the service.
		if hit.Mature || !slices.Contains([]string{"cc0", "pdm", "by", "by-sa"}, hit.License) || strings.EqualFold(hit.FileType, "svg") {
			continue
		}
		if !usableImageSize(hit.Width, hit.Height) {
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

// commonsLicense are the licenses a search may return; Wikimedia Commons
// also has files under other ones.
var commonsLicense = regexp.MustCompile(`(?i)^(CC0|Public domain|CC BY(-SA)? [0-9.]+)( [a-z-]+)?$`)

func searchCommons(ctx context.Context, _, query string) ([]externalImage, error) {
	found, err := commonsImages(ctx, url.Values{
		"generator": {"search"}, "gsrnamespace": {"6"}, "gsrlimit": {"20"}, "gsrsearch": {query + " filetype:bitmap"},
		"iiurlwidth": {"1920"},
	})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(found, func(image externalImage) bool {
		return !commonsLicense.MatchString(image.License) || !usableImageSize(image.Width, image.Height)
	}), nil
}

// The licenses of Pexels and Pixabay allow commercial use and changes
// without a credit; both ask for one, so it is shown.

func searchPexels(ctx context.Context, key, query string) ([]externalImage, error) {
	var result struct {
		Photos []struct {
			Width  int    `json:"width"`
			Height int    `json:"height"`
			Page   string `json:"url"`
			Name   string `json:"photographer"`
			Alt    string `json:"alt"`
			Src    struct {
				Large string `json:"large2x"`
			} `json:"src"`
		} `json:"photos"`
	}
	params := url.Values{"query": {query}, "per_page": {"20"}}
	if err := getImageJSON(ctx, pexelsURL+"/search?"+params.Encode(), key, &result); err != nil {
		return nil, err
	}
	var out []externalImage
	for _, hit := range result.Photos {
		// large2x is a scaled copy, the size of the original does not matter.
		if hit.Src.Large == "" || max(hit.Width, hit.Height) < imageImportMinSide {
			continue
		}
		out = append(out, externalImage{
			URL: hit.Src.Large, Title: pageBuilderPlain(hit.Alt, 150), Creator: pageBuilderPlain(hit.Name, 120),
			License: "Pexels", Page: webURL(hit.Page),
		})
	}
	return out, nil
}

func searchPexelsVideos(ctx context.Context, key, query string) ([]externalImage, error) {
	var result struct {
		Videos []struct {
			Page     string `json:"url"`
			Duration int    `json:"duration"`
			User     struct {
				Name string `json:"name"`
			} `json:"user"`
			Files []struct {
				Link   string `json:"link"`
				Type   string `json:"file_type"`
				Width  int    `json:"width"`
				Height int    `json:"height"`
			} `json:"video_files"`
		} `json:"videos"`
	}
	params := url.Values{"query": {query}, "per_page": {"20"}}
	if err := getImageJSON(ctx, pexelsURL+"/videos/search?"+params.Encode(), key, &result); err != nil {
		return nil, err
	}
	var out []externalImage
	for _, hit := range result.Videos {
		if hit.Duration > videoImportMaxSeconds {
			continue
		}
		video := externalImage{Title: query, Creator: pageBuilderPlain(hit.User.Name, 120), License: "Pexels", Page: webURL(hit.Page)}
		for _, file := range hit.Files {
			if file.Type == "video/mp4" && min(file.Width, file.Height) <= videoImportSide && file.Width*file.Height > video.Width*video.Height {
				video.URL, video.Width, video.Height = file.Link, file.Width, file.Height
			}
		}
		if video.URL != "" {
			out = append(out, video)
		}
	}
	return out, nil
}

func pixabayParams(key, query string) url.Values {
	return url.Values{"key": {key}, "q": {query}, "safesearch": {"true"}, "per_page": {"20"}}
}

func searchPixabay(ctx context.Context, key, query string) ([]externalImage, error) {
	var result struct {
		Hits []struct {
			Page   string `json:"pageURL"`
			Tags   string `json:"tags"`
			User   string `json:"user"`
			Large  string `json:"largeImageURL"`
			Width  int    `json:"imageWidth"`
			Height int    `json:"imageHeight"`
		} `json:"hits"`
	}
	params := pixabayParams(key, query)
	params.Set("image_type", "photo")
	if err := getSecretJSON(ctx, pixabayURL+"?"+params.Encode(), &result); err != nil {
		return nil, err
	}
	var out []externalImage
	for _, hit := range result.Hits {
		if hit.Large == "" || max(hit.Width, hit.Height) < imageImportMinSide {
			continue
		}
		out = append(out, externalImage{
			URL: hit.Large, Title: pageBuilderPlain(hit.Tags, 150), Creator: pageBuilderPlain(hit.User, 120),
			License: "Pixabay", Page: webURL(hit.Page),
		})
	}
	return out, nil
}

func searchPixabayVideos(ctx context.Context, key, query string) ([]externalImage, error) {
	var result struct {
		Hits []struct {
			Page     string `json:"pageURL"`
			Tags     string `json:"tags"`
			User     string `json:"user"`
			Duration int    `json:"duration"`
			Videos   map[string]struct {
				URL    string `json:"url"`
				Width  int    `json:"width"`
				Height int    `json:"height"`
				Size   int64  `json:"size"`
			} `json:"videos"`
		} `json:"hits"`
	}
	if err := getSecretJSON(ctx, pixabayURL+"videos/?"+pixabayParams(key, query).Encode(), &result); err != nil {
		return nil, err
	}
	var out []externalImage
	for _, hit := range result.Hits {
		if hit.Duration > videoImportMaxSeconds {
			continue
		}
		video := externalImage{Title: pageBuilderPlain(hit.Tags, 150), Creator: pageBuilderPlain(hit.User, 120), License: "Pixabay", Page: webURL(hit.Page)}
		for _, file := range hit.Videos {
			if file.URL != "" && file.Size <= videoImportMaxBytes && min(file.Width, file.Height) <= videoImportSide &&
				file.Width*file.Height > video.Width*video.Height {
				video.URL, video.Width, video.Height = file.URL, file.Width, file.Height
			}
		}
		if video.URL != "" {
			out = append(out, video)
		}
	}
	return out, nil
}

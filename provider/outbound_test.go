package provider

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

func TestProviderImageDomains(t *testing.T) {
	parse := func(s string) *url.URL {
		u, err := url.Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	base := parse("https://api.vendor.co.uk")
	if !publicImageHost(base, parse("https://cdn.vendor.co.uk/photo")) {
		t.Fatal("related CDN blocked")
	}
	for _, raw := range []string{"https://unrelated.co.uk", "http://cdn.vendor.co.uk", "https://cdn.vendor.co.uk:8181", "https://u@cdn.vendor.co.uk"} {
		if publicImageHost(base, parse(raw)) {
			t.Fatal(raw)
		}
	}
	if publicImageHost(parse("https://a.github.io"), parse("https://b.github.io")) {
		t.Fatal("separate tenants")
	}
}

func TestLocalProviderAndRedirects(t *testing.T) {
	var contacted atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { contacted.Store(true) }))
	defer other.Close()
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte("image"))
		case "/local":
			http.Redirect(w, r, "/ok", http.StatusFound)
		default:
			http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
		}
	}))
	defer local.Close()
	client := NewHTTPClient(0)
	cfg := Config{BaseURL: local.URL, APIKey: "test-key", Extra: map[string]string{ExtraAuthHeader: "X-API-Key"}}
	if result, err := client.fetchImage(t.Context(), cfg, local.URL+"/local"); err != nil || string(result.Data) != "image" {
		t.Fatal(err)
	}
	for _, raw := range []string{local.URL + "/redirect", other.URL} {
		if _, err := client.fetchImage(t.Context(), cfg, raw); err == nil {
			t.Fatal("unexpected image request")
		}
	}
	if _, err := client.sendRaw(t.Context(), cfg, "GET", local.URL+"/redirect", "", nil, 100); err == nil {
		t.Fatal("redirected authenticated request")
	}
	if contacted.Load() {
		t.Fatal("unexpected destination contacted")
	}
}

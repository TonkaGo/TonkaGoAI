package provider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var tinyPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")

func TestEditImageOpenAIMultipart(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/images/edits" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("unexpected request %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatalf("multipart: %v", err)
		}
		if r.FormValue("prompt") != "make it blue" || r.FormValue("model") != "gpt-image-1" {
			t.Errorf("fields: %v", r.MultipartForm.Value)
		}
		if len(r.MultipartForm.File["image"]) != 1 || len(r.MultipartForm.File["mask"]) != 1 {
			t.Errorf("files: %v", r.MultipartForm.File)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"b64_json": base64.StdEncoding.EncodeToString(tinyPNG)}}})
	}))
	defer server.Close()
	cfg := Config{Name: "img", Kind: "openai", BaseURL: server.URL, APIKey: "k", Model: "gpt-image-1", Tasks: []string{TaskImage}}
	result, err := NewHTTPClient(0).EditImage(context.Background(), cfg, ImageEdit{Prompt: "make it blue", Image: tinyPNG, EditMask: tinyPNG})
	if err != nil || len(result.Data) == 0 || result.MimeType != "image/png" {
		t.Fatalf("result %v, %v", result.MimeType, err)
	}
}

func TestEditImageGeminiAndChat(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case strings.HasSuffix(r.URL.Path, "/models/gemini-image:generateContent"):
			if r.Header.Get("x-goog-api-key") != "g" || !strings.Contains(string(body), `"responseModalities"`) {
				t.Errorf("gemini request: %s %q", body, r.Header.Get("x-goog-api-key"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"candidates": []map[string]any{{"content": map[string]any{"parts": []map[string]any{
				{"text": "fertig"}, {"inlineData": map[string]any{"mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(tinyPNG)}},
			}}}}})
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			if !strings.Contains(string(body), `"modalities":["image","text"]`) {
				t.Errorf("chat request: %s", body)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]any{
				"content": "ok", "images": []map[string]any{{"image_url": map[string]any{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(tinyPNG)}}},
			}}}})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	client := NewHTTPClient(0)
	gemini := Config{Name: "g", Kind: "openai", BaseURL: server.URL + "/v1beta", APIKey: "g", Model: "gemini-image", Extra: map[string]string{ExtraImageAPI: "gemini"}}
	if result, err := client.EditImage(context.Background(), gemini, ImageEdit{Prompt: "x", Image: tinyPNG, Marked: tinyPNG}); err != nil || len(result.Data) == 0 {
		t.Fatalf("gemini: %v", err)
	}
	chat := Config{Name: "c", Kind: "openai", BaseURL: server.URL + "/v1", APIKey: "c", Model: "m", Extra: map[string]string{ExtraImageAPI: "chat"}}
	if result, err := client.EditImage(context.Background(), chat, ImageEdit{Prompt: "x", Image: tinyPNG}); err != nil || len(result.Data) == 0 {
		t.Fatalf("chat: %v", err)
	}
}

func TestEditImageNoImageAndForeignURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"url": "https://evil.example/x.png"}}})
	}))
	defer server.Close()
	cfg := Config{Name: "img", Kind: "openai", BaseURL: server.URL, Model: "x"}
	if _, err := NewHTTPClient(0).EditImage(context.Background(), cfg, ImageEdit{Prompt: "x", Image: tinyPNG}); err == nil || !strings.Contains(err.Error(), "not on the provider") {
		t.Fatalf("foreign image URL must be refused, got %v", err)
	}
}

func TestImageCandidatesOnlyAssigned(t *testing.T) {
	registry, err := NewRegistry([]Config{
		{Name: "chat", Kind: "ollama"},
		{Name: "img", Kind: "ollama", Tasks: []string{TaskImage}},
		{Name: "off", Kind: "ollama", Tasks: []string{TaskImage}, Disabled: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := registry.ImageCandidates()
	if len(got) != 1 || got[0].Name != "img" {
		t.Fatalf("image candidates %+v", got)
	}
	if err := Validate(Config{Name: "x", Kind: "ollama", Extra: map[string]string{ExtraImageAPI: "magic"}}); err == nil {
		t.Fatal("unknown image API accepted")
	}
}

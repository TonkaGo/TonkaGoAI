package tonkagoai

import (
	"strings"
	"testing"
)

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

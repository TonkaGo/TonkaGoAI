package textutil

import "testing"

func TestPlainTextKeepsLineBreaksOnlyWhenRequested(t *testing.T) {
	const markup = "<b>A &amp; B</b>\n<i>C</i>"
	if got := StripTags(markup); got != " A & B \n C " {
		t.Fatalf("editable text: %q", got)
	}
	if got := HTMLToText(markup); got != "A & B C" {
		t.Fatalf("prompt text: %q", got)
	}
	if got := TextToHTML("A & B\n\n<C>"); got != "<p>A &amp; B</p>\n<p>&lt;C&gt;</p>" {
		t.Fatalf("rendered text: %q", got)
	}
}
func TestTruncateRunes(t *testing.T) {
	if got := TruncateRunes("Füße", 3); got != "Füß…" {
		t.Fatal(got)
	}
	if got := TruncateRunes("Füße", 4); got != "Füße" {
		t.Fatal(got)
	}
}

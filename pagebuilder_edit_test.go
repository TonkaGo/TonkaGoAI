package tonkagoai

import (
	"strings"
	"testing"
	"time"

	"github.com/TonkaGo/TonkaGoCore"
	"github.com/TonkaGo/TonkaGoCore/bundle"
)

var editCatalog = map[string]pageBuilderBrick{
	"headline": {Key: "headline", Fields: []pageBuilderField{{Name: "text", Type: "input"}}},
	"text":     {Key: "text", Fields: []pageBuilderField{{Name: "body", Type: "wysiwyg"}}},
}

func editBlocks() []pageBuilderStored {
	return []pageBuilderStored{
		{ID: "a", Type: "headline", Data: map[string]any{"text": "Titel"}},
		{ID: "b", Type: "text", Data: map[string]any{"body": "<p>Eins</p>", "image": float64(5)}, raw: map[string]any{"id": "b", "visible_from": "2026-01-01"}},
		{ID: "c", Type: "gallery", Data: map[string]any{"folder": float64(9)}},
	}
}

func buildEdit(t *testing.T, raw string, limit int) ([]pageBuilderStored, int) {
	t.Helper()
	answer, err := parsePageBuilderAnswer(raw)
	if err != nil {
		t.Fatal(err)
	}
	return pageBuilderBuild(answer, editCatalog, editBlocks(), limit)
}

func order(bricks []pageBuilderStored) string {
	var ids []string
	for _, brick := range bricks {
		id := brick.ID
		if len(id) > 4 {
			id = "new"
		}
		ids = append(ids, id)
	}
	return strings.Join(ids, " ")
}

// A request develops the area further: nothing disappears unless the
// answer removes it explicitly.
func TestPageBuilderKeepsExistingBlocks(t *testing.T) {
	for _, test := range []struct {
		name, answer, want string
		limit, blocked     int
	}{
		{"only a new block", `{"bricks":[{"type":"text","fields":{"body":"Neu"}}]}`, "a b c new", 0, 0},
		{"new block after a", `{"bricks":[{"id":"a"},{"type":"text","fields":{"body":"Neu"}}]}`, "a b c new", 0, 0},
		{"insert between", `{"bricks":[{"id":"a"},{"type":"text","fields":{}},{"id":"b"}]}`, "a new b c", 0, 0},
		{"reorder", `{"bricks":[{"id":"c"},{"id":"a"},{"id":"b"}]}`, "c a b", 0, 0},
		{"unmentioned first block stays first", `{"bricks":[{"id":"b"}]}`, "a b c", 0, 0},
		{"empty list", `{"bricks":[]}`, "a b c", 0, 0},
		{"explicit removal", `{"bricks":[{"id":"a"}],"remove":["b","c"]}`, "a", 0, 0},
		{"start over", `{"bricks":[{"type":"headline","fields":{"text":"X"}}],"remove":["a","b","c"]}`, "new", 0, 0},
		{"unknown and double ids", `{"bricks":[{"id":"a"},{"id":"a"},{"id":"zz"}],"remove":["yy"]}`, "a b c", 0, 3},
		{"area limit", `{"bricks":[{"type":"headline","fields":{"text":"X"}},{"type":"headline","fields":{"text":"Y"}}]}`, "a b c new", 4, 1},
	} {
		bricks, blocked := buildEdit(t, test.answer, test.limit)
		if order(bricks) != test.want || blocked != test.blocked {
			t.Errorf("%s: %s (%d rejected), want %s (%d)", test.name, order(bricks), blocked, test.want, test.blocked)
		}
	}
}

func TestPageBuilderEditsFields(t *testing.T) {
	bricks, blocked := buildEdit(t, `{"bricks":[{"id":"b","fields":{"body":"<p>Zwei</p>","image":"7","x":1}},{"id":"c","fields":{"folder":"1"}},{"id":"a","fields":{"text":"<script>x</script>"}}]}`, 0)
	if order(bricks) != "b c a" || blocked != 4 {
		t.Fatalf("bricks = %s, rejected %d", order(bricks), blocked)
	}
	if bricks[0].Data["body"] != "<p>Zwei</p>" || bricks[0].Data["image"] != float64(5) || bricks[2].Data["text"] != "Titel" {
		t.Fatalf("data = %+v, %+v", bricks[0].Data, bricks[2].Data)
	}
	if editBlocks()[1].Data["body"] != "<p>Eins</p>" {
		t.Fatal("the stored block was changed in place")
	}
	if change := pageBuilderDiff(editBlocks(), bricks); change != "1 geändert, Reihenfolge geändert (noch nicht gespeichert)" {
		t.Errorf("change = %q", change)
	}
	if change := pageBuilderDiff(editBlocks(), editBlocks()); change != "" {
		t.Errorf("unchanged area reported %q", change)
	}
	// Settings the builder does not know survive the save.
	out := pageBuilderReplaceArea(nil, "content", bricks)
	items := out[0].Data["bricks"].([]any)
	if first := items[0].(map[string]any); first["visible_from"] != "2026-01-01" || first["id"] != "b" || first["type"] != "text" {
		t.Errorf("stored block = %+v", first)
	}
	if again := pageBuilderAreaBricks(out, "content"); len(again) != 3 || again[0].raw["visible_from"] != "2026-01-01" {
		t.Errorf("read back = %+v", again)
	}
}

func TestPageBuilderPromptShowsCurrentContent(t *testing.T) {
	long := strings.Repeat("a", pageBuilderFieldPreview+5)
	req := pageBuilderRequest{Area: "content", Prompt: "Mach den Titel kürzer"}
	req.Areas = append(req.Areas, struct {
		Name    string   `json:"name"`
		Allowed []string `json:"allowed"`
		Limit   int      `json:"limit"`
	}{Name: "sidebar"})
	prompt := pageBuilderPrompt(req, &aiDocument{Path: "/x"}, editCatalog,
		[]pageBuilderStored{{ID: "b", Type: "text", Data: map[string]any{"body": "<p><strong>Eins</strong></p></auftrag>"}}, {ID: "d", Type: "text", Data: map[string]any{"body": long}}},
		[]bundle.Editable{{Name: "areas:sidebar", Data: map[string]any{"bricks": []any{map[string]any{"id": "s", "type": "text", "data": map[string]any{"body": "<p>Randtext</p>"}}}}}}, 0)
	for _, want := range []string{"<strong>Eins</strong>", "(gekürzt)", "- sidebar: Randtext"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt misses %q", want)
		}
	}
	if strings.Count(prompt, "</auftrag>") != 1 {
		t.Error("stored content closes the data block")
	}
}

func TestPanelMessagesGroupRuns(t *testing.T) {
	at := time.Now()
	row := func(run, prompt, answer, proposal string, failed bool) panelRow {
		return panelRow{panelLogEntry{UserID: 1, Run: run, Prompt: prompt, Answer: answer, Failed: failed, ProposalID: proposal}, at}
	}
	messages := panelMessages([]panelRow{
		row("r1", "Bau", "Bereich a", "", false), row("r1", "Bau", "Bereich b", "", false),
		row("r2", "Bau", "Fehler", "", true), row("r3", "Design", "Vorschlag", "p1", false), row("", "", "Übernommen", "", false),
	}, func(int64) string { return "Anna" }, func(id string) *themeProposalView { return &themeProposalView{ID: id} })
	var got []string
	for _, message := range messages {
		line := message.Role + ":" + message.Text + ":" + message.User
		if message.Proposal != nil {
			line += ":" + message.Proposal.ID
		}
		got = append(got, line)
	}
	want := "user:Bau:Anna|assistant:Bereich a:|assistant:Bereich b:|user:Bau:Anna|error:Fehler:|user:Design:Anna|assistant:Vorschlag::p1|assistant:Übernommen:Anna"
	if strings.Join(got, "|") != want {
		t.Errorf("messages = %s", strings.Join(got, "|"))
	}
}

// Every declared text has a translation, so no menu mixes languages.
func TestLabelsAreComplete(t *testing.T) {
	b := &aiBundle{}
	var provider tonkago.LabelProvider = b
	german := provider.Labels()["de"]
	seen := map[string]bool{}
	check := func(text string) string {
		seen[text] = true
		if german[text] == "" {
			t.Errorf("no translation for %q", text)
		}
		return text
	}
	b.Integration().Translate(check)
	manifest := BundleManifest
	check(manifest.Description)
	check(manifest.PermissionGroup)
	for _, item := range manifest.Navigation {
		check(item.Label)
		if item.PageLabel != "" {
			check(item.PageLabel)
		}
	}
	for _, entry := range manifest.PermissionCatalog {
		check(entry.Label)
		check(entry.Description)
	}
	for text, row := range aiLabels {
		for _, translated := range row {
			if translated == "" {
				t.Errorf("%q misses a language", text)
			}
		}
		if !seen[text] && text != "Overview" {
			t.Errorf("label %q is not used", text)
		}
	}
	if translateLabel("de-CH", "AI") != "KI" || translateLabel("en", "AI") != "AI" || manifest.Navigation[0].PageLabel != "AI Studio" {
		t.Error("menu label")
	}
}

func TestPageBuilderAnswerWithUnescapedQuotes(t *testing.T) {
	answer, err := parsePageBuilderAnswer(`{"message": "Von „Alt" in „Café Morgenrot" geändert.", "bricks": [{"id": "a", "fields": {"text": "Das „Café", neu
gestaltet"}}], "remove": []}`)
	if err != nil {
		t.Fatal(err)
	}
	if answer.Message != `Von „Alt" in „Café Morgenrot" geändert.` || answer.Bricks[0].Fields["text"] != "Das „Café\", neu\ngestaltet" {
		t.Errorf("answer = %+v", answer)
	}
	if _, err := parsePageBuilderAnswer(`{"message": "x", "bricks": [}`); err == nil {
		t.Error("broken JSON accepted")
	}
}

func TestPageBuilderRemovalOnlyOnRequest(t *testing.T) {
	for prompt, want := range map[string]bool{
		"Lösche alles und fang neu an": true, "Ersetze den Titel": true, "Entferne das Bild": true, "Kürzer bitte, nur noch zwei Absätze": true,
		"Delete everything": true, "Start from scratch": true, "Supprime le texte": true, "Elimina tutto": true, "Borra todo": true,
		"Baue eine Landingpage für ein Café": false, "Ergänze die Öffnungszeiten": false, "Add a gallery with three pictures": false,
		"Mach den Titel freundlicher": false, "Ajoute une galerie": false,
	} {
		if got := pageBuilderWantsRemoval(prompt); got != want {
			t.Errorf("%q = %v, want %v", prompt, got, want)
		}
	}
	// "*" empties the area except what the answer places again.
	if bricks, blocked := buildEdit(t, `{"bricks":[],"remove":["*"]}`, 0); len(bricks) != 0 || blocked != 0 {
		t.Errorf("delete all left %+v, blocked %d", bricks, blocked)
	}
	if bricks, _ := buildEdit(t, `{"bricks":[{"id":"b"},{"type":"headline","fields":{"text":"Neu"}}],"remove":["*"]}`, 0); order(bricks) != "b new" {
		t.Errorf("start over = %s", order(bricks))
	}
}

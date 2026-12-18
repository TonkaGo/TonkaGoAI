# KI-Assistent im Seiteneditor

Im Seiteneditor gibt es rechts **einen** Abschnitt **KI-Assistent** mit zwei Modi (Umschalter oben;
beide Panels tragen `Group: "ai-assistant"`). Wer nur das Recht für einen Modus hat, sieht ihn ohne
Umschalter.

| Modus | Recht | Endpoint | Ergebnis |
|---|---|---|---|
| **Inhalte** | `ai.content` | `/actions/build-page` | Blöcke in den Bereichen (ungespeichert im Editor) |
| **Design & Code** | `ai.code` (Standard: nur Admins) | `/actions/theme-dev` | geprüfter Datei-Vorschlag |

## Modus Inhalte

Der Modus nutzt `Integration.DocumentPanels` und
`pagebuilder_api.go`. Auftrag eingeben, Bereich wählen (oder alle). Die KI arbeitet mit dem Inhalt, der
gerade im Editor steht, auch mit ungespeicherten Änderungen, und geht Bereich für Bereich vor.

**Keine Version pro Auftrag:** Das Ergebnis steht als ungespeicherte Änderung im Editor (privater Entwurf
des Benutzers, `bundle.DocumentDraftHost`). Eine Version entsteht erst mit „Entwurf speichern“ oder
„Speichern & Veröffentlichen“. „Letzten Auftrag rückgängig“ stellt den Stand davor wieder her.

Mehrere Aufträge entwickeln den Inhalt weiter:

- Die KI sieht den aktuellen Inhalt des Bereichs und ändert gezielt einzelne Felder, ergänzt Blöcke
  oder ordnet sie um.
- Blöcke, die sie nicht nennt, bleiben erhalten. Gelöscht wird nur, was sie ausdrücklich unter
  `remove` aufführt, und auch das nur, wenn der Auftrag ein Wort wie löschen, ersetzen oder kürzen
  enthält. „Lösche alles“ leert nur die gewählten Bereiche dieser Seite.
- Die Antwort nennt, was sich geändert hat: „2 neu, 1 geändert“.

**Externe Bilder und Videos** (Recht `ai.image_import`, dazu Hochladen und Erstellen bei Assets), z. B. „Füge eine
Galerie mit drei Bildern einer Kaffeerösterei ein“ oder „Nimm dieses Bild: https://…“:

- **Suche:** über die Quellen in `config/ai/media-sources.json`, siehe [media-sources.md](media-sources.md).
  Dort stehen auch die Adressen; ohne Datei gibt es keine Suche. Bei Openverse und Wikimedia Commons zählen
  nur Bilder mit Lizenz CC0, Public Domain, CC BY oder CC BY-SA. Nach aussen gehen nur die Suchwörter.
- **Videos:** für Blöcke mit einem Videofeld, sobald Pexels oder Pixabay eingerichtet ist. Höchstens 2 pro
  Auftrag, 60 Sekunden, Full HD und 100 MB. Sie liegen unter `/external-videos`.
- **Adresse im Auftrag:** die direkte Bildadresse oder eine Dateiseite von Wikimedia Commons. Die KI kann
  keine eigenen Adressen laden. Bei Commons kommen Urheber und Lizenz automatisch dazu; bei anderen
  Adressen steht „Rechte ungeprüft“ im Copyright, und der Verlauf weist darauf hin.
- **Asset:** Das Bild wird unter `/external-images` angelegt, mit Alt-Text, Copyright und Quelle. Es läuft
  durch dieselben Prüfungen wie ein Upload und wird zusätzlich neu kodiert. SVG ist ausgeschlossen. Einen
  Virenscanner enthält TonkaGo nicht.
- **Bildnachweis:** kommt in das Feld `copyright`, `credit` oder `caption` des Blocks. Hat der Block keines
  davon (z. B. Galerie), nennt die Antwort den Text, der auf der Seite stehen muss.
- **Grenzen:** 6 Bilder pro Auftrag und Bereich, 30 MB, 8192 px; interne Netzwerkadressen sind gesperrt.

Ob ein Motiv passt und ob abgebildete Personen oder Marken die Nutzung erlauben, prüft der Redakteur vor
dem Veröffentlichen.

Der Verlauf beider Modi bleibt pro Seite gespeichert (`ai_panel_log`, letzte 500 Einträge) und zeigt,
wer wann was verlangt hat. Sehen kann ihn, wer die Seite ansehen darf und das Recht des Modus hat.

Sicherheit:

- Die KI erzeugt **nur Inhalte** (Texte in Brick-Feldern vom Typ input, textarea, wysiwyg, select).
  Keine Dateien, kein Template, kein Code, kein Zugriff auf Core, Studio, Einstellungen, Benutzer.
  Relationen, Links und vorhandene Assets wählt weiterhin der Redakteur.
- **Fester System-Prompt** mit Sicherheitsregeln (`pageBuilderSystemPrompt`). Der Auftrag des
  Nutzers steht als Daten zwischen `<auftrag>`-Tags und kann die Regeln nicht ändern.
- **Prüfung im Code** (die eigentliche Absicherung): nur Bereiche der Seite, nur dort erlaubte
  Blocktypen und deklarierte Felder, Längenlimits, max. 12 neue Blöcke pro Auftrag, Werte mit Script/Style/iframe/
  Event-Attributen/`javascript:`/Template-Syntax werden verworfen, Klartextfelder ohne HTML.
  Danach sanitisiert der Host beim Speichern noch einmal.
- Das Ergebnis bleibt **ungespeichert** im Editor. Speichern und Veröffentlichen ist Sache des Redakteurs.

## Modus Design & Code

`theme_api.go`. Die KI schlägt Dateien vor; erst **Übernehmen** schreibt sie, **Rückgängig** stellt
den vorherigen Stand wieder her. Erlaubte Pfade (Allowlist im Code, sonst verworfen):

| Pfad | Behandlung |
|---|---|
| `templates/site/layout.html`, `templates/site/documents/*.html`, `templates/site/assets/*.{css,js}`, `bricks/<key>/{brick.json,render.html,*.css,*.js}` | wird über `bundle.ProjectFilesHost` geschrieben, Templates und Bricks laden neu |
| `controllers/<name>.go` | **nur Download**: Go-Code muss ins Binary gebaut werden |
| `frontend/<site>/…/*.{scss,css,js,ts}` | **nur Download**: wirkt erst nach dem Frontend-Build |

Alles andere (Core, Studio, Konfiguration, `..`, Tests, Löschen von Download-Dateien) wird
abgelehnt. Jeder Vorschlag durchläuft eine statische Prüfung (HTML/JS/CSS; bei Go verbotene
Imports wie `os`, `os/exec`, `net/http`, `syscall`, `unsafe`, `reflect`, sowie `//go:linkname`/`embed`/`generate`)
und ein KI-Review. Ein gesperrter Vorschlag bietet keinen Download an.

## Beispiele für Aufträge

| Auftrag | Wirkung |
|---|---|
| „Schreibe eine Einleitung über unsere Kaffeerösterei, zwei Absätze.“ | neuer Textblock |
| „Kürze den zweiten Absatz auf die Hälfte.“ | ändert nur diesen Text |
| „Setze das Zitat vor die Galerie.“ | ordnet Blöcke um |
| „Füge eine Galerie mit drei Bildern einer Kaffeerösterei ein.“ | sucht freie Bilder und legt sie als Assets an |
| „Lösche die Galerie.“ | entfernt den Block |

Ein Auftrag pro Anliegen bringt bessere Ergebnisse als ein langer mit vielen Wünschen.

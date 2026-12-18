# TonkaGoAI

KI-Bundle für TonkaGo — eigenständiges, privates Git-Repo wie
TonkaGoShop und TonkaGoNewsletter. Das Bundle wird als kompiliertes
Go-Modul in das Projekt-Binary (Skeleton, `cmd/tonkago`) eingebaut und
über `tonkago.WithBundle(...)` registriert (kompiliertes Bundle, kein
dynamisches Laden).

**Grundsatz:** Das Bundle passt Core, Studio und andere Plugins **nie
direkt** an. Alle Fähigkeiten laufen über die dokumentierten
Erweiterungspunkte (Bundle-SDK `bundle.Host`, Admin-API, Editables,
Bricks, Worker), damit TonkaGo updatebar bleibt. Die Studio-Einbindung
erfolgt deklarativ über `tonkago.Integration` — der Host generiert das
Studio-Modul aus der Deklaration des Bundles.

## Fähigkeiten

1. **Auto-Übersetzung** — Ganze Seiten und Objekte per Rechtsklick im
   Studio („Seite/Objekt mit KI übersetzen") oder über die
   Übersetzungs-Seite. Editables (Text, WYSIWYG) werden übersetzt,
   Ergebnisse bleiben **Entwürfe** und werden nie automatisch
   veröffentlicht. Eine Status-Seite zeigt, welche Sprachen je
   Sprachgruppe fehlen oder veraltet sind.
2. **Seitenbau mit KI** — Seiten, Snippets, Brick-Inhalte und
   Template-Vorschläge (Seitenstruktur als JSON-Vorschlag) per KI
   generieren. Ausschließlich über Editables und Bricks; Templates
   werden nie als Dateien geschrieben.
3. **Website-Prüfung** — Eigener Crawler über die Dokumentstruktur:
   tote interne Links, fehlende SEO-Titel/-Beschreibungen, leere
   Text-Editables, kaputte Bild-Referenzen, fehlende Alt-Texte,
   mehrere H1, fehlende Sprachversionen. Bericht mit Schweregrad und
   Code.
   - Jeder Befund öffnet die Seite im Studio.
   - Fehlende SEO-Titel, -Beschreibungen, Alt-Texte und leere Texte
     lassen sich direkt für alle Sprachversionen ergänzen, selbst oder
     mit KI-Vorschlägen.
   Details: [docs/checks.md](docs/checks.md).
4. **Automatisierungen (Knoten-Editor im n8n-Stil)** — Vollbreiter
   Canvas mit Drag & Drop, Zoom, Schnellsuche, Undo/Redo, Variablen-
   Auswahl, Testlauf und Lauf-Protokoll.
   - **Auslöser:** manuell, Zeitplan (Intervall, täglich, wöchentlich,
     Zeitzone), Element-Ereignisse (Objekt, Seite oder Asset: angelegt,
     gespeichert, veröffentlicht, zurückgezogen, gelöscht, verschoben,
     umbenannt; Filter auf Klasse, Pfad und geänderte Felder) und
     Webhook.
   - **Knoten:** 36 Knoten (davon 4 Auslöser) für Logik (Wenn/Dann, Filter, Weiche,
     Schleife, Variablen, Warten), Objekte und Seiten (lesen, suchen,
     anlegen, ändern, veröffentlichen, löschen, übersetzen), KI (Text,
     Zusammenfassen, Klassifizieren, Extrahieren, Übersetzen,
     Website-Prüfung) und Ausgabe (E-Mail, HTTP, Protokoll).
   - Fehlerpfade, Vorlagen und KI-Entwurf aus einer Beschreibung.
   - Schutz vor Endlosschleifen; Läufe arbeiten mit den Rechten des
     Besitzers.
5. **KI-Bildbearbeitung** — Im Bild-Editor (Assets → Bearbeiten)
   neben Drehen und Spiegeln: Bild per Text bearbeiten.
   - Bereich mit dem Pinsel direkt auf dem Bild markieren.
   - Schnellaktionen (Qualität, Markiertes entfernen, Hintergrund).
   - Vorschau im selben Canvas, Übernahme als neue Asset-Version.
   - Anbieter: OpenAI `gpt-image-1`, Gemini Image, OpenRouter, eigene
     Server.
   Details: [docs/images.md](docs/images.md).
6. **WYSIWYG-KI** — Toolbar-Aktionen im Rich-Text-Editor: Umschreiben,
   Korrigieren, Kürzen, Erweitern und Text aus Prompt generieren.
   Der Host sanitisiert die Antworten serverseitig.
7. **Rechte, Verbrauch und Limits** — Jede KI-Funktion hat ein eigenes
   Recht (Gruppe „KI“ unter Rollen & Rechte).
   - Code-Sperre: Code schreibt die KI standardmäßig nur für Admins.
   - Der Verbrauch pro Person wird erfasst (Tokens, Anfragen, Bilder).
   - Limits pro Person, Rolle oder alle und pro Stunde, Tag, Woche oder
     Monat.
   Details: [docs/permissions.md](docs/permissions.md).

Über die deklarative Integration erscheinen im Studio außerdem
KI-Einträge im Rechtsklick-Menü der Bäume (`Seite mit KI prüfen`,
`Objekt mit KI übersetzen`, …) und in den Editor-Fußleisten.

### KI-Assistent in der Seitenleiste

Im Seiteneditor gibt es rechts **einen** Abschnitt **KI-Assistent** mit zwei Modi (Umschalter oben;
beide Panels tragen `Group: "ai-assistant"`). Wer nur das Recht für einen Modus hat, sieht ihn ohne
Umschalter.

| Modus | Recht | Endpoint | Ergebnis |
|---|---|---|---|
| **Inhalte** | `ai.content` | `/actions/build-page` | Blöcke in den Bereichen (ungespeichert im Editor) |
| **Design & Code** | `ai.code` (Standard: nur Admins) | `/actions/theme-dev` | geprüfter Datei-Vorschlag |

#### Modus Inhalte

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

- **Suche:** über die Quellen in `config/ai/media-sources.json`, siehe [docs/media-sources.md](docs/media-sources.md).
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
- Ergebnis ist ein **Entwurf** mit Version. Veröffentlichen bleibt beim Redakteur.

#### Modus Design & Code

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

## Anbieter

Offene Schnittstelle für jedes OpenAI-kompatible Modell und die
Anthropic API:

- **Vorlagen:** OpenAI, Anthropic, Gemini, Azure, Mistral, Groq,
  OpenRouter, DeepSeek, xAI, Together, Fireworks, Perplexity, Cohere,
  Hugging Face, Ollama, LM Studio, vLLM bzw. colibri, eigener
  Endpunkt.
- **Routing:** Aufgaben-Routing (`translate`, `generate`, `check`,
  `automate`, `rewrite`, `default`), Prioritäten und automatischer
  Rückfall auf den nächsten Anbieter bei Fehlern.
- **Modelle laden:** Die Modell-Liste kommt direkt vom Anbieter.
- **Verbindungstest:** auch vor dem Speichern.
- **Erweitert:** Pfade, Auth-Header und Präfix, Query, Zusatz-Header,
  `max_completion_tokens`, Temperatur.
- Konfiguration in der eigenen Tabelle `ai_providers` (JSONB).
- API-Keys werden verschlüsselt gespeichert, wenn
  `TONKAGO_AI_SECRET_KEY` gesetzt ist (AES-GCM, `enc:v1:`-Präfix);
  ohne Schlüssel bleibt der Klartext mit Warn-Log.
- Pro-Provider-Rate-Limit (`TONKAGO_AI_RATE_PER_MINUTE`, Default 60,
  0 = aus) und Übersetzungs-Cache (`ai_translation_cache`).

Details: [docs/providers.md](docs/providers.md).

## Studio-Einbindung

`Integration()` (`integration.go`) deklariert Tabs, Navigation,
Kontextmenüs, Editor-Aktionen und WYSIWYG-Aktionen. Die Endpunkte
(`/admin/plugins/ai/actions/*`) laufen hinter der Plugin-Guard
(Session, CSRF, eines der KI-Rechte); jeder Endpunkt prüft sein eigenes
Recht (`permissions.go`). Objekte werden über
`bundle.Host` gelesen/geschrieben (Systemzugriff), Dokumente nur
lesend über den Pool — Schreibwege laufen über die Core-API.

Details: [docs/wysiwyg.md](docs/wysiwyg.md),
[docs/automations.md](docs/automations.md).

## Entwicklung

```bash
export PATH="$HOME/.local/go/bin:$HOME/go/bin:$PATH"
go mod tidy
gofmt -l .
go vet ./...
go test ./...
```

Im Skeleton registrieren (wie Shop/Newsletter):

```go
import tonkagoai "github.com/TonkaGo/TonkaGoAI"

app := tonkago.Run(os.Args[1:], os.Stdout, tonkago.WithBundle(tonkagoai.Bundle()))
```

## Verfügbare Core-Schnittstellen (genutzt)

- **Bundle-SDK** (`github.com/tonkago/tonkago/bundle`): `HostAware`
  (BindHost), Zugriffe nur mit opakem `bundle.Access`
  (`AccessFromRequest` in Handlern, `UserAccess` für Flows im Namen
  des Besitzers), rechte-gescopete Objekte (`ListObjects`,
  `GetObject`, `CreateObject`, `UpdateObject`, `PublishObject`,
  `EnsureFolder`, `Classes`), Dokumente (`ListDocuments`,
  `GetDocument`, `DocumentEditables`, `SaveDocumentEditables`),
  `GetAsset`, `Languages`, `Can`, `SendMail`, `DB()` für die eigenen
  Tabellen (kein eigener Pool), `WorkerProvider`,
  `MigrationProvider` (Versionen in `goose_bundle_ai`),
  `IntegrationProvider`.
- **Core-Admin-API** (same-origin aus den Bundle-Seiten, CSRF aus
  `/auth/me`): Dokumente, Übersetzungsverlinkung, Vorschau, Bricks,
  Suche, Jobs.
- **Deklarative Integration** (`tonkago.Integration`): Tabs/Nav im
  Erweiterungen-Menü, Baum-Kontextmenüs, Editor-Aktionen,
  WYSIWYG-Toolbar — generiert vom Host, kein Studio-Eingriff nötig.

## Recht

Einzelne Rechte pro Funktion (`ai.translate`, `ai.content`, `ai.check`,
`ai.automations`, `ai.images`, `ai.image_import`, `ai.code`, `ai.providers`). `ai.manage`
schließt alle ein, Administratoren haben alles. `ai.code` braucht bei
aktiver Code-Sperre zusätzlich Admin-Rechte. Ohne Recht, über dem Limit
oder ohne konfigurierten Anbieter startet keine KI-Aktion. Details:
[docs/permissions.md](docs/permissions.md).

## Lizenz

**PolyForm Shield 1.0.0** – siehe [LICENSE](LICENSE). Kommerzielle Nutzung erlaubt, Konkurrenzprodukte untersagt. Der Name "TonkaGo" ist Marke, siehe [TRADEMARK.md](TRADEMARK.md).

# TonkaGoAI

KI-Bundle für TonkaGo — eigenständiges Git-Repo wie TonkaGoShop und
TonkaGoNewsletter. Das Bundle wird als kompiliertes Go-Modul in das
Projekt-Binary (Skeleton, `cmd/tonkago`) eingebaut und über
`tonkago.WithBundle(...)` registriert (kompiliertes Bundle, kein
dynamisches Laden).

**Grundsatz:** Das Bundle passt Core, Studio und andere Plugins **nie
direkt** an. Alle Fähigkeiten laufen über die dokumentierten
Erweiterungspunkte (Admin-API, Hooks, Editables, Bricks, Worker),
damit TonkaGo updatebar bleibt.

## Fähigkeiten (Vision)

1. **Auto-Übersetzung** — Ganze Seiten, Snippets oder einzelne
   Editables automatisch in die installierten Sprachen übersetzen.
   Ergebnisse landen als Entwurf/Sprachversion, nie ungeprüft live.
2. **Seitenbau mit KI** — Seiten und Templates per KI anlegen
   (Inhalte, Struktur, Bricks). Ausschließlich über Editables und
   Bricks; keine direkten Eingriffe in Core/Studio/Plugins.
3. **Website-Prüfung** — Seiten auf Fehler prüfen (tote Links,
   fehlende Metadaten, leere Editables, Broken Pages) mit Bericht
   und Behebungsvorschlägen.
4. **Automatisierungen (n8n-Stil)** — Wiederkehrende Abläufe als
   Trigger → Schritte → Aktion, ausgeführt über die
   Erweiterungspunkte des Bundles.
5. **WYSIWYG-KI** — Texte in der Dokumentvorschau markieren und per KI
   umschreiben, kürzen, umformulieren oder übersetzen.

## Stand

- **Grundgerüst:** Manifest (`manifest.go`), Admin-Handler
  (`admin_handler.go`) mit den Sektionen Übersicht, Übersetzung,
  Seitenbau, Seitenprüfung und Automatisierungen unter
  `/admin/plugins/ai`, natives Studio-Modul
  (`studio-module.js`) mit SectionSubnav-Untertabs, statische Assets
  unter `admin/static/`. Die Sektionen sind noch Platzhalter.
- **Recht:** `ai.manage` (Administratoren haben es automatisch).
- **Anbieter-Client** (`provider/`): Konfigurierte Anbieter
  (Basis-URL, API-Key nur serverseitig, Modell) mit
  OpenAI-kompatiblem Chat-Client (`provider/client.go`), Unit-Tests
  und Live-Test (`scripts/coli-live-test.sh`). Ohne Anbieter startet
  keine KI-Aktion.

## Entwicklung

```bash
# Abhängigkeiten (Core lokal via replace => ../tonkago)
go mod tidy

# Tests
go test ./...
```

Im Skeleton registrieren (wie Shop/Newsletter):

```go
import tonkagoai "github.com/TonkaGo/TonkaGoAI"

app := tonkago.Run(os.Args[1:], os.Stdout, tonkago.WithBundle(tonkagoai.Bundle()))
```

## Verfügbare Core-Schnittstellen (ermittelt, für den Ausbau)

Das Bundle arbeitet ausschließlich über diese bestehenden Punkte —
keine Core-/Studio-Änderung nötig:

- **Bundle-SDK** (`github.com/tonkago/tonkago/bundle`): `HostAware`
  (BindHost), rechte-gescopete Objekt-Verwaltung (`ListObjects`,
  `GetObject`, `CreateObject`, `UpdateObject`, `PublishObject`,
  `EnsureFolder`, `Classes`), `Can` (Rechte), `SendMail`,
  `WorkerProvider` (Hintergrund-Worker), `PublicRouteProvider`
  (`/b/ai/...`), `MigrationProvider` (eigene goose-Migrationen),
  `TranslationProvider` (UI-Kataloge), `BrickProvider` (eigene Bricks im Binary).
- **Core-Admin-API** (same-origin aus den Bundle-Seiten, CSRF aus
  `/auth/me`): Dokumente (`GET/POST /documents`,
  `GET /documents/{id}` inkl. Editables, `PUT /documents/{id}/draft`
  für den AutoSave-Entwurf, `POST .../save`, `.../publish`,
  `.../restore`), Übersetzungsverlinkung
  (`GET .../translations`, `POST .../translations/create`,
  `POST .../translations/{targetId}`), Vorschau
  (`GET .../preview`), Bricks (`GET /documents/bricks`,
  `POST .../brick-preview`), Suche (`/search/quick`), Jobs.
- **Wiederverwendbare Template-Funcs:** `tonkago.TemplateFuncs()`
  (dict, slice, contains).

## Roadmap

1. Anbieter-Anbindung (`TONKAGO_AI_*`, Provider-Interface, Key nur
   serverseitig, keine Secrets im Client).
2. Übersetzungs-Pipeline: Editables eines Dokuments übersetzen,
   als Entwurf/Sprachversion schreiben, Vorschau-Diff im Studio.
3. Seitenprüfung: interner Crawler über die Dokumentstruktur,
   Link-/Metadaten-Checks, Bericht im Admin-Bereich.
4. Seitenbau: Template-/Seitenentwürfe per KI über Editables und
   Bricks; Vorschau vor dem Speichern.
5. Automatisierungen: Flow-Definition (JSON), Trigger (Zeitplan via
   Jobs, Ereignis via Hooks), Ausführung als Worker mit Protokoll.
6. WYSIWYG-Erweiterung: Kontextmenü in der Dokumentvorschau
   (markierter Text → umschreiben/kürzen/übersetzen), Ergebnis als
   Entwurf-Änderung des Editables.
# TonkaGoAI - Nächste Schritte

## ⚠️ Anti-Endlosschleifen-Regeln (verbindlich für alle Agenten)

Am 2026-12-12 geriet die TonkaGoAI-Sitzung in eine Endlosschleife: Turn 15 =
3008 Tool-Aufrufe, Turn 17 = 624 Aufrufe (535 verschiedene `wsl bash -c "grep/sed ..."`-Befehle
zur Signatur-Verifikation im TonkaGo-Core), ohne sichtbaren Fortschritt.
Ursachen: (1) Signaturen einzeln per Shell-`grep` statt einmalig per grep/view-Tool
gesucht, (2) leere Treffer (`grep` Exit 1) wurden endlos umformuliert statt die Suche
aufzugeben, (3) riesiger Sammelauftrag (alle 7 Punkte + Test + Commit + PC-Standby)
ohne Zwischenstopp, (4) bei Turn 12 zusätzlich `powershell`/`read_powershell`/`stop_powershell`
im Kreis, weil Befehle nicht terminierten.

Regeln:

1. **2-Versuche-Regel:** Gleichen Befehl maximal 2× ausführen. Beim zweiten Fehlschlag
   Methode wechseln oder kurz melden – nie denselben Befehl weiter umformulieren.
2. **Keine Shell-grep-Ketten:** Core-Signaturen mit dem grep-/view-Tool suchen
   (UNC-Pfad `\\wsl.localhost\Ubuntu\var\www\tonkago\...`), nicht per
   `wsl bash -c "grep ... | grep -v ..."`. Pro Fragestellung eine Suche, Ergebnis notieren.
3. **Keine Wiederholungen:** Dieselbe Datei nicht zweimal mit gleichem `view_range`
   lesen; grosse Dateien gezielt suchen statt seitenweise zu lesen.
4. **Hängende Befehle:** PowerShell-Befehl >30 s ohne Ausgabe → einmal
   `stop_powershell`, danach anderer Weg. Max. 3× `read_powershell` pro Befehl, dann abbrechen.
5. **Kleine Scheiben:** Pro Arbeitsauftrag genau ein TODO-Punkt, danach Ergebnis melden
   und auf Freigabe warten. Keine Sammelaufträge über mehrere Punkte.
6. **PC-Standby:** Nur ausführen, wenn explizit in diesem Auftrag verlangt UND
   alle Tests grün UND committed. Im Zweifel nicht standby.

## Bereits umgesetzt ✅

### Provider-System
- [x] Provider-Registry mit Task-basiertem Routing (`provider/provider.go`)
- [x] HTTP-Client für OpenAI-kompatible und Anthropic-APIs (`provider/client.go`)
- [x] Lokale Modelle unterstützt (Colibri/Ollama via OpenAI-kompatible API)
- [x] Unit-Tests für Registry und Client
- [x] Live-Test mit Colibri (COLIBRI_LIVE=1 gated)

### Bundle-Scaffold
- [x] Manifest mit Navigation, Routen, Permissions
- [x] Admin-Handler mit Basis-Routen
- [x] Studio-Modul (TypeScript)
- [x] Admin-Templates (HTML)
- [x] GitHub-Repo erstellt (privat): https://github.com/TonkaGo/TonkaGoAI

## Geplante Features 🚧

### 1. Provider-Konfiguration UI
- [x] Admin-Seite zum Konfigurieren von Providern
- [x] Task-Zuweisung pro Provider (translate, generate, check, automate, rewrite)
- [x] Prioritäten und Deaktivierung
- [x] API-Keys sicher speichern (Environment oder verschlüsselte DB)
- [x] Verbindungstest pro Provider
- [x] Offene Schnittstelle: Presets für 18 Anbieter, erweiterte Optionen (Pfade, Auth-Header, Query, Header, max_completion_tokens, Temperatur)
- [x] Modell-Liste vom Anbieter laden, Test des ungespeicherten Dialogs, Key bleibt bei leerem Feld/Umbenennung
- [x] Fallback-Kette: bei Fehler automatisch nächster Anbieter
- [ ] Verbrauch/Kosten pro Anbieter und Aufgabe protokollieren (Tokens aus `usage`)
- [ ] Streaming-Antworten für lange Generierungen
- [ ] Embeddings-Anbieter (semantische Suche/RAG über Inhalte)

### 2. Auto-Übersetzung von Seiten
- [x] Dokument-Translation-API nutzen (bereits im Core vorhanden)
- [x] Batch-Übersetzung: ganzer Seitenbaum (z.B. DE → EN)
- [x] Parallelen Seitenbaum anlegen mit übersetzten Inhalten
- [x] Editables übersetzen (Text, WYSIWYG) via /actions/translate-page; Brick-Felder folgen
- [x] Übersetzungs-Status anzeigen (übersetzt/unübersetzt/veraltet) — /translate/status + Tabelle auf der Übersetzungs-Seite

### 3. Text-Generierung
- [x] Text aus Stichwörtern generieren
- [x] Seiten-Inhalt generieren (Title, Description, Body)
- [x] Brick-Inhalte generieren (Headline, Text) — Typ brick in generate_api
- [x] Template-Vorschläge mit KI erstellen — Generierungstyp `template` (JSON-Strukturvorschlag, nur beratend)

### 4. WYSIWYG-Erweiterung
- [x] Toolbar-Buttons im Rich-Text-Editor via Integration WysiwygActions
- [x] Aktionen: Korrigieren, Umschreiben, Kürzen, Erweitern (/actions/rewrite|correct|shorten|expand)
- [x] Text-Generation aus Prompt im Editor — WYSIWYG-Aktion `generate` (/actions/generate)
- [x] Integration über tonkago.Integration (deklarativ, kein Studio-Eingriff)

### 5. Automatisierungen (n8n-Style)
- [x] Trigger: Zeitplan, neues Objekt (Klasse), Seite veröffentlicht, manuell (Worker-Polling)
- [x] Workflow-Engine: Trigger → Schritt-Kette (ai_text, site_check, mail, translate_object)
- [x] Beispiel: neuer Objekt-Trigger + mail-Schritt
- [x] Beispiel: Neue Seite → automatisch übersetzen — Trigger `document_published` + Schritt `translate_page`
- [x] Visueller Workflow-Editor: n8n-artiges Canvas im Bundle (/automations)
- [x] v2: Knoten-Graph mit Verzweigungen, Fehlerpfaden, Schleifen, Weiche, Variablen, Ausdrücken mit Filtern
- [x] v2: Element-Ereignisse über Core-Hooks (create/save/publish/unpublish/delete/move/rename, Feld-Wächter), Webhook, Zeitplan täglich/wöchentlich
- [x] v2: Objekte/Seiten anlegen, ändern, veröffentlichen, löschen; KI-Knoten (Text, Zusammenfassen, Klassifizieren, Extrahieren, Übersetzen); HTTP-Knoten mit SSRF-Schutz
- [x] v2: Editor mit Drag & Drop, Zoom, Schnellsuche, Undo/Redo, Variablen-Auswahl, Testlauf, Lauf-Protokoll, Vorlagen, KI-Entwurf, Export/Import
- [ ] Freigabe-Knoten (Human-in-the-loop: Lauf pausiert bis zur Bestätigung im Studio)
- [ ] Lange Wartezeiten (Stunden/Tage) mit Fortsetzung aus der DB
- [ ] Asset-Knoten (Alt-Text per KI) – braucht `Host.UpdateAsset` im Core
- [ ] Flow-Versionen mit Vergleich/Wiederherstellen
- [ ] Rate-Limit pro Flow, Unter-Flows (ein Flow ruft einen anderen auf)

### 6. Website-Fehlerprüfung
- [x] Tote interne Links finden (/_tonkago/document/…, Link-Dokumente)
- [x] Broken Images erkennen — Bild-Editables mit fehlendem/gelöschtem Asset
- [x] SEO-Probleme melden (seo_title/seo_description fehlen, leere Editables)
- [x] Barrierefreiheits-Checks — fehlender Alt-Text auf Bild-Editables, mehrere H1
- [ ] Lighthouse-Integration — optional/offen

### 7. Navigation-Integration
- [x] Separate Menüeinträge für KI-Funktionen
- [x] Editor-Aktionen im Dokument-/Objekt-Editor via Integration (EditorActions)
- [x] Kontextmenü-Einträge in Dokument/Asset/Objekt-Bäumen (via SDK registerContextMenu)

## Technische Schulden 🔧

- [x] Config-Persistenz: Provider-Configs in DB oder File speichern
- [x] Secret-Management: API-Keys AES-GCM-verschlüsselt (`TONKAGO_AI_SECRET_KEY`, `enc:v1:`)
- [x] Rate-Limiting: Pro-Provider Token-Bucket (`TONKAGO_AI_RATE_PER_MINUTE`)
- [x] Error-Handling: Klare Timeout-/Fehlermeldungen, 45s/50s-Grenzen
- [x] Caching: Übersetzungen in `ai_translation_cache` (SHA-256)
- [ ] Queue: Langlaufende Tasks in Background-Queue (Worker-Polling für Automations vorhanden)

## Doku 📚

- [x] README.md um Feature-Beschreibungen erweitern
- [x] docs/providers.md: Provider-Konfiguration erklären
- [x] docs/automations.md: Workflow-Engine dokumentieren
- [x] docs/wysiwyg.md: Editor-Integration erklären

## Core/Studio-Integration 🔗

Folgende Core-Features werden genutzt (bereits verfügbar):
- [x] Document-Translation-API (`/documents/{id}/translate`)
- [x] Brick-Rendering (für Template-Generierung)
- [x] Editable-System (für Text-Editables)
- [x] Object-Store (für Shop-Bestellungen etc.)
- [x] Email-Versand (für Benachrichtigungen)
- [x] Studio-SDK: WYSIWYG-Toolbar via Integration WysiwygActions (umgesetzt)
- [x] Workflow-Engine komplett im Bundle (eigene Tabelle ai_flows + Worker), kein Core-Eingriff

## Notizen 💡

- Provider-System ist bereits task-basiert: `translate`, `generate`, `check`, `automate`, `rewrite`, `default`
- Colibri läuft lokal auf Port 8000 mit OpenAI-kompatibler API
- Bundle folgt dem Muster von TonkaGoShop und TonkaGoNewsletter
- Alle KI-Funktionen sollen über das Bundle laufen, nicht Core/Studio direkt ändern
- Bei neuen Core-Interfaces: erst nachfragen, dann implementieren

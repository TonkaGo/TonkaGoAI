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

### 2. Auto-Übersetzung von Seiten
- [x] Dokument-Translation-API nutzen (bereits im Core vorhanden)
- [x] Batch-Übersetzung: ganzer Seitenbaum (z.B. DE → EN)
- [x] Parallelen Seitenbaum anlegen mit übersetzten Inhalten
- [ ] Editables übersetzen (Text, WYSIWYG, Brick-Felder)
- [ ] Übersetzungs-Status anzeigen (übersetzt/unübersetzt/veraltet)

### 3. Text-Generierung
- [x] Text aus Stichwörtern generieren
- [x] Seiten-Inhalt generieren (Title, Description, Body)
- [ ] Brick-Inhalte generieren (Headline, Richtext, etc.)
- [ ] Template-Vorschläge mit KI erstellen

### 4. WYSIWYG-Erweiterung
- [ ] Toolbar-Button im Rich-Text-Editor
- [ ] Aktionen: Korrigieren, Umschreiben, Kürzen, Erweitern
- [ ] Text-Generation aus Prompt im Editor
- [ ] Integration über Studio-SDK oder Custom-Widget

### 5. Automatisierungen (n8n-Style)
- [ ] Trigger-basierte Aktionen (z.B. neues Shop-Objekt → E-Mail)
- [ ] Workflow-Engine mit Conditions und Actions
- [ ] Beispiel: Neue Bestellung → personalisierte E-Mail mit Bestellübersicht
- [ ] Beispiel: Neue Seite → automatisch übersetzen
- [ ] Visual Workflow-Editor (später)

### 6. Website-Fehlerprüfung
- [ ] Tote Links finden
- [ ] Broken Images erkennen
- [ ] SEO-Probleme melden (fehlende Titles, Descriptions)
- [ ] Barrierefreiheits-Checks
- [ ] Lighthouse-Integration

### 7. Navigation-Integration
- [x] Separate Menüeinträge für KI-Funktionen
- [ ] "Mehr"-Button im Studio mit KI-Aktionen
- [x] Kontextmenü-Einträge in Dokument/Asset/Objekt-Bäumen (via SDK registerContextMenu)

## Technische Schulden 🔧

- [x] Config-Persistenz: Provider-Configs in DB oder File speichern
- [ ] Secret-Management: API-Keys verschlüsseln
- [ ] Rate-Limiting: Pro-Provider-Limits einhalten
- [ ] Error-Handling: Robuste Fehlerbehandlung bei API-Fehlern
- [ ] Caching: Übersetzungen und Generierungen cachen
- [ ] Queue: Langlaufende Tasks in Background-Queue

## Doku 📚

- [ ] README.md um Feature-Beschreibungen erweitern
- [ ] docs/providers.md: Provider-Konfiguration erklären
- [ ] docs/automations.md: Workflow-Engine dokumentieren
- [ ] docs/wysiwyg.md: Editor-Integration erklären

## Core/Studio-Integration 🔗

Folgende Core-Features werden genutzt (bereits verfügbar):
- [x] Document-Translation-API (`/documents/{id}/translate`)
- [x] Brick-Rendering (für Template-Generierung)
- [x] Editable-System (für Text-Editables)
- [x] Object-Store (für Shop-Bestellungen etc.)
- [x] Email-Versand (für Benachrichtigungen)
- [ ] Studio-SDK: WYSIWYG-Toolbar-Erweiterung (neues Interface nötig?)
- [ ] Workflow-Engine: Core-Unterstützung für Triggers? (nachfragen)

## Notizen 💡

- Provider-System ist bereits task-basiert: `translate`, `generate`, `check`, `automate`, `rewrite`, `default`
- Colibri läuft lokal auf Port 8000 mit OpenAI-kompatibler API
- Bundle folgt dem Muster von TonkaGoShop und TonkaGoNewsletter
- Alle KI-Funktionen sollen über das Bundle laufen, nicht Core/Studio direkt ändern
- Bei neuen Core-Interfaces: erst nachfragen, dann implementieren

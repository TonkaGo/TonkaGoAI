# TonkaGoAI - Nächste Schritte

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
- [ ] Admin-Seite zum Konfigurieren von Providern
- [ ] Task-Zuweisung pro Provider (translate, generate, check, automate, rewrite)
- [ ] Prioritäten und Deaktivierung
- [ ] API-Keys sicher speichern (Environment oder verschlüsselte DB)
- [ ] Verbindungstest pro Provider

### 2. Auto-Übersetzung von Seiten
- [ ] Dokument-Translation-API nutzen (bereits im Core vorhanden)
- [ ] Batch-Übersetzung: ganzer Seitenbaum (z.B. DE → EN)
- [ ] Parallelen Seitenbaum anlegen mit übersetzten Inhalten
- [ ] Editables übersetzen (Text, WYSIWYG, Brick-Felder)
- [ ] Übersetzungs-Status anzeigen (übersetzt/unübersetzt/veraltet)

### 3. Text-Generierung
- [ ] Text aus Stichwörtern generieren
- [ ] Seiten-Inhalt generieren (Title, Description, Body)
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
- [ ] Separate Menüeinträge für KI-Funktionen
- [ ] "Mehr"-Button im Studio mit KI-Aktionen
- [ ] Kontextmenü-Einträge in Dokument/Asset/Objekt-Bäumen

## Technische Schulden 🔧

- [ ] Config-Persistenz: Provider-Configs in DB oder File speichern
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

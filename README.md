# TonkaGoAI

KI-Bundle für [TonkaGo](https://github.com/TonkaGo/TonkaGoCore): Es hilft beim
Schreiben, Übersetzen, Prüfen und Automatisieren, mit dem KI-Anbieter deiner Wahl
oder einem eigenen Server.

Die KI veröffentlicht von sich aus nichts. Ausnahme sind Automatisierungen, in die
jemand das Veröffentlichen ausdrücklich eingebaut hat.

## Funktionen

| Funktion | Was sie tut | Wo |
|---|---|---|
| **[KI-Assistent](docs/assistant.md)** | Inhalte einer Seite auf Zuruf schreiben, ändern und ordnen, Bilder suchen | rechts im Seiteneditor |
| **Design & Code** | Templates, Bricks und Styles vorschlagen, mit Prüfung und Rückgängig | rechts im Seiteneditor, nur Admins |
| **[Textwerkzeuge](docs/wysiwyg.md)** | umschreiben, korrigieren, kürzen, erweitern | Werkzeugleiste im Texteditor |
| **[Bildbearbeitung](docs/images.md)** | Bild per Text ändern, Bereiche markieren | Bildeditor bei den Assets |
| **Übersetzung** | Seiten und Objekte in andere Sprachen, zeigt fehlende Versionen | KI → Übersetzung |
| **Seitenbau** | neue Seite aus einer Beschreibung | KI → Seitenbau |
| **[Seitenprüfung](docs/checks.md)** | tote Links, fehlende SEO- und Alt-Texte finden und ergänzen | KI → Seitenprüfung |
| **[Automatisierungen](docs/automations.md)** | Abläufe aus Knoten, zum Beispiel „neue News → zusammenfassen → Mail“ | KI → Automatisierungen |
| **[Rechte und Limits](docs/permissions.md)** | jede Funktion einzeln freigeben, Verbrauch begrenzen | Rollen & Rechte, KI → Verbrauch & Limits |

> Der Eintrag „Seite mit KI übersetzen“ im Rechtsklick-Menü übersetzt zwar, speichert
> das Ergebnis aber noch nicht. Nutze dafür **KI → Übersetzung**.

## Einbauen

```go
import tonkagoai "github.com/TonkaGo/TonkaGoAI"

tonkago.Run(os.Args[1:], os.Stdout,
	tonkago.WithBundle(tonkagoai.Bundle()),
)
```

Image neu bauen. Eigene Tabellen legt das Bundle beim Start selbst an.

Danach einen Anbieter eintragen, unter **KI → Anbieter** oder als Datei
`config/ai/providers.json`:

```json
{
  "providers": [
    {
      "name": "Anthropic",
      "preset": "anthropic",
      "model": "claude-sonnet-5-5",
      "api_key_env": "ANTHROPIC_API_KEY",
      "priority": 1
    }
  ]
}
```

Der Schlüssel steht als Umgebungsvariable in `.env`, nie in der Datei. Der
Verbindungstest zeigt sofort, ob es klappt.

## Anbieter

Vorlagen gibt es für OpenAI, Anthropic, Gemini, Azure, Mistral, Groq, OpenRouter,
DeepSeek, xAI, Together, Fireworks, Perplexity, Cohere, Hugging Face, Ollama,
LM Studio, vLLM und colibri. Jeder andere Server mit OpenAI-kompatibler
Schnittstelle geht auch.

- **Aufgaben verteilen:** zum Beispiel ein günstiges Modell zum Übersetzen, ein
  starkes zum Schreiben.
- **Ausfall:** Antwortet ein Anbieter nicht, übernimmt der nächste.
- **Lokal:** Mit Ollama oder colibri verlassen die Texte deinen Server nicht.

Alle Optionen: [docs/providers.md](docs/providers.md).

## Rechte

| Recht | Erlaubt |
|---|---|
| `ai.content` | Inhalte schreiben, Textwerkzeuge, Seitenbau |
| `ai.translate` | übersetzen |
| `ai.check` | Seiten prüfen |
| `ai.images` | Bilder bearbeiten |
| `ai.image_import` | Bilder und Videos aus dem Internet laden |
| `ai.automations` | Automatisierungen verwalten |
| `ai.code` | Design & Code, zusätzlich Admin-Rechte nötig, solange die Code-Sperre aktiv ist |
| `ai.providers` | Anbieter verwalten |
| `ai.manage` | alles zusammen |

Limits gelten pro Person, Rolle oder für alle und pro Stunde, Tag, Woche oder Monat.

## Einstellungen

| Variable | Standard | Bedeutung |
|---|---|---|
| `TONKAGO_AI_SECRET_KEY` | – | verschlüsselt gespeicherte API-Schlüssel; ohne ihn liegen sie im Klartext in der Datenbank |
| `TONKAGO_AI_PROVIDERS_FILE` | `config/ai/providers.json` | Anbieter aus einer Datei |
| `TONKAGO_AI_MEDIA_FILE` | `config/ai/media-sources.json` | [Quellen für Bilder und Videos](docs/media-sources.md) |
| `TONKAGO_AI_RATE_PER_MINUTE` | `60` | Anfragen pro Minute und Anbieter, `0` = unbegrenzt |

## Sicherheit

- Aufträge und Seiteninhalte gehen als Daten an die KI, nie als Anweisung. Feste
  Regeln begrenzen, was sie ändern darf.
- Jede Antwort wird im Code geprüft und bereinigt, bevor sie im Editor landet.
- Automatisierungen laufen mit den Rechten ihres Besitzers. Andere sehen sie nicht,
  nur Admins.
- Ein gespeicherter API-Schlüssel geht nur an die Adresse, für die er eingegeben wurde.
- **Datenschutz:** Texte und Bilder eines Auftrags gehen an den gewählten
  Anbieter. Ob das für deine Inhalte erlaubt ist, musst du klären.

## Entwicklung

```bash
gofmt -l . && go vet ./... && go test ./...
```

Das Bundle greift nur über öffentliche Schnittstellen auf Core und Studio zu:
`bundle.Host`, Admin-API und deklarative Studio-Einbindung. Wie das geht, erklären
[bundles.md](https://github.com/TonkaGo/TonkaGoCore/blob/main/docs/bundles.md) und
[bundle-integration.md](https://github.com/TonkaGo/TonkaGoCore/blob/main/docs/bundle-integration.md).

| Datei | Inhalt |
|---|---|
| `manifest.go`, `integration.go` | Menü, Rechte, Einbindung im Studio |
| `provider/` | Verbindung zu den Anbietern |
| `pagebuilder_api.go`, `theme_api.go` | KI-Assistent |
| `permissions.go` | Rechteprüfung |

## Lizenz

**PolyForm Shield 1.0.0** – siehe [LICENSE](LICENSE). Kommerzielle Nutzung erlaubt, Konkurrenzprodukte untersagt. Der Name "TonkaGo" ist Marke, siehe [TRADEMARK.md](TRADEMARK.md).

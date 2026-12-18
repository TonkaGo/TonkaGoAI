# Quellen für Bilder und Videos

Der Seiten-Assistent sucht Bilder und Videos in freien Bibliotheken. Welche das
sind, steht mit Adresse in `config/ai/media-sources.json` (anderer Pfad:
`TONKAGO_AI_MEDIA_FILE`). Ohne diese Datei gibt es keine Suche, nur Bilder, deren
Adresse im Auftrag steht. Eine Vorlage zum Kopieren ist
[media-sources.example.json](media-sources.example.json).

```json
{
  "sources": [
    { "name": "Pexels", "kind": "pexels", "url": "https://api.pexels.com/v1", "api_key_env": "PEXELS_API_KEY", "types": ["image", "video"] },
    { "name": "Wikimedia Commons", "kind": "commons", "url": "https://commons.wikimedia.org/w/api.php" }
  ]
}
```

| Feld | Bedeutung |
|---|---|
| `name` | eindeutiger Name (Pflicht), erscheint in Meldungen |
| `kind` | Format der Antworten: `pexels`, `pixabay`, `openverse`, `commons` oder `json` für jede andere API (Pflicht) |
| `url` | Adresse der API (Pflicht), nur `https` |
| `api_key_env` | **Name** der Umgebungsvariable mit dem Key, z. B. in `.env` |
| `types` | `image`, `video`; ohne Angabe alles, was die Quelle bietet |
| `disabled` | `true` schaltet die Quelle ab |

| Quelle | Bilder | Videos | Key | Grenze |
|---|---|---|---|---|
| [Pexels](https://www.pexels.com/api/) | ja | ja | kostenlos | 200 Anfragen pro Stunde, 20 000 pro Monat |
| [Pixabay](https://pixabay.com/api/docs/) | ja, bis 1280 px | ja | kostenlos | 100 Anfragen pro Minute |
| [Openverse](https://openverse.org) | ja | nein | keiner | wenige Suchen pro Tag |
| [Wikimedia Commons](https://commons.wikimedia.org) | ja | nein | keiner | kein festes Tageslimit |

- **Reihenfolge:** Die Quellen werden von oben nach unten gefragt. Findet eine
  nichts, ist sie gestört oder am Limit, kommt die nächste dran.
- **Limit erreicht:** Die Quelle pausiert so lange, wie sie es verlangt (ohne
  Angabe eine Stunde). Hilft keine andere, nennt die Antwort die Wartezeit.
- **Gleiche Suche:** Das Ergebnis bleibt 6 Stunden im Speicher, bei Pixabay 24,
  wie es die Regeln dort verlangen. Ein Neustart leert den Speicher.
- **Keys stehen nie in der Datei.** Ein `api_key` wird abgelehnt. Der Key geht
  nur an die `url` des Eintrags und folgt keiner Weiterleitung.
- **Fehlerhafter Eintrag:** Er schaltet nur sich selbst ab, der Grund steht im Log
  und in der Antwort, wenn die Suche nichts liefert. Ist das JSON ungültig,
  gilt keine Quelle, und die Antwort nennt den Fehler.
- **Änderungen** an der Datei gelten ab dem nächsten Auftrag. Neue
  Umgebungsvariablen brauchen einen neu erstellten Container
  (`docker compose up -d`).

## Andere Quellen (`json`)

Jede API, die auf eine GET-Anfrage mit JSON antwortet, lässt sich ohne Code
anbinden:

```json
{
  "name": "Beispiel",
  "kind": "json",
  "url": "https://api.example.com/search?q={query}&limit=20",
  "api_key_env": "EXAMPLE_API_KEY",
  "auth_header": "Authorization",
  "auth_prefix": "Bearer ",
  "types": ["image"],
  "license": "Beispiel-Lizenz",
  "results": "data.items",
  "fields": {
    "url": "files.0.link",
    "title": "description",
    "creator": "user.name",
    "page": "link",
    "width": "width",
    "height": "height"
  }
}
```

| Feld | Bedeutung |
|---|---|
| `url` | Adresse mit `{query}` für die Suchwörter. Steht der Key in der Adresse, dort `{key}` einsetzen |
| `auth_header`, `auth_prefix` | Header für den Key; ohne Angabe `Authorization` ohne Präfix |
| `types` | genau ein Wert. Für Bilder und Videos zwei Einträge anlegen |
| `license` | Name der Lizenz, unter der alle Treffer stehen (Pflicht). Sie erscheint im Nachweis |
| `results` | Pfad zur Liste der Treffer; leer, wenn die Antwort selbst die Liste ist |
| `fields.url` | Pfad zur Bild- oder Videodatei in einem Treffer (Pflicht) |
| übrige `fields` | `title`, `creator`, `page`, `width`, `height` und bei Videos `duration` in Sekunden |

Pfade trennen die Ebenen mit einem Punkt, Zahlen zählen Listen ab 0. Ob die
Quelle das Speichern und die geplante Nutzung erlaubt, prüft, wer sie einträgt.

## Rechte

Urheber, Quelle und Seite stehen im Copyright des Assets, und der Nachweis kommt
in den Block. Bei Pexels und Pixabay ist er nach der Lizenz nicht Pflicht, beide
bitten aber darum. Die Nutzungsbedingungen der Anbieter prüft, wer den Key
anlegt.

## Nicht unterstützt

- **Unsplash:** Die API-Regeln verlangen, dass Bilder direkt von Unsplash
  geladen werden. Als Asset gespeicherte Kopien sind nicht erlaubt.
- **Splitshire** und andere Seiten ohne API.

# Seitenprüfung

Unter KI → Seitenprüfung prüft das Bundle alle Dokumente, die der
Benutzer sehen darf. Recht: `ai.check`.

## Befunde

| Code | Schwere | Ergänzbar |
|---|---|---|
| `seo_title_missing` | Warnung | ja: SEO-Titel (höchstens 70 Zeichen) |
| `seo_description_missing` | Hinweis | ja: SEO-Beschreibung (höchstens 160 Zeichen) |
| `image_alt_missing` | Hinweis | ja: Alt-Text des Bild-Editables |
| `empty_editable` | Warnung | ja: Text des Editables |
| `translation_missing` | Hinweis | nein; nur wenn mehrere Sprachen aktiv sind |
| `dead_link_target`, `dead_internal_link`, `broken_image` | Fehler | nein |
| `unpublished`, `multiple_h1` | Hinweis | nein |

Bedienung:

- **Öffnen:** Ein Klick auf die Seite oder auf „Öffnen“ öffnet sie als
  Tab im Studio (iframe-Bridge `open`). Außerhalb des Studios führt der
  Link auf `/admin/documents/<id>`.
- **Filter:** alle Befunde, nur ergänzbare, nur Fehler, oder Fehler und
  Warnungen.

## Ergänzen in allen Sprachen

„Ergänzen“ zeigt das Feld für jede verknüpfte Sprachversion der Seite
(Übersetzungsgruppe). Versionen ohne dieses Editable sind gesperrt.

- **Selbst ausfüllen**, oder **Mit KI vorschlagen**. Dafür braucht man
  zusätzlich `ai.content`, und es zählt als Verbrauch „Inhalte“.
  - Die KI schreibt pro Sprache aus dem Seiteninhalt; beim Alt-Text
    kommen Dateiname und Pfad des Bildes dazu.
  - Vorschläge landen nur in den Feldern. Gespeichert wird erst mit
    „Speichern“.
- **SEO-Titel und SEO-Beschreibung** werden direkt in den
  Dokumenteinstellungen gespeichert, genau wie in den
  Studio-Einstellungen. Auf veröffentlichten Seiten gelten sie sofort;
  dafür ist das Veröffentlichen-Recht nötig.
  - Es ändert sich nur das eine Feld (`bundle.DocumentSettingsHost`).
- **Alt-Text und Text** werden als Entwurf gespeichert. Veröffentlicht
  wird im Seiteneditor.
- **Rechte:** Jede Änderung läuft über den Core-Host mit den Rechten
  des Benutzers. Werte für Dokumente außerhalb der Übersetzungsgruppe
  werden abgelehnt.

## API

Alle Aufrufe sind POST mit `{document_id, fix, field}`.

| Pfad | Zweck |
|---|---|
| `/admin/plugins/ai/checks/run` | Bericht `{scanned, findings:[{path, severity, code, message, document_id, language, fix, field}]}` |
| `/admin/plugins/ai/checks/versions` | Sprachversionen mit aktuellem Wert, `max_length`, `can_suggest` |
| `/admin/plugins/ai/checks/suggest` | KI-Vorschläge `{suggestions: {document_id: text}}`; speichert nichts |
| `/admin/plugins/ai/checks/apply` | `values:[{document_id, value}]` speichern |

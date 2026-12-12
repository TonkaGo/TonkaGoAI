# WYSIWYG-Erweiterung (Bundle-Integration)

Die KI-Aktionen im Rich-Text-Editor werden vollständig über die
deklarative Integration des Core (`tonkago.Integration`) bereitgestellt
— das Bundle ändert weder Core noch Studio.

## Aktionen

| Button | Endpunkt | Wirkung |
|---|---|---|
| Umschreiben | `POST /admin/plugins/ai/actions/rewrite` | Gleicher Sinn, bessere Form |
| Korrigieren | `POST /admin/plugins/ai/actions/correct` | Rechtschreibung/Grammatik |
| Kürzen | `POST /admin/plugins/ai/actions/shorten` | Deutlich kürzer, Kernaussagen bleiben |
| Erweitern | `POST /admin/plugins/ai/actions/expand` | Sinnvoll ergänzen |
| Text generieren | `POST /admin/plugins/ai/actions/generate` | Neuer Text aus Prompt (Markierung = Anweisung) |

## Vertrag

- Der Studio-Editor sendet `POST {text, selection, field}` an den
  Endpunkt. `selection` (Markierung) hat Vorrang vor dem Feldtext.
- Die Antwort ist `{text: "<replaced HTML>"}` — der Core sanitisiert
  die Rückgabe serverseitig (Allowlist), Skripte/`javascript:`-URLs
  werden entfernt. Das Bundle muss trotzdem nie Skripte liefern.
- Alle Aufrufe laufen same-origin mit Session-Cookie und
  `X-CSRF-Token` (aus `/auth/me`) hinter der Plugin-Guard
  (`ai.manage`).
- Ohne konfigurierten Anbieter antwortet der Endpunkt mit einer
  klaren Fehlermeldung als Toast, statt zu hängen (Timeouts 45/50 s).

## Registrierung

Die Buttons deklariert `Integration()` in `integration.go`
(`WysiwygActions`). Der Host generiert daraus das Studio-Modul
(`/admin/plugins/ai/integration-module.js`) und bindet die Aktionen
in die gemeinsame Rich-Text-Leiste von Dokument- und Objekt-Editor
ein. Dieselbe Deklaration liefert auch die Baum-Kontextmenüs
(„Seite/Objekt mit KI übersetzen/prüfen") und die Editor-Aktionen in
den Fußleisten — alles bleibt im Bundle.

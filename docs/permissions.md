# KI-Rechte, Verbrauch und Limits

## Rechte (Rollen & Rechte → Gruppe „KI“)

Jede KI-Funktion hat ein eigenes Recht.

- **Einzelne Personen:** eine Rolle mit den gewünschten KI-Rechten
  anlegen und der Person zuweisen.
- **Zugang zum Menü „KI“:** Schon ein einziges KI-Recht öffnet es. Jede
  Person sieht nur die Bereiche, Knöpfe und Panels ihrer Rechte; das
  Studio-Modul wird pro Benutzer erzeugt.
- **Zweite Prüfung:** Jeder Endpunkt prüft sein Recht noch einmal selbst
  (`permissions.go`). Ein neuer, nicht zugeordneter Endpunkt verlangt
  `ai.manage`.

| Recht | Erlaubt |
|---|---|
| `ai.manage` | Alle KI-Funktionen (schließt die übrigen Rechte ein) |
| `ai.providers` | Anbieter, Modelle und API-Keys einrichten und testen |
| `ai.translate` | Seiten, Objekte und Texte übersetzen |
| `ai.content` | Texte umschreiben, kürzen, erweitern und generieren; Seiten mit Inhalten füllen. Kein Code |
| `ai.check` | Seitenprüfung, Seiten und Objekte prüfen |
| `ai.automations` | Automationen anlegen, bearbeiten und starten. Flows laufen mit den Rechten ihres Besitzers; verliert er das Recht, stoppen sie. Fremde Flows sehen nur Admins |
| `ai.images` | KI-Werkzeug im Bild-Editor. Speichern braucht zusätzlich das Speichern-Recht auf das Asset |
| `ai.image_import` | Externe Bilder im Seitenassistenten suchen oder laden und als Assets mit Copyright anlegen. Braucht zusätzlich Hochladen und Erstellen bei Assets |
| `ai.code` | Layout, Seiten-Templates, Theme-CSS/JS und Bricks erzeugen lassen. Braucht zusätzlich `theme.files` |

**Code oder nur Inhalt:** Wer nur `ai.content` hat, kann Inhalte
bearbeiten, aber nie Dateien ändern. Code schreibt die KI nur mit
`ai.code`.

### Code-Sperre

Unter KI → Verbrauch & Limits ist die Code-Sperre standardmäßig aktiv.
Dann wirkt `ai.code` nur zusammen mit Admin-Rechten, auch bei
`ai.manage`. Nur Admins schalten die Sperre um.

Auch bei ausgeschalteter Sperre bleiben zwei Dinge Admins vorbehalten,
weil sie Code im Browser der Besucher ausführen:

- JavaScript-Dateien übernehmen (herunterladen darf sie jeder mit
  `ai.code`),
- neue Ausgaben mit `html` in Templates und Bricks. Bestehende bleiben
  erlaubt.

## Verbrauch

Jeder Anbieter-Aufruf eines Benutzers, der etwas kosten kann, wird in
`ai_usage` gespeichert, mit Funktion, Anbieter, Modell, Tokens und Bildern. Flows
zählen als Automationen ihres Besitzers.

- **Tokens:** Sie stammen aus der Antwort des Anbieters (OpenAI `usage`,
  Anthropic `usage`). Liefert er keine, schätzt das Bundle etwa 4
  Zeichen pro Token.
- **Aufbewahrung:** Einträge werden nach 400 Tagen gelöscht.
- **Eigener Verbrauch:** Die Seite KI → Verbrauch & Limits zeigt jedem
  seinen Verbrauch für diese Stunde, heute, diese Woche und diesen Monat,
  mit den Limits, die für ihn gelten.
- **Admins** sehen zusätzlich den Monatsverbrauch aller Benutzer, nach
  Funktion aufgeschlüsselt.

## Limits

Nur Admins legen Limits fest. Eine Zeile besteht aus:

- **Gilt für:** Alle, eine Rolle oder eine Person.
- **Funktion:** alle KI-Funktionen oder eine davon (Übersetzen, Inhalte,
  Prüfen, Automationen, Bilder, Code, Anbieter-Tests).
- **Zeitraum:** pro Stunde, Tag, Woche (ab Montag) oder Monat, jeweils
  nach Kalender in Serverzeit.
- **Höchstwerte:** Anfragen, Tokens, Bilder. 0 bedeutet unbegrenzt.

Welches Limit gilt, wird pro Funktion und Zeitraum entschieden:

1. Ein Limit der Person ersetzt die Rollen-Limits.
2. Rollen-Limits ersetzen das Limit für alle.
3. Bei mehreren Rollen gilt der großzügigste Wert.
4. Eine Zeile mit lauter 0 hebt das Limit für diese Person oder Rolle
   auf.

Admins sind ausgenommen.

Vor jedem Anbieter-Aufruf prüft der Meter alle geltenden Limits und
reserviert den erwarteten Verbrauch. Gleichzeitige Aufrufe können ein
Limit deshalb nicht gemeinsam überschreiten. Danach wird der echte
Verbrauch eingetragen
(`provider.Meter`, ein Wert im Request-Kontext). Ist eines erreicht,
gilt:

- Der Aufruf unterbleibt, und es springt kein Ersatz-Anbieter ein.
- Die Meldung nennt das Limit und den Zeitpunkt, ab dem es wieder geht:
  „KI-Limit erreicht: 50 000 Tokens pro Tag (Übersetzen). Wieder möglich
  ab 19.12.2026 00:00.“
- Bildlimits gelten nur für Bildaufrufe.

Ein Datenbankfehler bei der Prüfung lässt den Aufruf durch und wird
geloggt. Limits begrenzen Kosten und sollen die Redaktion nicht
blockieren.

## API

| Methode | Pfad | Zweck |
|---|---|---|
| GET | `/admin/plugins/ai/usage/api` | Eigener Verbrauch und eigene Limits. Admins zusätzlich: alle Benutzer, Rollen, Limits, Code-Sperre |
| PUT | `/admin/plugins/ai/usage/limits` | `{limits:[{scope, subject_id, feature, period, max_requests, max_tokens, max_images}]}` ersetzt alle Limits (nur Admins, höchstens 500 Zeilen) |
| PUT | `/admin/plugins/ai/usage/settings` | `{code_admin_only: bool}` (nur Admins) |

Migration `910008`: Tabellen `ai_usage`, `ai_limits` und `ai_settings`.

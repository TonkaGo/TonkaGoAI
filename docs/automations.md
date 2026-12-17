# Automatisierungen (n8n-Stil im Bundle)

Flows leben komplett im Bundle (Tabelle `ai_flows`, Migration
`000002`) und werden von einem Worker per Polling ausgeführt — kein
Core-Eingriff, volle Update-Fähigkeit bleibt erhalten.

## Aufbau eines Flows

```
Trigger → Schritt 1 → Schritt 2 → … → (max. 12 Schritte)
```

### Trigger

| Typ | Auslösung | Daten |
|---|---|---|
| `manual` | Button „Jetzt ausführen" im Studio | — |
| `schedule` | Worker-Polling alle 30 s, wenn `next_run_at` erreicht | `every_minutes` |
| `new_object` | Neues Objekt der Klasse seit der letzten Ausführung | `class_key` |
| `document_published` | Veröffentlichte Seite wurde aktualisiert | — |

### Schritte

| Typ | Wirkung | Parameter |
|---|---|---|
| `ai_text` | KI-Text aus Prompt generieren (Protokoll-Notiz) | `prompt` |
| `site_check` | Website-Prüfung laufen lassen, Befundzahl melden | — |
| `mail` | E-Mail-Dokument an Empfänger senden | `document_id`, `recipients`, `subject` |
| `translate_object` | Objekt-Textfelder übersetzen (Entwurf) | `object_id` |
| `translate_page` | Seiten-Editables übersetzen (Entwurf) | `document_id`, `target_language` (leer = nächste installierte Sprache) |

Beispiel „neue Bestellung → E-Mail": Trigger `new_object` mit
`class_key=shop_order`, Schritt `mail` mit dem Bestätigungsdokument.
Beispiel „neue Seite → übersetzen": Trigger `document_published`,
Schritt `translate_page`.

## Editor (visuell)

Die Automatisierungen-Seite (`/admin/plugins/ai/automations`) zeigt
links die Flow-Liste, in der Mitte ein Canvas (Trigger-Knoten →
Schritt-Knoten → Ende) und rechts den Schritt-Editor mit den
Parameter-Feldern des gewählten Typs. „Flow speichern" sichert den
Flow, „Jetzt ausführen" startet ihn sofort. Status, letzte Ausführung
und letzte Meldung stehen an jedem Flow.

## Ausführung & Protokoll

- Der Worker (`automationWorker`) pollt alle 30 Sekunden und führt
  fällige Flows aus (Zeitplan über `next_run_at`, Ereignis-Trigger
  über Wasserzeichen: `last_run_at`).
- Nach jeder Ausführung werden `last_run_at`, `last_status`
  (`ok`/`error`), `last_message` und `next_run_at` aktualisiert.
- Jeder Flow hat einen **Besitzer** (`owner_user_id`, der Nutzer, der
  ihn zuletzt gespeichert hat). Geplante und ereignisgesteuerte Läufe arbeiten mit
  dessen **aktuellen** Rechten (`Host.UserAccess`). Ist der Besitzer
  deaktiviert oder fehlt ihm `ai.manage`, bricht der Lauf mit
  Protokolleintrag ab. Ein manueller Lauf („Jetzt ausführen“) nutzt die
  Rechte des klickenden Nutzers. Ein Flow kann also nie mehr, als sein
  Besitzer darf.
- Alle Lese- und Schreibaktionen laufen über `bundle.Host`; Ergebnisse
  sind Entwürfe und werden nie automatisch veröffentlicht. Flows ohne
  Besitzer (angelegt vor Migration 910004) laufen erst wieder, wenn
  sie im Studio neu gespeichert werden.

## API (Bundle-intern, hinter Plugin-Guard)

- `GET /admin/plugins/ai/automations/list`
- `POST /admin/plugins/ai/automations/create` (Anlegen/Aktualisieren)
- `POST /admin/plugins/ai/automations/{id}/run`

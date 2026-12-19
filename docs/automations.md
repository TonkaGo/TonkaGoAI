# Automatisierungen (Knoten-Editor im n8n-Stil)

Automatisierungen sind gerichtete Graphen aus Knoten:

- genau **ein Auslöser**,
- beliebige Logik-, Daten-, KI- und Ausgabe-Knoten,
- Verbindungen zwischen den Ausgängen (Ports) der Knoten.

Alles lebt im Bundle: Tabellen `ai_flows` (Spalte `graph`),
`ai_flow_runs`, `ai_flow_events`, `ai_flow_watch` (Migrationen `910005`, `910009`).
Ereignisse kommen über den Event-Bus des Core (`tonkago.EventSubscriber`, Abo `ai.automations`,
siehe Core `docs/events.md`): dauerhaft, in Reihenfolge, bei Fehlern wiederholt.

## Editor

`/admin/plugins/ai/automations` nutzt die volle Fensterbreite. Er
besteht aus diesen Bereichen:

- **Links:** Tab **Flows** mit Liste, Suche, Statuspunkt und
  Aktiv-Schalter. Tab **Bausteine** mit der Palette aller Knoten.
  Ein Baustein lässt sich auf die Fläche **ziehen** oder anklicken; ein
  Klick hängt ihn an den gewählten Knoten an.
- **Mitte:** Arbeitsfläche mit diesen Funktionen:
  - Fläche ziehen = verschieben, Mausrad = scrollen, Strg + Mausrad =
    Zoom.
  - Knoten ziehen (rastet auf 20 px ein).
  - Vom Ausgang ziehen = verbinden. Loslassen auf freier Fläche öffnet
    die **Schnellsuche** und verbindet den neuen Knoten direkt.
    Doppelklick auf die Fläche öffnet ebenfalls die Schnellsuche.
  - Verbindungen anklicken = auswählen bzw. löschen.
  - Zoom-Leiste mit „Alles zeigen“ und Vollbild.
- **Rechts:** Inspector für den gewählten Knoten:
  - Name, Notiz und Parameter.
  - **Variablen-Auswahl** (`{ }`) mit allen Werten der vorgelagerten
    Knoten.
  - JSON-Prüfung, Webhook-URL mit Kopieren und Erneuern.
  - „Bei Fehler weitermachen“ und „Deaktiviert“.
  - Die Ausgabe des Knotens im gewählten Lauf.
- **Unten:** Läufe, also die letzten 100 Ausführungen. Jeder Lauf
  zeigt Schritt, Status, Meldung, Dauer und Ausgabe. Ein ausgewählter
  Lauf färbt die durchlaufenen Pfade auf der Fläche ein.
- **Werkzeugleiste:** Name, Aktiv, ungespeichert-Hinweis, **KI-Entwurf**,
  **Testen**, **Speichern** und ein Menü (Automatisch anordnen,
  Duplizieren, Export/Import als JSON, Löschen).

**Entwürfe:** Speichern geht jederzeit, auch ohne Auslöser oder mit
fehlenden Pflichtfeldern. Ein unvollständiger Flow wird als pausierter
Entwurf abgelegt, die Anzeige nennt, was noch fehlt. Aktivieren und
Ausführen sind erst möglich, wenn er vollständig ist. War der Flow aktiv,
fragt der Editor, ob er als pausierter Entwurf gespeichert werden soll.
Schutzregeln (gesperrte Bereiche, bekannte Knotentypen, keine Schleifen)
gelten auch für Entwürfe.

**Neu** bietet Vorlagen sowie „Mit KI beschreiben“ an. Beim
KI-Entwurf beschreibst du in Worten, was passieren soll. Die KI baut
daraus einen Graphen aus dem Katalog. Er wird geprüft, Webhook-Tokens
werden neu erzeugt, und er landet ungespeichert im Editor.

**Testen** führt den aktuellen (auch ungespeicherten) Graphen sofort
aus. Je nach Auslöser fragt der Test nach Testdaten:

- Element-Ereignis: eine Element-ID. Das Element wird geladen und
  als Ereignis mit der Aktion `test` durchgespielt.
- Webhook und Manuell: JSON-Payload.

### Tastatur

| Taste | Wirkung |
|---|---|
| Entf / Rücktaste | Knoten oder Verbindung löschen |
| Strg + D | Knoten duplizieren |
| Strg + Z / Strg + Y | Rückgängig / Wiederholen |
| Strg + S | Speichern |
| Strg + Enter | Testen |
| Tab | Schnellsuche (neuer Knoten am gewählten) |
| F | Alles zeigen |
| + / − | Zoom |

## Auslöser

| Knoten | Wann | Daten im Ablauf |
|---|---|---|
| `trigger.manual` | Button / Test | `trigger.payload` |
| `trigger.schedule` | `interval` (alle n Minuten), `daily` (Uhrzeit), `weekly` (Wochentage 1=Mo … 7=So + Uhrzeit), optional mit Zeitzone | `trigger.scheduled_at` |
| `trigger.element` | Objekt, Seite oder Asset: `create`, `save`, `publish`, `unpublish`, `delete`, `move`, `rename`. Filter: Klasse, Pfad-Präfix, „nur wenn sich Felder ändern“ (`watch_fields`) | `trigger.event.{kind,action,id,path}`, `trigger.object`/`document`/`asset`, `trigger.changed` |
| `trigger.event` („Ereignis“) | Muster aus dem Event-Bus, kommagetrennt: `form.submitted`, `custom.order.*`, `mail.failed`, `page.not_found`, `search.no_results`, `job.failed`, `document.publish` … (`security.*` nie). Optional `allow_chain` | `trigger.event.{name,data,kind,id,path}`, bei Element-Ereignissen `trigger.object`/`document`/`asset` |
| `trigger.webhook` | `POST /b/ai/webhook/{token}` (öffentlich, Token ≥ 32 Zeichen) | `trigger.payload` (JSON), `trigger.body` (Rohtext) |

Ablauf von Element-Ereignissen:

1. Das Bus-Abo schreibt ein Ereignis nur dann in die Warteschlange
   `ai_flow_events`, wenn ein aktiver Flow darauf wartet: bei
   Element-Ereignissen auf `Elementtyp:Aktion`, sonst auf das
   Namensmuster eines Ereignis-Auslösers. Doppelte Zustellungen
   ignoriert die Warteschlange (`bus_id`). Fehlt die Datenbank, stellt
   der Bus erneut zu.
2. Der Worker (alle 5 s, bei neuen Ereignissen sofort) holt die
   Ereignisse mit `FOR UPDATE SKIP LOCKED`. Das ist bei mehreren
   Instanzen sicher.
3. Er prüft die Filter und startet die passenden Flows.

`watch_fields` speichert pro Element einen Fingerabdruck der
genannten Felder. Ein Flow läuft dann nur, wenn sich einer der Werte
wirklich geändert hat, z. B. „Preis geändert → Slack-Nachricht“.

## Knoten-Katalog

Jeder Aktionsknoten hat den Ausgang `main` und einen roten `error`-Ausgang.

**Logik**

| Knoten | Wirkung | Ausgänge |
|---|---|---|
| `logic.if` | Vergleich `left` *Operator* `right` | `true`, `false` |
| `logic.filter` | Bricht den Zweig ab, wenn die Bedingung nicht gilt | `main` |
| `logic.switch` | Vergleicht `value` mit bis zu 4 Fällen | `case1`…`case4`, `default` |
| `logic.set` | Variablen setzen (`name = Wert`, eine pro Zeile) → `vars.name` | `main` |
| `logic.for_each` | Liste durchlaufen (max. 200), `item`/`index` im Zweig | `each`, `done` |
| `logic.wait` | Warten (max. 30 s) | `main` |
| `logic.stop` | Lauf mit Status `ok` oder `error` und Meldung beenden | – |

Operatoren: `equals`, `not_equals`, `contains`, `not_contains`,
`starts_with`, `ends_with`, `gt`, `gte`, `lt`, `lte`, `empty`,
`not_empty`, `regex`, `is_true` (optional Groß/klein ignorieren).

**Daten (über `bundle.Host`, mit den Rechten des Flows)**

| Knoten | Wirkung |
|---|---|
| `object.get` / `object.list` | Objekt laden, Objekte suchen (Klasse, Suchtext, Status, Ordner, „angelegt in den letzten n Minuten“, max. 100) → `items`, `total`, `first` |
| `object.create` | Objekt anlegen (Klasse, Schlüssel, Ordner-ID oder Ordnerpfad, Felder als JSON, optional veröffentlichen) |
| `object.update` / `object.set_field` | Felder schreiben (zusammenführen oder ersetzen) bzw. genau ein Feld setzen |
| `object.publish` / `object.delete` | Veröffentlichen/zurückziehen, in den Papierkorb |
| `document.get` / `document.list` | Seite mit Editables laden, Seiten suchen (Typ, Pfad, Sprache, Status, Suchtext, „geändert in den letzten n Minuten“) |
| `document.create` / `document.update` | Seite anlegen bzw. Inhalte (Editables-JSON), SEO-Titel und Navigationsname setzen, optional veröffentlichen |
| `document.publish` / `document.delete` | Veröffentlichen/zurückziehen, in den Papierkorb |
| `folder.ensure` | Objektordner-Pfad anlegen, falls er fehlt → `id` |

**KI (Anbieter-Aufgabe wählbar, Standard `automate`)**

| Knoten | Ergebnis |
|---|---|
| `ai.text` | Freier Prompt mit optionaler Rolle → `text` |
| `ai.summarize` | kurz, mittel, lang oder Meta-Beschreibung (≤ 155 Zeichen) → `text` |
| `ai.classify` | genau eine der Kategorien → `category` (ideal vor einer Weiche) |
| `ai.extract` | strukturierte Felder aus Freitext → `data` (JSON) |
| `ai.translate` | Text in Zielsprache → `text` |
| `object.translate` | Textfelder eines Objekts übersetzen und speichern |
| `document.translate` | Text-Editables übersetzen, als Entwurf in die Zielseite speichern (ohne Zielseite nur Ausgabe) |
| `ai.site_check` | Website-Prüfung → Befunde |

**Ausgabe**

| Knoten | Wirkung |
|---|---|
| `mail.send` | E-Mail-Dokument des CMS an Empfänger, Template-Daten als JSON |
| `http.request` | GET/POST/PUT/PATCH/DELETE an externe APIs (Slack, Teams, CRM …), Header, Body → `status`, `body`, `json` |
| `util.log` | Meldung ins Lauf-Protokoll |

## Ausdrücke

In jedem Parameter: `{{ pfad | filter }}`.

- **Pfade:**
  - `trigger.…` sind die Daten des Auslösers.
  - `nodes.<knoten-id>.…` ist die Ausgabe eines früheren Knotens.
  - `vars.…` sind die Werte aus `logic.set`.
  - `item`/`index` stehen in Schleifen bereit.
  - `flow.id`/`flow.name` beschreiben den Flow.
  - `now.iso`, `now.date`, `now.time`, `now.year`, `now.month`,
    `now.day`, `now.weekday`, `now.unix` und `now.de` liefern die
    aktuelle Zeit.
- **Filter:** `upper`, `lower`, `trim`, `text` (HTML entfernen),
  `slug`, `json`, `length`, `first`, `last`, `join:", "`,
  `truncate:120`, `default:"–"`, `urlencode`, `number`.
- Besteht ein Parameter aus genau einem Ausdruck, wird der Rohwert
  übergeben (Liste, Objekt, Zahl). Das ist z. B. für `for_each` nötig.
- In JSON-Parametern (`*_json`, HTTP-`body`) werden Texte
  JSON-sicher escaped. Eingesetzte Werte können also das JSON nicht
  brechen.
- In `recipients` ergibt ein Platzhalter genau einen Empfänger, auch
  wenn der Wert Kommas oder Zeilenumbrüche enthält. Für mehrere
  Empfänger aus einer Liste braucht es den Filter `join`:
  `{{ vars.empfaenger | join:", " }}`.
- In `headers` bleibt ein eingesetzter Wert in seiner Zeile.

## Ausführung, Fehler, Protokoll

- **Fehlerpfad:** Wirft ein Knoten einen Fehler, gilt diese Reihenfolge:
  1. Ist der `error`-Ausgang verbunden, läuft der Fluss dort weiter
     (`nodes.<id>.error` enthält die Meldung).
  2. Sonst, wenn „Bei Fehler weitermachen“ aktiv ist, läuft er über
     `main` weiter.
  3. Sonst endet der Lauf mit Fehler.
- Deaktivierte Knoten werden übersprungen. Der Fluss läuft über ihren
  ersten Ausgang weiter (`main`, bei Wenn/Dann `true`).
- **Grenzen pro Lauf:** 500 ausgeführte Knoten, 200 Schleifenelemente,
  5 Minuten Laufzeit. Pro Flow: 60 Knoten, 150 Verbindungen,
  keine Zyklen.
- **Grenze für Daten:** Ein Ausdruck ergibt höchstens 1 MiB, alle
  gespeicherten Werte eines Laufs zusammen höchstens 32 MiB. Darüber
  endet der Knoten mit einem Fehler.
- **Protokoll:** Jeder Lauf landet in `ai_flow_runs` mit Modus
  (`manual` für Test und „Jetzt ausführen“, `schedule`, `event`,
  `webhook`), Status, Meldung, Auslöser-Daten (Tests mit
  `trigger.test = true`) und allen Schritten (Ausgaben gekürzt auf 8 KB). Die
  letzten 100 Läufe pro Flow bleiben erhalten.
- **Webhook-Antwort:** `{flow, run_id, status, message, response}`.
  `response` ist `vars.response`, wenn ein Knoten sie gesetzt hat. Bei
  Fehler antwortet der Webhook mit HTTP 422.

## Sicherheit

- **Rechte:** Jeder Flow hat einen Besitzer, nämlich den Nutzer, der
  ihn zuletzt gespeichert hat.
  - Zeitplan-, Ereignis- und Webhook-Läufe arbeiten mit dessen
    **aktuellen** Rechten (`Host.UserAccess`). Ist der Besitzer
    deaktiviert oder fehlt ihm `ai.automations`, startet der Lauf nicht.
  - Nur der Besitzer und Administratoren sehen, starten, ändern und
    löschen einen Flow. Für alle anderen gibt es ihn nicht (404), auch
    nicht mit `ai.manage`.
  - Ereignis-Läufe sehen nur Elemente, die der Besitzer lesen darf.
    Daten von Ereignissen ohne Element (z. B. `form.submitted`) bekommt
    nur ein Flow, dessen Besitzer `events.view` hat oder Administrator
    ist.
  - `mail.send` verschickt nur E-Mail-Dokumente, die der Besitzer lesen
    darf.
  - Test und „Jetzt ausführen“ nutzen die Rechte des klickenden
    Nutzers.
  - Ein Flow kann also nie mehr, als sein Besitzer darf.
- **Endlosschleifen:**
  - Ein Flow löst sich nie selbst aus.
  - Änderungen durch andere Flows lösen nur aus, wenn „Auch auf
    Änderungen anderer Automatisierungen reagieren“ aktiv ist.
  - Ketten enden nach Tiefe 3.
- **Geschützte Bereiche:** Typen und Parameter, die Benutzer, Rollen,
  Rechte, Passwörter, Tokens, Einstellungen oder Plugins betreffen,
  lehnt die Validierung ab.
- **HTTP-Knoten:**
  - Nur `http(s)`, Methoden-Allowlist, 20 s Timeout, max. 5
    Weiterleitungen, Antwort max. 256 KB.
  - Interne Ziele (Loopback, private Netze, CGNAT, Link-Local, Metadaten)
    werden **beim Verbindungsaufbau** anhand der aufgelösten IP
    blockiert. Das gilt auch gegen DNS-Rebinding.
  - „Interne Ziele erlauben“ wirkt nur für Administratoren.
- **Webhook:** nur `POST`, Token mit mindestens 32 Zeichen, Vergleich
  in konstanter Zeit, Body max. 256 KB. Jedes Token gehört zu genau
  einem Flow; eine Kopie bekommt ein neues.
- Alle Admin-Endpunkte liegen hinter dem Plugin-Guard (Session, CSRF,
  `ai.manage`).

## Vorlagen

| Vorlage | Ablauf |
|---|---|
| Leer | nur Manuell-Auslöser |
| SEO-Titel bei Veröffentlichung | Seite veröffentlicht → KI-Titel → SEO-Titel setzen |
| KI-Zusammenfassung für neue Objekte | Objekt angelegt → zusammenfassen → Feld setzen |
| Wöchentliche Website-Prüfung | Montag 07:00 → Prüfung → bei Befunden E-Mail |
| Webhook → Objekt anlegen | Webhook → KI extrahiert Felder → Objekt anlegen → Antwort |
| Preis-Wächter | Feld `price` geändert → Chat-Webhook |
| Anfragen klassifizieren | neues Objekt → KI-Kategorie → Weiche → Feld/Benachrichtigung |
| Tägliche Zusammenfassung | täglich → neue Objekte der letzten 24 h → KI-Digest → E-Mail |

## Kompatibilität

Flows aus der ersten Version (Auslöser + Schrittliste) werden beim
Laden automatisch in Graphen umgewandelt:

- `manual` → `trigger.manual`
- `schedule` → `trigger.schedule`
- `new_object` → `trigger.element` (`create`)
- `document_published` → `trigger.element` (`publish`)

Schritte werden zu einer Kette. Mit dem nächsten Speichern liegen sie
im neuen Format vor.

## API (hinter dem Plugin-Guard)

| Methode | Pfad | Zweck |
|---|---|---|
| GET | `…/automations/catalog` | Knoten, Klassen, Sprachen, Vorlagen, Webhook-Basis |
| GET | `…/automations/list` | Flows mit Status |
| GET | `…/automations/{id}` | ein Flow |
| GET | `…/automations/{id}/runs` | letzte Läufe |
| POST | `…/automations/save` | anlegen/ändern; unvollständig = pausierter Entwurf mit `issue`, `422` bei `enabled: true` |
| POST | `…/automations/run` | ungespeicherten Graphen testen |
| POST | `…/automations/{id}/run` | gespeicherten Flow ausführen (`payload` oder `element`) |
| POST | `…/automations/{id}/enable` · `/delete` · `/duplicate` | Verwaltung |
| POST | `…/automations/ai-draft` | KI-Entwurf aus Beschreibung |
| POST | `/b/ai/webhook/{token}` | öffentlicher Webhook-Auslöser |

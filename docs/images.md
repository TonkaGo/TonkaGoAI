# KI-Bildbearbeitung (Bild-Editor im Studio)

Bilder lassen sich direkt im Bild-Editor des Studios (Assets →
Bearbeiten) per Text bearbeiten. Das Werkzeug liegt in derselben
Werkzeugleiste wie Drehen und Spiegeln; es gibt keinen eigenen Tab.

## Bedienung

1. In der Werkzeugleiste auf **KI** klicken. Über dem Bild erscheint
   die Prompt-Leiste.
   - Drehen, Spiegeln, Zuschneiden und Größe sind gesperrt, solange die
     KI-Bearbeitung offen ist.
   - Offene geometrische Änderungen zuerst speichern oder zurücksetzen.
2. **Beschreiben**, was sich ändern soll, oder eine **Schnellaktion**
   wählen:
   - Qualität verbessern
   - Markiertes entfernen
   - Hintergrund ersetzen
   - Hintergrund weichzeichnen
3. Optional: Mit dem **Pinsel** direkt auf dem Bild den Bereich
   markieren (Radierer, Pinselgröße, „Markierung löschen“).
   - Ohne Markierung wird das ganze Bild bearbeitet.
   - Mit Markierung ändert sich nur dieser Bereich.
4. **Vorschau erzeugen.** Das Ergebnis erscheint im selben Canvas.
   - „Vorher“ gedrückt halten zeigt das Original.
   - Ein weiterer Auftrag arbeitet mit der Vorschau weiter.
5. **Als neue Version übernehmen** speichert das Ergebnis.
   - Das Original bleibt im Versionsverlauf und lässt sich dort
     wiederherstellen.
   - **Verwerfen** löscht die Vorschau.

Tastatur: Strg + Enter erzeugt die Vorschau, Entf oder Esc löscht die
Markierung.

## Anbieter

Bilder bearbeiten nur Anbieter mit der Aufgabe **Bild**. Text-Anbieter
ohne Aufgaben springen hier nicht ein. Vorlagen unter KI → Anbieter:

| Vorlage | Bild-API (`image_api`) | Masken |
|---|---|---|
| OpenAI (`gpt-image-1`) | `openai`: `POST …/images/edits` (multipart) | echte Maske |
| Google Gemini Image (`gemini-2.5-flash-image`) | `gemini`: native `generateContent` | Bereich wird dem Modell rot markiert gezeigt |
| OpenRouter (Bildmodelle) | `chat`: Chat mit `modalities: ["image","text"]` | wie Gemini |
| Eigener Server (LocalAI u. a.) | `openai` | echte Maske |

**Google Gemini braucht eine aktivierte Abrechnung.** Für Bildmodelle
gibt es kein Gratis-Kontingent. Ohne Abrechnung lehnt Google jede
Anfrage mit 429 ab, auch wenn derselbe Key für Text funktioniert.
Die Abrechnung wird in Google AI Studio für das Projekt des Keys
aktiviert. `gemini-2.5-flash-image` schaltet Google frühestens am
15. März 2027 ab; als Nachfolger nennt Google
`gemini-3.1-flash-lite-image` (Feld „Modell“ beim Anbieter, Stand
Dezember 2026, siehe
[Google-Preise](https://aistudio.google.com/docs/pricing)).

Mehrere Bild-Anbieter bilden eine Rückfallkette nach Priorität. Ein
Aufruf darf bis zu 170 Sekunden dauern.

## Ablauf und Qualität

1. Der Core liefert das Bild aufrecht (EXIF-Ausrichtung angewendet,
   Metadaten entfernt) als PNG. Die Arbeitsgröße ist höchstens
   4096 px; an den Anbieter gehen höchstens 1536 px.
2. **Mit Markierung** setzt das Bundle das Ergebnis in voller
   Arbeitsauflösung ins Original ein, mit weicher Kante. Außerhalb der
   Markierung bleibt jedes Pixel unverändert, auch wenn das Modell
   kleiner antwortet.
3. **Ohne Markierung** wird das Ergebnis bei gleichem Seitenverhältnis
   auf die Arbeitsgröße gebracht. Bei anderem Seitenverhältnis bleibt
   seine eigene Größe.
4. Vorschauen liegen in `ai_image_previews` (Migration `910007`). Sie
   gehören zu Benutzer und Asset und werden nach 2 Stunden gelöscht.

## Sicherheit

- **Lesen:** braucht das Ansehen-Recht auf das Asset (`ImageForEdit`).
- **Speichern:** braucht das Speichern-Recht des Benutzers
  (`SaveImageVersion`, nie mit Systemzugriff) und ein nicht gesperrtes
  Asset.
  - Der Core dekodiert das Bild und kodiert es im Format des Assets
    neu. Fremde Metadaten, angehängte Daten oder andere Dateitypen
    überleben nicht.
  - Grenzen: 40 MB, 8192 px pro Seite. Hooks und Studio-Events laufen
    wie bei jeder Bearbeitung.
- **Endpunkte:** Sie liegen hinter dem Plugin-Guard (Session, CSRF,
  Recht).
- **Vorschau-URL:** Das generierte Studio-Modul lädt sie nur aus dem
  Plugin-Pfad des Bundles. Die Vorschau wird mit `no-store`, `nosniff`
  und `default-src 'none'` ausgeliefert.
- **Masken:** nur PNG-Data-URLs bis 8 MB und 4096 px.
- **Bilder von Anbieter-URLs:** werden nur vom Host des Anbieters
  geladen.
- **Datenschutz:** Bei Cloud-Anbietern verlässt das Bild den Server.

## API

| Methode | Pfad | Zweck |
|---|---|---|
| POST | `/admin/plugins/ai/images/edit` | `{action:"generate", asset_id, prompt, preset, mask, token?}` → `{token, preview_url, width, height, message}` |
| POST | `/admin/plugins/ai/images/edit` | `{action:"apply", asset_id, token}` → neue Asset-Version |
| POST | `/admin/plugins/ai/images/edit` | `{action:"discard", asset_id, token}` |
| GET | `/admin/plugins/ai/images/preview/{token}` | Vorschau (nur der eigene Benutzer) |

Erweiterungspunkt im Core: `Integration.ImageTools` (Studio-Werkzeug)
und `bundle.ImageAssetHost` (Lesen und Speichern).

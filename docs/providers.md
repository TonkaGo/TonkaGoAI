# Provider-Konfiguration (TonkaGoAI)

Mehrere KI-Anbieter können parallel konfiguriert sein; jeder Aufgabe
wird über ein Routing der passende Anbieter zugeordnet.

## Aufgaben (Tasks)

`translate`, `generate`, `check`, `automate`, `rewrite`, `default`.
Ein Anbieter kann mehrere Aufgaben übernehmen; ohne Zuweisung gilt er
für alle Aufgaben (Fallback). Bei mehreren Kandidaten gewinnt die
höhere Priorität; deaktivierte Anbieter werden übersprungen.

## Anbieter-Typen

| Typ | API | Hinweise |
|---|---|---|
| `openai` | OpenAI-kompatibel (`/v1/chat/completions`) | Auch Gateways; Basis-URL anpassbar |
| `anthropic` | Anthropic Messages (`/v1/messages`) | `x-api-key`-Header |
| `ollama` | OpenAI-kompatibel | Kein API-Key nötig; lokal (z. B. Colibri auf Port 8000, Modell `qwen4-35b-a3b-colibri`) |

Jeder Anbieter hat: Name, Typ, Basis-URL, API-Key (nur serverseitig),
Modell, Aufgaben, Priorität, Aktiv-Flag.

## Speicherung & Sicherheit

- Die Konfiguration liegt in der bundle-eigenen Tabelle
  `ai_providers` (JSONB, Schlüssel `ai_providers`).
- **Verschlüsselung:** Mit gesetzter Env-Variable
  `TONKAGO_AI_SECRET_KEY` werden API-Keys AES-GCM-verschlüsselt
  gespeichert (`enc:v1:`-Präfix). Ohne Schlüssel bleibt Klartext —
  dann warnt das Bundle im Log. Laden akzeptiert beide Formen;
  Speichern aktualisiert auf verschlüsselt.
- Die Admin-API gibt Keys nie an den Client zurück (nur
  `has_api_key`); im Browser-Formular bleibt das Key-Feld leer, ein
  leerer Wert behält den gespeicherten Key.
- Verwaltung erfordert das Recht `ai.manage` (Plugin-Guard des Core).

## Limits

- **Timeouts:** Transport 45 s, harte Per-Call-Grenze 50 s — bei
  Überlastung (lokale Modelle) kommt eine klare Fehlermeldung statt
  hängender Requests.
- **Rate-Limit:** Pro Anbieter Token-Bucket
  (`TONKAGO_AI_RATE_PER_MINUTE`, Default 60/Min, `0` = aus).
- **Übersetzungs-Cache:** Exakte Übersetzungen werden in
  `ai_translation_cache` zwischengespeichert (SHA-256 über den Prompt).

## Verbindungstest

Die Anbieter-Seite hat pro Zeile einen **Test**-Button:
`POST /admin/plugins/ai/providers/test` sendet ein minimales
„Reply with exactly: OK" an den Anbieter und zeigt das Ergebnis.

# Provider-Konfiguration (TonkaGoAI)

Die KI-Schnittstelle ist offen für jedes Modell, das eine
OpenAI-kompatible Chat-API (`/chat/completions`) oder die Anthropic
Messages API spricht. Das sind praktisch alle kommerziellen Anbieter,
Gateways und lokalen Server. Mehrere Anbieter laufen parallel; jede
Aufgabe wird über Routing und Priorität zugeordnet.

## Aufgaben (Tasks) und Fallback-Kette

`translate`, `generate`, `check`, `automate`, `rewrite`, `default`
sowie `image` (Bildbearbeitung, siehe [images.md](images.md)).

`image` ist eine Ausnahme: Bilder bearbeiten nur Anbieter, denen die
Aufgabe ausdrücklich zugewiesen ist. Rückfall-Anbieter ohne Aufgaben
sind reine Text-Anbieter und springen hier nicht ein. Die Bild-API wählt
`extra.image_api`:
- `openai` für `…/images/edits`
- `gemini` für das native `generateContent`
- `chat` für einen Chat mit Bildausgabe (OpenRouter)

- Ein Anbieter kann mehrere Aufgaben übernehmen. Ohne Zuweisung
  springt er für alle Aufgaben ein (Rückfall).
- Für jeden KI-Aufruf bildet `Registry.Candidates(task)` eine Kette:
  zuerst die Anbieter, die der Aufgabe zugewiesen sind (nach
  Priorität), danach die Rückfall-Anbieter.
- Schlägt ein Aufruf fehl (Timeout, 5xx, falscher Key), wird
  automatisch der nächste Kandidat versucht. Erst wenn alle scheitern,
  gibt es einen Fehler mit allen Meldungen (getrennt durch ` | `).
- Deaktivierte Anbieter werden übersprungen.

## Schnittstellen (`kind`)

| Typ | API | Key |
|---|---|---|
| `openai` | OpenAI-kompatibel (`…/chat/completions`, `…/models`) | Pflicht bei api.openai.com. Mit eigener Base-URL optional, z. B. für Gateways oder lokale Server |
| `anthropic` | Anthropic Messages (`/v1/messages`), Header `x-api-key` und `anthropic-version` | Pflicht |
| `ollama` | OpenAI-kompatibel. Standard-URL `http://127.0.0.1:11434` | nie nötig |

**Endpunkt-Bildung** (`endpoint()`):

1. Ein expliziter Pfad (`chat_path`, `models_path`) gewinnt immer.
2. Endet die Base-URL schon auf die Operation (`…/chat/completions`),
   wird sie unverändert benutzt.
3. Endet sie auf ein Versions-Segment (`/v1`, `/v1beta`, `/v4`, auch
   `/api/v1` oder `/compatibility/v1`) oder auf `/openai`, wird nur
   `/chat/completions` angehängt.
4. Sonst wird `/v1/chat/completions` angehängt.
5. `query` wird als Query-String ergänzt (z. B. Azure `api-version`).

Antworten mit `<think>…</think>`-Blöcken (Reasoning-Modelle wie
DeepSeek R1 oder Qwen) werden vor der Weiterverarbeitung bereinigt.

## Vorlagen (Presets)

Im Dialog füllt **Vorlage** alle Felder vor
(`GET /admin/plugins/ai/providers/presets`):

OpenAI, Anthropic, Google Gemini (OpenAI-Endpunkt), Azure OpenAI
(`api-key`-Header und `api-version`), Mistral, Groq, OpenRouter,
DeepSeek, xAI Grok, Together, Fireworks, Perplexity, Cohere
(Compatibility-API), Hugging Face Router, Ollama, LM Studio, vLLM
bzw. colibri, sowie **Eigener Endpunkt** für alles andere.

Bei den meisten Vorlagen reichen Key und Modell. Mit **Modelle laden**
(`POST …/providers/models`) holt das Formular die Modell-Liste des
Anbieters (`/models`; liest `data[].id` oder `models[].name`) und bietet
sie zur Auswahl an.

## Erweiterte Optionen (`extra`)

| Schlüssel | Wirkung |
|---|---|
| `chat_path` | eigener Pfad für Completions |
| `models_path` | eigener Pfad für die Modell-Liste |
| `auth_header` | Header für den Key (Standard `Authorization`; Azure `api-key`) |
| `auth_prefix` | Präfix vor dem Key (Standard `Bearer `; `none` = ohne) |
| `query` | Query-Parameter, z. B. `api-version=2024-10-21` |
| `headers` | zusätzliche Header, eine Zeile `Name: Wert` pro Header (keine Geheimnisse, sie liegen unverschlüsselt; der Key-Header wird danach gesetzt und gewinnt) |
| `max_tokens_field` | `max_tokens` (Standard), `max_completion_tokens` (neuere OpenAI-Modelle) oder `none` |
| `temperature` | feste Temperatur (Zahl) oder `omit` für Modelle, die keine annehmen |
| `timeout_seconds` | Zeitlimit einer Antwort, 10 bis 900 Sekunden. Leer: 50 Sekunden, bei lokalen Modellen (`ollama`) 180, im Seitenbau mindestens 240 |
| `thinking` | Nachdenken von Reasoning-Modellen: `on` oder `off`. Leer: bei lokalen Modellen aus, weil es dort den grössten Teil der Zeit und der Tokens braucht |
| `anthropic_version` | Wert des `anthropic-version`-Headers (Standard `2023-06-01`) |
| `image_api` | Bild-API für die Aufgabe `image`: `openai` (Standard), `gemini`, `chat` |

Unbekannte Schlüssel lehnt die Validierung ab. Leere Werte werden
beim Speichern entfernt.

## Anbieter aus einer Projektdatei

Entwickler können Anbieter mit dem Projekt ausliefern, statt sie im Studio
anzulegen. Die Datei heißt `config/ai/providers.json` (anderer Pfad:
`TONKAGO_AI_PROVIDERS_FILE`). Der frühere Ort `config/ai-providers.json` gilt
weiter, solange es die neue Datei nicht gibt. Eine Vorlage zum Kopieren ist
[ai-providers.example.json](ai-providers.example.json).

```json
{
  "providers": [
    {
      "name": "Mistral (Projekt)",
      "preset": "mistral",
      "api_key_env": "MISTRAL_API_KEY",
      "tasks": ["translate", "rewrite"],
      "priority": 20
    }
  ]
}
```

| Feld | Bedeutung |
|---|---|
| `name` | eindeutiger Name (Pflicht) |
| `preset` | Vorlage, füllt alle leeren Felder: `openai`, `anthropic`, `gemini`, `azure`, `mistral`, `groq`, `openrouter`, `deepseek`, `xai`, `together`, `fireworks`, `perplexity`, `cohere`, `huggingface`, `ollama`, `lmstudio`, `vllm`, `openai-image`, `gemini-image`, `openrouter-image`, `local-image` |
| `kind`, `base_url`, `model` | wie im Dialog; `kind` ist ohne `preset` Pflicht |
| `api_key_env` | **Name** der Umgebungsvariable mit dem Key, z. B. in `.env` |
| `tasks`, `priority`, `disabled`, `extra` | wie im Dialog |

- **Keys stehen nie in der Datei.** Ein `api_key` wird abgelehnt, so landet
  kein Geheimnis im Git.
- Im Studio sind diese Anbieter mit „aus der Projektdatei“ markiert. Sie lassen
  sich testen, aber nicht ändern oder löschen.
- Bei gleichem Namen gewinnt die Datei gegenüber dem Studio.
- Ein fehlerhafter Eintrag schaltet nur sich selbst ab, der Grund steht in der
  Liste. Ist das JSON ungültig, wird die ganze Datei ignoriert und die
  Anbieter-Seite zeigt den Fehler.
- Änderungen an der Datei gelten ab dem nächsten KI-Aufruf. Neue
  Umgebungsvariablen brauchen einen Neustart.

## Speicherung & Sicherheit

- Die Konfiguration liegt in der bundle-eigenen Tabelle `ai_providers`
  (JSONB).
- **Verschlüsselung:** Ist `TONKAGO_AI_SECRET_KEY` gesetzt, werden
  API-Keys mit AES-GCM verschlüsselt (`enc:v1:`-Präfix). Ohne den
  Schlüssel bleiben sie im Klartext, und das Bundle warnt im Log.
- Die Admin-API gibt Keys nie an den Browser zurück, nur
  `has_api_key`.
  - Ein leeres Key-Feld behält den gespeicherten Key. Das gilt auch
    nach einer Umbenennung, weil der Dialog `previous_name` mitsendet.
  - Der gespeicherte Key gilt nur für die Adresse, für die er eingegeben
    wurde. Nach einer Änderung von Art, Basis-URL oder Pfad- und
    Query-Einstellungen muss er neu eingegeben werden, auch für den Test.
  - Mit `clear_api_key` wird der Key entfernt.
- Nach dem Speichern wird die Registry sofort neu geladen. Der nächste
  KI-Aufruf nutzt also schon die neue Konfiguration.
- Base-URLs müssen `http(s)` sein. Verwaltung erfordert das Recht
  `ai.manage` (Plugin-Guard des Core).

## Verbindungstest

`POST /admin/plugins/ai/providers/test` testet entweder einen
gespeicherten Anbieter (`{name}`) oder den **ungespeicherten**
Dialog-Zustand (`{provider: {...}}`). Dabei wird ein gespeicherter
Key ergänzt. Der Test sendet „Reply with exactly: OK“ und gibt
`{ok, message, answer}` zurück.

## Fehlermeldungen

Lehnt ein Anbieter ab, nennt die Meldung zuerst die Ursache und danach
die Antwort des Anbieters:

| Status | Bedeutung |
|---|---|
| 401 | API-Key fehlt oder ist ungültig |
| 402, 429 mit „quota“, „billing“ oder „credit“ | Kontingent aufgebraucht oder Modell nicht im Tarif: Abrechnung beim Anbieter prüfen |
| 429 sonst | zu viele Anfragen: kurz warten |
| 403 | Key darf Modell oder API nicht nutzen |
| 404 | Modellname oder Basis-URL falsch |
| 5xx | Störung beim Anbieter |

## Limits

- **Timeouts:** Transport 45 s, harte Grenze pro Aufruf 50 s. Einzelne
  Funktionen (z. B. der Theme-Assistent) dürfen für lange
  Generierungen eine längere Grenze setzen (`Request.Timeout`).
- **Rate-Limit:** Token-Bucket pro Anbieter
  (`TONKAGO_AI_RATE_PER_MINUTE`, Standard 60/Min, `0` = aus).
- **Übersetzungs-Cache:** Exakte Übersetzungen landen in
  `ai_translation_cache` (SHA-256 über den Prompt).

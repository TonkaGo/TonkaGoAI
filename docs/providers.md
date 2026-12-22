# Provider Configuration (TonkaGoAI)

Configure providers that implement the OpenAI-compatible `/chat/completions` endpoint or the Anthropic Messages API. Route each task to one or more providers and assign their priority.

## Task routing and fallback

Supported tasks are `translate`, `generate`, `check`, `automate`, `rewrite`, `default`, `image` and `describe`. Assign [image editing](images.md) and [image descriptions](assets.md) explicitly. `describe` needs a model that can read images. Providers without assigned tasks are fallback candidates for text only.

Set `extra.image_api` to one of these values.

- `openai` for `…/images/edits`
- `gemini` for the native `generateContent`
- `chat` for a chat with image output (OpenRouter)

- A provider can handle multiple tasks. Leave its task list empty to use it as a text fallback.
- For each AI call, `Registry.Candidates(task)` forms a chain: first the providers assigned to the task (by priority), then the fallback providers.
- If a call fails (timeout, 5xx, wrong key), the next candidate is automatically tried. Only if everyone fails, there is an error with all messages (separated by ` | `).
- Deactivated providers are skipped.

## Interfaces (`kind`)

| Type | API | Key |
|---|---|---|
| `openai` | OpenAI compatible (`…/chat/completions`, `…/models`) | Mandatory with api.openai.com. With own base URL optional, e.g. for gateways or local servers |
| `anthropic` | Anthropic Messages (`/v1/messages`), Header `x-api-key` and `anthropic-version` | Obligation |
| `ollama` | OpenAI compatible. Standard URL `http://127.0.0.1:11434` | Needless |

**Endpoint formation** (`endpoint()`):

1. An explicit path (`chat_path`, `models_path`) always wins.
2. If the base URL ends on operation (`…/chat/completions`), it will be used unchanged.
3. If it ends on a version segment (`/v1`, `/v1beta`, `/v4`, also `/api/v1` or `/compatibility/v1`) or on `/openai`, only `/chat/completions` is attached.
4. Otherwise, `/v1/chat/completions` will be attached.
5. `query` is supplemented as a query string (e.g. Azure `api-version`).

Responses with `<think>…</think>` blocks (reasoning models such as DeepSeek R1 or Qwen) are cleaned before further processing.

## Presets

In the dialog **template** fills all fields before (`GET /admin/plugins/ai/providers/presets`):

OpenAI, Anthropic, Google Gemini (OpenAI endpoint), Azure OpenAI (`api-key` header and `api-version`), Mistral, Groq, OpenRouter, DeepSeek, xAI Grok, Together, Fireworks, Perplexity, Cohere (Compatibility API), Hugging Face Router, Ollama, LM Studio, vLLM or colibri, as well as **Own endpoint** for everything else.

For most templates, the key and model are sufficient. **Loading models** (`POST …/providers/models`) gets the form the model list of the provider ()`/models`; reads `data[].id` or `models[].name`) and offers them to choose from.

## Extended options (`extra`)

| Keys | Effects |
|---|---|
| `chat_path` | Own path for Completions |
| `models_path` | own path for the model list |
| `auth_header` | Header for the key (standard `Authorization`; Azure `api-key`) |
| `auth_prefix` | Prefix before the key (standard `Bearer `; `none` = without) |
| `query` | Query parameters, e.g. `api-version=2024-10-21` |
| `headers` | Additional headers, one line `Name: Wert` per header (no secrets, they are unencrypted; the key header is then set and wins) |
| `max_tokens_field` | `max_tokens` (standard), `max_completion_tokens` (newer OpenAI models) or `none` |
| `temperature` | fixed temperature (number) or `omit` for models that do not assume |
| `timeout_seconds` | Time limit of a response, 10 to 900 seconds. Empty: 50 seconds, for local models (`ollama`) 180, in side construction at least 240 |
| `thinking` | Use `low` for low reasoning effort on compatible OpenAI models. Other options are `on` or `off`. Empty: off for local models, because it takes most of the time and the tokens there |
| `anthropic_version` | Value of the `anthropic-version` header (standard `2023-06-01`) |
| `image_api` | Image API for the `image` task: `openai` (standard), `gemini`, `chat` |

Unknown keys reject validation. Empty values are removed when they are stored.

## Provider from a project file

Developers can ship vendors with the project instead of creating it in the studio. The file is called `config/ai/providers.json` (other path: `TONKAGO_AI_PROVIDERS_FILE`). The former location `config/ai-providers.json` continues to apply as long as the new file does not exist. A template for copying is [ai-providers.example.json](ai-providers.example.json).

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

| Field | Description |
|---|---|
| `name` | Unique name (obligation) |
| `preset` | Template, fill all empty fields: `openai`, `anthropic`, `gemini`, `azure`, `mistral`, `groq`, `openrouter`, `deepseek`, `xai`, `together`, `fireworks`, `perplexity`, `cohere`, `huggingface`, `ollama`, `lmstudio`, `vllm`, `openai-image`, `gemini-image`, `openrouter-image`, `local-image` |
| `kind`, `base_url`, `model` | as in the dialogue; `kind` is mandatory without `preset` |
| `api_key_env` | **Name** of the environment variable with the key, for example in `.env` |
| `tasks`, `priority`, `disabled`, `extra` | As in Dialogue |

- **Keys are never in the file.** A `api_key` is rejected, so no secret lands in the git.
- In the studio, these providers are marked “from the project file” and can be tested but not changed or deleted.
- For the same name, the file wins against the studio.
- An incorrect entry only turns itself off, the reason is in the list. If the JSON is invalid, the whole file is ignored and the provider page shows the error.
- Changes to the file apply from the next AI call. New environment variables need a restart.

Profiles with an explicit https://api.openai.com/v1 URL and no API key stay out of task routing until a key is saved. Use separate profiles for text and image tasks.

## Storage & Security

- The configuration is in the bundle's own table `ai_providers` (JSONB).
- Set `TONKAGO_AI_SECRET_KEY` **before upgrading** if Studio stores API keys.
  Reuse the exact existing value on every instance. For a new installation,
  generate a random value once (for example with `openssl rand -hex 32`),
  put it in the deployment secret store and keep a separate protected backup.
  Never commit it or reuse the session secret.
- With the matching Core version (`bundle/secret`), startup and subsequent
  reads upgrade legacy plaintext `api_key` fields to AES-256-GCM envelopes
  (`enc:v1:`). Existing envelopes and unknown fields survive the upgrade.
  No external provider is contacted. The upgrade checks the entire row
  before writing and aborts if a concurrent update wins.
- Without a configured key, non-empty database credentials cannot be loaded
  or saved. Configurations with no stored credentials still work.
  If decryption fails, restore the original server secret and restart.
  Changing the variable alone does not rotate keys. Losing it requires
  recovery from backup or replacement of the provider credentials.
  An all-plaintext installation cannot verify the first server secret.
- Only the dedicated key field is encrypted. Keep secrets out of URLs,
  extra headers, query parameters and labels. External providers in the
  project file continue to use `api_key_env`. Older database backups may
  contain legacy plaintext and must remain restricted.
- The admin API never returns keys to the browser, only `has_api_key`.
  - Leaving the key blank retains it across renames via `previous_name`.
  - The stored key only applies to the address for which it is entered
    After a change of type, base URL or pathway and
    Query settings must be re-entered, also for the test.
  - With `clear_api_key`, the key is removed.
- After saving, the registry will be reloaded immediately, so the next AI call is already using the new configuration.
- Base URLs must be `http(s)`. Management requires the right `ai.manage` (core plugin guard).

## Connection test

`POST /admin/plugins/ai/providers/test` tests either a stored provider (`{name}`) or the **unstored** dialog state (`{provider: {...}}`), adding a stored key. The test sends “Reply with exactly: OK” and returns `{ok, message}` without echoing the raw provider response.

## Error messages

A failed call names its cause in the language of the user. The words of the
provider are not shown, because they can hold account details.

| Answer of the provider | Cause shown |
|---|---|
| 401, or 400 with an invalid key | The key is rejected |
| 402, 429 with "quota", "billing" or "credit", 400 or 403 with "credit balance" or "billing" | Credit or quota is used up |
| 429 otherwise | Too many requests, wait a moment |
| 403 | The key may not use the model or service |
| 404 | Model or base URL is unknown |
| 5xx | The provider is overloaded or disrupted |
| No answer in time | Try again or choose a faster model |
| No connection | Check the base URL and the network |

Other failures show the general note to check the provider settings.

## Limits

- **Timeouts:** Transport 45 s, hard limit per call 50 s. Individual functions (e.g. the Theme Assistant) may set a longer limit for long generations (`Request.Timeout`).
- **Rate limit:** Token bucket per provider (`TONKAGO_AI_RATE_PER_MINUTE`, standard 60/min, `0` = off).
- **Translation cache:** Exact translations end up in `ai_translation_cache` (SHA-256 via the prompt).

## Rotate the server key

This changes the server key protecting the `ai_providers` database row.
The API keys issued by providers stay the same. File-based providers using
`api_key_env` are unaffected. Only a deployment operator needs access to
the server secrets. Never enter either server key into Studio.

1. Verify that **AI → Providers** loads successfully. Back up the database and
   securely retain the original server key separately. Generate a fresh random
   key once (for example with `openssl rand -hex 32`) and store it securely.
2. Pause edits and stop all instances sharing this database. Configure one
   instance with the original value in `TONKAGO_AI_PREVIOUS_SECRET_KEY` and
   the new value in `TONKAGO_AI_SECRET_KEY`. Recreate that instance so the
   process receives both values.
3. Startup loads the provider configuration. When the active key cannot open
   it, the bundle retries the entire original row using the previous key.
   It verifies every replacement before a single conditional database update.
   A successful rotation logs `AI provider credentials rotated`. No update
   is needed for an empty configuration or an already rotated row.
4. Open **AI → Providers** and check the expected providers and key indicators.
   Remove `TONKAGO_AI_PREVIOUS_SECRET_KEY`, recreate the instance with the
   new key alone and verify the list again. Start all remaining instances
   with only the same new key. Remove the temporary value from deployment
   configuration. Retain the old key separately for backups that need it.

A missing active key, failed authentication, invalid data or a rejected
update prevents the rotation from writing any credentials. Provider reads
can retry the operation while both variables are present. If a restart or
connection fails during the update, keep both secrets available and check
which configuration is active before changing anything. The server health
endpoint alone does not verify access to AI credentials. After a successful
rotation, switching back requires another rotation with the roles reversed.

## Outbound connections

Provider API calls and tests follow redirects only within the configured
origin, including its effective port. Configure the final base URL directly.
An explicitly configured local provider can still serve requests and images
at that origin. Use HTTPS for remote providers.

For image URLs returned by a provider, a related public CDN is also supported
on HTTPS port 443. Each hop must stay within the same registrable domain,
including private suffix boundaries. Public downloads check the resolved IP
before connecting and never receive provider authentication headers. Base64
images require no additional HTTP request.

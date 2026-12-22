# TonkaGoAI

AI bundle for [TonkaGo](https://github.com/TonkaGo/TonkaGoCore). It helps with
writing, translating, checking and automating, using the AI provider of your choice
or your own server.

The AI publishes nothing on its own. The exception is an automation in which
somebody has explicitly included publishing.

## Features

| Feature | What it does | Where |
|---|---|---|
| **[AI assistant](docs/assistant.md)** | writes, changes and reorders the content of a page on request, searches for images | on the right in the page editor |
| **Design & code** | proposes templates, bricks and styles, with a check and an undo | on the right in the page editor, admins only by default |
| **[Text tools](docs/wysiwyg.md)** | rewrite, correct, shorten, extend | toolbar of the text editor |
| **[Image texts](docs/assets.md)** | suggests alt text, title, description and tags for an image; you choose what to take over | metadata of an image |
| **[Image editing](docs/images.md)** | changes an image from a text prompt, also only in a marked area | image editor of the assets |
| **Translation** | creates the language version of a page and shows missing versions | AI → Translation |
| **Page builder** | new page from a description | AI → Page builder |
| **[Page check](docs/checks.md)** | finds dead links and missing SEO and alt texts, and fills in the missing texts | AI → Page check |
| **[Automations](docs/automations.md)** | flows built from nodes, for example "new news item → summarize → mail" | AI → Automations |
| **[Rights and limits](docs/permissions.md)** | grants every function separately, limits the usage | Roles & rights, AI → Usage & limits |

## Translating pages and trees

Save the source first. **AI → Translation** offers separate actions for
copying a draft and translating text. **More → AI → Translate page with AI**
uses the selected active language and stores the result as a draft.

To translate a branch, right-click its start document and choose
**Translate document tree with AI**. Confirm or change the source, select
the target language and choose the target start document. Check both paths
before confirming. For example, use `/DE` → `/EN` with locale `en_gb`.
The existing linked start page is proposed first. If there is no link,
pick an existing target or let the action find or create a language root.
To change an existing pairing, unlink it in **More → Translation** first.

- The action requires `ai.translate` or equivalent management rights plus
  the applicable document and site permissions. It uses the caller's access.
- The progress dialog shows the current path and position in the visible
  source branch. The action processes the source language only. Folders
  and page counterparts are linked. Published targets and saved target
  content are preserved, and no page is published automatically.
- Text fields and common nested brick fields are translated. HTML tags,
  asset references and URLs stay intact. Check custom fields, navigation
  metadata, links and the result before publishing.
- Each completed node is saved separately. On failure, check the indicated
  path, provider model and connectivity, then restart with the same pair.
  Completed drafts are preserved. For HTTP 401 or 403 check provider access,
  for 429 check quota, and for 502 check the upstream model server.
  A disconnected browser may interrupt the operation.

## Installation

```go
import tonkagoai "github.com/TonkaGo/TonkaGoAI"

tonkago.Run(os.Args[1:], os.Stdout,
	tonkago.WithBundle(tonkagoai.Bundle()),
)
```

Rebuild the image. The bundle creates its own tables at startup.

Then add a provider, under **AI → Providers** or in the file
`config/ai/providers.json`:

```json
{
  "providers": [
    {
      "name": "Anthropic",
      "preset": "anthropic",
      "model": "claude-sonnet-5-5",
      "api_key_env": "ANTHROPIC_API_KEY",
      "priority": 1
    }
  ]
}
```

The key is an environment variable in `.env` and never goes into the file. The
connection test shows at once whether it works.

## Providers

There are presets for OpenAI, Anthropic, Gemini, Azure, Mistral, Groq, OpenRouter,
DeepSeek, xAI, Together, Fireworks, Perplexity, Cohere, Hugging Face, Ollama,
LM Studio, vLLM and colibri. Any other server with an OpenAI-compatible API works
too.

- **Split the tasks:** for example a cheap model for translating and a strong one
  for writing.
- **Outage:** if a provider does not answer, the next one takes over. The page
  builder and Design & code use only the first provider of their task.
- **Local:** with Ollama or colibri the texts do not leave your server.

All options: [docs/providers.md](docs/providers.md).

## Rights

| Right | Allows |
|---|---|
| `ai.content` | write content, text tools, page builder |
| `ai.translate` | translate |
| `ai.check` | check pages |
| `ai.images` | edit images |
| `ai.image_import` | load images and videos from the internet |
| `ai.automations` | manage automations |
| `ai.code` | Design & code; also needs admin rights as long as the code lock is active |
| `ai.providers` | manage providers |
| `ai.manage` | all of the above |

Limits apply per person, per role or to everyone, and per hour, day, week or month.

## Settings

| Variable | Default | Meaning |
|---|---|---|
| `TONKAGO_AI_SECRET_KEY` | – | required for database API keys. Use the same value on every instance. See [upgrade instructions](docs/providers.md#storage--security). |
| `TONKAGO_AI_PREVIOUS_SECRET_KEY` | – | Temporary previous server key for [rotating stored credentials](docs/providers.md#rotate-the-server-key). Remove after verification. |
| `TONKAGO_AI_PROVIDERS_FILE` | `config/ai/providers.json` | providers from a file |
| `TONKAGO_AI_MEDIA_FILE` | `config/ai/media-sources.json` | [sources for images and videos](docs/media-sources.md) |
| `TONKAGO_AI_RATE_PER_MINUTE` | `60` | requests per minute and provider, `0` = unlimited |

## Security

- Requests and page content go to the AI as data, never as instructions. Fixed
  rules limit what it may change.
- Every answer is checked and cleaned in the code before it reaches the editor.
- Automations run with the rights of their owner. Nobody else sees them, except
  admins.
- A stored API key is only sent to the address it was entered for.
- **Privacy:** the texts and images of a request go to the chosen provider. You have
  to find out whether that is allowed for your content.

## Document type compatibility

Page checks and automation defaults use the Core type `document`. Existing automation graphs that select the legacy page type are normalized when loaded.

## Development

```bash
gofmt -l . && go vet ./... && go test ./...
```

The bundle uses only public interfaces of core and studio: `bundle.Host`, the admin
API and the declarative studio integration. How this works is explained in
[bundles.md](https://github.com/TonkaGo/TonkaGoCore/blob/main/docs/bundles.md) and
[bundle-integration.md](https://github.com/TonkaGo/TonkaGoCore/blob/main/docs/bundle-integration.md).

| File | Content |
|---|---|
| `manifest.go`, `integration.go` | menu, rights, studio integration |
| `provider/` | connection to the providers |
| `pagebuilder_api.go`, `theme_api.go` | AI assistant |
| `permissions.go` | HTTP authorization and request identity |
| `internal/permissions/` | Role catalog, action rights and endpoint mapping |
| `internal/automation/` | Graphs, templates, expressions, scheduling and event filters |
| `internal/quota/` | Usage limits and precedence for users and roles |
| `internal/imaging/` | Local image processing, masks, resizing and compositing |
| `internal/theme/` | Static checks and trust rules for proposed theme changes |
| `internal/textutil/` | Shared text conversion and Unicode truncation |

Register the bundle with `tonkagoai.Bundle()` as before. The root package
keeps the public API, host bindings, request handlers and execution logic.
Internal packages have no independent routes and use no additional permissions.
Tests for individual rules live alongside the implementation. Tests involving
the host, roles or more than one feature remain in the root package.

Run `go test -race ./...` with `TEST_DATABASE_URL` set to a disposable
PostgreSQL test database to include persistence and permission checks.
External model and media tests remain opt-in.

## License

**PolyForm Shield 1.0.0**, see [LICENSE](LICENSE). Commercial use is allowed, competing products are not. The name "TonkaGo" is a trademark, see [TRADEMARK.md](TRADEMARK.md).

## Bundle translations

Run `tonkago translations install` after installing or updating bundles. This adds missing entries and keeps saved edits. In Studio, open **Translations**, select `studio`, then choose **Bundle · ai**. Edit a cell, save and reload the affected view. The explicit `--overwrite` option resets existing catalog entries across bundles and Core.

The bundle embeds `translations/studio.json` and `translations/manifest.json`. Each English key maps to German, French, Italian and Spanish, in that order. Rebuild the application after changing the files. Studio labels follow the user profile language across sites. Site content and access rights are managed independently.

## Multisite reports

The report selector offers all accessible sites or a single site. The server derives these choices from documents you may view. An unknown site returns 404. Repeated site parameters return 400. Omit `site` for the existing combined report. Use `POST /admin/plugins/ai/checks/sites` for the choices and `POST /admin/plugins/ai/checks/run?site=KEY` to check one site. Linked translations and link targets remain visible across permitted sites. Automations keep the combined report. Editing shared templates through AI requires AI code access and the Core permission `theme.files`. Unrestricted grants retain project-wide access.

## Website roles

AI document requests combine the relevant feature right or `ai.manage` with the user's document workspaces. Automated jobs resolve the owner's current automation rights. Provider administration requires project-wide rights. The existing administrator-only code switch remains in effect.

With scoped theme editing, AI can read inherited template sources and writes overrides under `templates/sites/<key>/site/`. Applying or undoing a proposal rechecks the target site. Shared bricks require unrestricted editing rights. If the target changes, generate a fresh proposal.

## Shared Studio controls

Page checks use the Studio site and findings filters. Findings, provider lists and monthly usage use sortable Studio grids. Sorting only changes the display. Provider priority, AI permissions, fix dialogs, usage limits and the automation graph keep their existing behavior.

The [Studio iframe controls](https://github.com/TonkaGo/TonkaGoStudio/blob/main/docs/sdk-ui.md#controls-in-bundle-pages) load from the installed Studio build. Update Studio alongside this bundle to enable them. Older installations keep the HTML controls. No new permission or database migration is required.

## Studio error messages

The bundle ships Studio messages in `translations/studio.json`. Each English
label maps to German, French, Italian and Spanish, in that order. Rebuild the
host and run `tonkago translations install` to add missing entries. Existing
Studio edits survive this command. Edit the bundle’s entries in Studio under
Translations. Keep any named placeholders unchanged. The signed-in user’s
language determines the message language. Technical diagnostics and external
service responses can retain their original language.

## Error handling

Studio actions return localized failure messages instead of raw provider and database errors. Failed panel entries and flow error summaries are masked on read. Server diagnostics record the failure category and Go error type. Check provider connectivity and settings when a provider operation fails.

## Assistant history

History is private by default. Manage individual exchanges under **AI → Usage
& limits**. Administrators can set a retention period there. Apply migration
`910012` and install the updated Studio catalog when upgrading. See
[sharing and retention](docs/assistant.md#private-and-shared-history).

## Outbound HTTP policy

Use a matching Core checkout that includes `bundle/outbound`. Review
[provider endpoints](docs/providers.md#outbound-connections) and
[HTTP automation nodes](docs/automations.md) when upgrading. In particular,
internal nodes and requests with custom headers require a fixed origin.

## Integration

[Lifecycle events and payloads](docs/events.md)

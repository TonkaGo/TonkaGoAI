# TonkaGoAI planning history

This file records the original plan. The [feature list](README.md#features) tracks the current implementation, including the provider UI, text tools, page checks and automations.

## Rules for avoiding repeated failed attempts

On 2026-12-12, the TonkaGoAI session went into an endless loop: Turn 15 = 3008 tool calls, Turn 17 = 624 calls (535 different `wsl bash -c "grep/sed ..."` commands for signature verification in the TonkaGo core), with no visible progress. Causes: (1) searching for signatures individually via Shell-`grep` instead of one-time per grep/view tool, (2) empty hits (`grep` Exit 1) were reworded endlessly instead of abandoning the search, (3) huge collection order (all 7 points + test + commit + PC standby) without stopping, (4) at Turn 12 additional `powershell`/`read_powershell`/`stop_powershell` in the circle because commands did not terminate.

Rules:

1. **2 Try Rule:** Run the same command at a maximum of 2x. Change method or report briefly on the second failure – never reword the same command further.
2. **No shell-grep chains:** Search core signatures with the grep/view tool (UNC path) `\\wsl.localhost\Ubuntu\var\www\tonkago\...`, not per `wsl bash -c "grep ... | grep -v ..."`One search for each question, note the result.
3. **No repetitions:** Don’t read the same file twice with the same `view_range`; search large files instead of reading pages by page.
4. **Hanging commands:** PowerShell command >30 s without output → once `stop_powershell`, then another way. max. 3×`read_powershell` per command, then cancel.
5. **Small slices:** Exactly one TODO point per work order, then report the result and wait for approval.
6. **PC Standby:** Only run if explicitly requested in this order AND all tests green AND committed.

## Already implemented ✅

### Provider system
- [x] Provider registry with task-based routing (`provider/provider.go`)
- [x] HTTP client for OpenAI-compatible and Anthropic APIs (`provider/client.go`)
- [x] Local models supported (Colibri/Ollama via OpenAI-compatible API)
- [x] Unit tests for registry and client
- [x] Live test with Colibri (COLIBRI_LIVE=1 gated)

### Bundle scaffold
- [x] Manifesto with navigation, routes, permissions
- [x] Admin handlers with basic routes
- [x] Studio module (TypeScript)
- [x] Admin Templates (HTML)
- [x] GitHub repo created (private): https://github.com/TonkaGo/TonkaGoAI

## Original feature plan 🚧

### Provider configuration UI
- [x] Admin page for configuring providers
- [x] Task assignment per provider (translate, generate, check, automate, rewrite)
- [x] Priorities and deactivation
- [x] Securely store API keys (environment or encrypted DB)
- [x] Connection test per provider
- [x] Open interface: presets for 18 providers, advanced options (paths, auth header, query, header, max_completion_tokens, temperature)
- [x] Load model list from provider, test the unstored dialog, key remains with empty field / renaming
- [x] Fallback chain: automatically next provider in case of error
- [ ] Log consumption/costs per provider and task (tokens from `usage`)
- [ ] Streaming Answers for Long Generations
- [ ] Embeddings providers (semantic search/RAG via content)

### Auto-translation from pages
- [x] Use document translation API (already available in the core)
- [x] Batch translation: whole side tree (z.B. DE → EN)
- [x] Create Parallel Page Tree with Translated Content
- [x] Translate text, WYSIWYG and common nested brick fields via /actions/translate-page and /actions/translate-tree
- [x] Show translation status (translated/untranslated/outdated) — /translate/status + table on the translation page

### 3. text generation
- [x] Generate text from keywords
- [x] Generate page content (title, description, body)
- [x] Generate Brick content (headline, text) — type brick in generate_api
- [x] Create Template Proposals with AI — Generation type `template` (JSON Structure Proposal, Consultative only)

### WYSIWYG extension
- [x] Toolbar buttons in the rich text editor via integration WysiwygActions
- [x] Actions: correct, rewrite, shorten, extend (/actions/rewrite|correct|shorten|expand)
- [x] Text generation from prompt in the editor — WYSIWYG action `generate` (/actions/generate)
- [x] Integration via tonkago.Integration (declarative, no studio intervention)

### Automation (n8n-Style)
- [x] Trigger: schedule, new object (class), page published, manual (worker polling)
- [x] Workflow engine: Trigger → step chain (ai_text, site_check, mail, translate_object)
- [x] Example: new object trigger + mail step
- [x] Example: New page → translate automatically — Trigger `document_published` + Step `translate_page`
- [x] Visual workflow editor: n8n-like canvas in the bundle (/automations)
- [x] v2: Node graph with branches, error paths, loops, switches, variables, expressions with filters
- [x] v2: element events over core hooks (create/save/publish/unpublish/delete/move/rename, field guard), webhook, schedule daily/weekly
- [x] v2: Create, modify, publish, delete objects/pages; AI nodes (text, summarize, classify, extract, translate); HTTP nodes with SSRF protection
- [x] v2: Editor with drag & drop, zoom, quick search, undo/redo, variable selection, test run, run protocol, templates, AI design, export/import
- [ ] Release node (Human-in-the-loop: run pauses until confirmed in the studio)
- [ ] Long waiting times (hours/days) with continuation from the DB
- [ ] Asset node (old text via AI) – needs `Host.UpdateAsset` in the core
- [ ] Flow versions with comparison/restore
- [ ] Rate limit per flow, sub-flows (one flow calls another)

### Website error checking
- [x] Find dead internal links (/_tonkago/document/..., link documents)
- [x] Recognize Broken Images — Image Editables with Missing/Deleted Asset
- [x] Report SEO problems (seo_title/seo_description missing, empty editables)
- [x] Accessibility checks — missing alt text on image editables, multiple H1
- [ ] Lighthouse integration — optional/open

### 7. Navigation integration
- [x] Separate menu entries for AI functions
- [x] Editor actions in the document/object editor via integration (EditorActions)
- [x] Context menu entries in document/asset/object trees (via SDK registerContextMenu)

## Technical debts 🔧

- [x] Config persistence: Store provider configs in DB or file
- [x] Secret management: API keys AES-GCM encrypted (`TONKAGO_AI_SECRET_KEY`, `enc:v1:`)
- [x] Rate Limiting: Pro-Provider Token-Bucket (`TONKAGO_AI_RATE_PER_MINUTE`)
- [x] Error handling: Clear timeout/error messages, 45s/50s limits
- [x] Caching: Translations in `ai_translation_cache` (SHA-256)
- [ ] Queue: Cross-country tasks in background queue (worker polling available for automations)

## Docu 📚

- [x] README.md Extended with Feature Descriptions
- [x] docs/providers.md: Explain the provider configuration
- [x] docs/automations.md: Document workflow engine
- [x] docs/wysiwyg.md: Explain editor integration

## Core/Studio integration 🔗

The following core features are used (already available):
- [x] Document translation API (`/documents/{id}/translate`)
- [x] Brick rendering (for template generation)
- [x] Editable system (for text editing)
- [x] Object Store (for shop orders, etc.)
- [x] Email delivery (for notifications)
- [x] Studio SDK: WYSIWYG toolbar via integration WysiwygActions (implemented)
- [x] Workflow engine completely in the bundle (own table ai_flows + Worker), no core intervention

## Notes 🙂

- Provider system is already task-based: `translate`, `generate`, `check`, `automate`, `rewrite`, `default`
- Colibri runs locally on port 8000 with OpenAI-compatible API
- Bundle follows the pattern of TonkaGoShop and TonkaGoNewsletter
- All AI functions should run via the bundle, not change Core/Studio directly
- For new core interfaces: first ask, then implement

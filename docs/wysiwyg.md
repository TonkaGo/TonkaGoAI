# WYSIWYG extension (bundle integration)

The AI actions in the rich text editor are fully deployed via the declarative integration of the Core (`tonkago.Integration`) — the bundle does not change Core or Studio.

## Actions

| Button | Endpoint | Effects |
|---|---|---|
| Rewriting | `POST /admin/plugins/ai/actions/rewrite` | Same sense, better form |
| Corrections | `POST /admin/plugins/ai/actions/correct` | Spelling/grammar |
| Abbreviations | `POST /admin/plugins/ai/actions/shorten` | Significantly shorter, core statements remain |
| Extension | `POST /admin/plugins/ai/actions/expand` | Meaningful complement |
| Generate text | `POST /admin/plugins/ai/actions/generate` | New text from prompt (marking = instruction) |

## Contract

- The studio editor sends `POST {text, selection, field}` to the endpoint. `selection` (tag) takes precedence over the field text.
- The answer is `{text: "<replaced HTML>"}` — the core sanitizes the return on the server side (allowlist), scripts/`javascript:` URLs are removed, but the bundle never has to deliver scripts.
- All calls run same-origin with session cookie and `X-CSRF-Token` (from `/auth/me`) behind the plugin guard (`ai.manage`).
- Without a configured provider, the endpoint responds with a clear error message as a toast instead of hanging (timeouts 45/50 s).

## Registration

The buttons declare `Integration()` in `integration.go` (`WysiwygActions`). The host generates the Studio module (`/admin/plugins/ai/integration-module.js`) from it and integrates the actions into the shared rich text bar of the document and object editor. The same declaration also provides the tree context menus (“Translate/Check page/object with AI”) and the editor actions in the footbars — everything remains in the bundle.

## 2026.12.2-beta

- The messages of the automations use the popup of the Studio, like all other messages.

## 2026.12.1

- Selects, search fields and dialogs use the components of the Studio.
- **Automations**: search and **New Flow** use the full width of the list, like the other lists. The toolbar stays on one line and is no longer covered by the panel beside it. Without an open flow the canvas uses the room of the empty panel.
- The buttons of a long dialog stay in view.

## 2026.12.0

First stable version, together with Core and Studio 2026.12.0, which it needs.

- [Versions](https://github.com/TonkaGo/TonkaGoCore/blob/main/docs/versions.md) now name the year and the month of a release. In `go.mod` this version is `v1.202612.0`.

## v1.0.0-rc.2

- Built and tested with Core v1.0.0-rc.9 and Studio v1.0.0-rc.2.
- The manifest declares the lowest core and studio version the bundle needs (`min_core`, `min_studio`); the core warns when the installed version is older.

## v1.0.0-rc.1

Release candidate for 1.0, built and tested with Core v1.0.0-rc.1. No changes to the behaviour since the previous version.

## v0.3.0-beta.1

Built and tested with Core v0.3.0-beta.1. Core, Skeleton and all bundles share this version number. No changes to the behaviour since the previous version.

## v0.2.0-beta.1

Uses the published TonkaGoCore Go module without local path replacements.
Update Core and installed bundles together and test with `GOWORK=off`.

## v0.2.0-beta.2

Added [lifecycle events](docs/events.md).

## v0.2.0-beta.3

Requires TonkaGoCore v0.2.0-beta.5.

- **Changed behaviour:** after an AI step, every action that publishes, sends or calls an external address needs the approval `allow_ai` in its node. Existing flows without it stop at that step with a clear message. This also applies to flows started by such a change. See [automations](docs/automations.md). Requires migration `910012`.
- `mail.send` checks the owner's view and publish rights and the right to use the selected SMTP profile.
- Webhooks accept 60 calls per minute for each flow. Unknown tokens are limited for each client.
- Translating an object names the source and target language.
- Prompts mark website and visitor content as data, not as instructions.
- Texts in the code are English. Pages, node catalog, flow templates, run messages and check results appear in the language of the user (English, German, French, Italian, Spanish). Existing flows keep their names; new flows from a template use English node IDs.
- Run errors shown in Studio do not contain internal details.

## v0.2.0-beta.4

- Long answers (theme proposals and their security check) use the provider fallback chain like all other AI calls.
- Applying or undoing a theme proposal takes all files back when one of them fails. Requires TonkaGoCore v0.2.0-beta.7.
- Theme files in the API have the change codes `new`, `changed` and `deleted` (before: German words). Older Studio versions show every change as changed.
- Corrected the French, Italian and Spanish texts of the AI pages and removed 31 unused texts.

## v0.2.0-beta.5

Requires TonkaGoCore v0.2.0-beta.19.

- **Changed behaviour:** translating an object (Studio action and `object.translate`) fills only the empty languages of its translated text fields. Before, it replaced the source text and also values such as article numbers. A variant gets translations only for its own texts.
- Translating and changing an object starts from its saved draft. Before, it started from the published state and could bring back older values.
- The text check of an object reads the saved draft with inherited texts.

## v0.2.0-beta.6

Requires TonkaGoCore v0.2.0-beta.21.

- Suggestions for the alt text, title, description and tags of an image. Nothing is saved without a choice. Assign the new task **Describe images** to a provider whose model can read images. See [image texts](docs/assets.md).

## v0.2.0-beta.7

- Image suggestions no longer fail when a suggested text contains quotation marks. The provider answers with plain lines instead of JSON.

## v0.2.0-beta.8

- Failed AI calls name the cause in the language of the user: key rejected, credit used up, too many requests, no rights, unknown model, overloaded, no answer in time or not reachable. The words of the provider stay hidden.

## v0.2.0-beta.9

- The button on the translation page now reads "Load status" in English.

## v0.2.0-beta.10

The pages use the slim tab bar of the Studio editors. Tab names appear on hover, and every tab has its own link. Needs the Studio of Skeleton v0.2.0-beta.30 or later.

## v0.2.0-beta.11

Flows and Nodes in Automations use the same tabs as the rest of Studio.

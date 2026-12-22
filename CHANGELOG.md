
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

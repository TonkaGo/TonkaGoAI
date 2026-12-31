# Automations (n8n-style node editor)

Automations are directed graphs from nodes:

- exactly **a trigger**,
- any logic, data, AI and output nodes;
- Connections between the outputs (ports) of the nodes.

Everything lives in the bundle: tables `ai_flows` (column `graph`), `ai_flow_runs`, `ai_flow_events`, `ai_flow_watch` (migrations `910005`, `910009`, `910012`). Events come via the Core event bus (`tonkago.EventSubscriber`, subscription `ai.automations`, see Core `docs/events.md`): permanently, in order, repeated in case of errors.

## Editor

`/admin/plugins/ai/automations` uses the full window width and consists of these areas:

- **On the left:** Tabs **Flows** with list, search, status point and active switch. Tab **Building blocks** A building block can be placed on the surface. **Drawing** or click; a click attaches it to the selected node.
- **Middle:** Workspace with these functions:
  - Draw area = move, mouse wheel = scroll, Ctrl + mouse wheel =
    Zoom.
  - Drag knot (locks on 20 px).
  - Dragging from the output = connecting. letting go of open surface
    the **quick search** and connects the new node directly.
    Double-click on the area also opens the quick search.
  - Click on connections = select or delete.
  - Zoom bar with “Show everything” and full screen.
- **Right:** Inspector for the selected node:
  - Name, note and parameters.
  - **variable selection** (`{ }`) with all values of the upstream
    Nodes.
  - JSON check, webhook URL with copying and renewing.
  - “Continue with errors” and “Deactivated”.
  - The output of the node in the selected run.
- **Below:** runs, the last 100 runs. Each run shows step, status, message, duration and output. A selected run colors the paths traversed on the surface.
- **Toolbar:** Name, Active, Unstored Notice, **AI Design**, **Testing**, **Save** and a menu (Automatically Arrange, Duplicate, Export/Import as JSON, Delete).

**Drafts:** Save at any time, even without triggers or with missing mandatory fields. An incomplete flow is stored as a paused draft, the display indicates what is still missing. Activation and execution are only possible when it is complete. If the flow was active, the editor asks if it should be saved as a paused draft. Protection rules (locked areas, known node types, no loops) also apply to drafts.

**New Flow** offers templates and “Describe with AI”. In the AI design, you describe in words what should happen. The AI builds a graph from the catalog. It is checked, webhook tokens are recreated, and it ends up unstored in the editor.

**Testing** executes the current (even unstored) graph immediately. Depending on the trigger, the test asks for test data:

- Element event: an element ID. The element is loaded and played through as an event with the action `test`.
- Webhook and manual: JSON-Payload.

### Keyboard

| Button | Effects |
|---|---|
| Removal/Return key | Delete node or connection |
| Ctrl + D | Duplicate nodes |
| Ctrl + Z / Ctrl + Y | Repeat/repeat |
| Ctrl + S | Storage |
| Ctrl + Enter | Testing |
| Tabs | Quick search (new node at selected) |
| F | Everything shows |
| + / − | Zoom |

## Triggers

| Nodes | When | Expiry dates |
|---|---|---|
| `trigger.manual` | Button / Test | `trigger.payload` |
| `trigger.schedule` | `interval` (every n minutes), `daily` (time), `weekly` (days of the week 1 = Mo ... 7 = So + time), optionally with time zone | `trigger.scheduled_at` |
| `trigger.element` | Object, page or asset: `create`, `save`, `publish`, `unpublish`, `delete`, `move`, `rename` Filter: class, path prefix, “only when fields change” (`watch_fields`) | `trigger.event.{kind,action,id,path}`, `trigger.object`/`document`/`asset`, `trigger.changed` |
| `trigger.event` (‘Event’) | Samples from the event bus, comma separated: `form.submitted`, `custom.order.*`, `mail.failed`, `page.not_found`, `search.no_results`, `job.failed`, `document.publish` … (`security.*` Never. Optional `allow_chain` | `trigger.event.{name,data,kind,id,path}`, for element events `trigger.object`/`document`/`asset` |
| `trigger.webhook` | `POST /b/ai/webhook/{token}` (public, token ≥ 32 characters) | `trigger.payload` (JSON), `trigger.body` (raw text) |

sequence of element events:

1. The bus subscription only writes an event to the queue `ai_flow_events` when an active flow is waiting for it: in the case of element events on `kind:action`, otherwise on the name pattern of an event trigger. Duplicate deliveries ignore the queue (`bus_id`).
2. The worker (every 5 seconds, immediately for new events) fetches the events with `FOR UPDATE SKIP LOCKED`.
3. He checks the filters and starts the appropriate flows.

`watch_fields` stores a fingerprint of these fields per element, and a flow only runs if one of the values has really changed, such as “Price changed → Slack message”.

## Node catalogue

Each action node has the output `main` and a red `error` output.

**Logic**

| Nodes | Effects | Outputs |
|---|---|---|
| `logic.if` | Comparison `left` *Operator* `right` | `true`, `false` |
| `logic.filter` | Break off the branch if the condition does not apply | `main` |
| `logic.switch` | Compares `value` with up to 4 cases | `case1`…`case4`, `default` |
| `logic.set` | Set variables (`name = value`, one per row) → `vars.name` | `main` |
| `logic.for_each` | List run through (max. 200), `item`/`index` in branch | `each`, `done` |
| `logic.wait` | Waiting time (max. 30 s) | `main` |
| `logic.stop` | Run with status `ok` or `error` and exit message | – |

Operators: `equals`, `not_equals`, `contains`, `not_contains`, `starts_with`, `ends_with`, `gt`, `gte`, `lt`, `lte`, `empty`, `not_empty`, `regex`, `is_true` (optionally ignore large/small).

**Data (via `bundle.Host`, with the rights of the flow)**

| Nodes | Effects |
|---|---|
| `object.get` / `object.list` | Load object, search objects (class, search text, status, folder, “created in the last n minutes”, max. 100) → `items`, `total`, `first` |
| `object.create` | Create an object (class, key, folder ID or folder path, fields as JSON, optionally publish) |
| `object.update` / `object.set_field` | Write fields (combine or replace them) or set exactly one field |
| `object.publish` / `object.delete` | Publish/withdraw, into the trash |
| `document.get` / `document.list` | Load page with editables, search pages (type, path, language, status, search text, “changed in the last n minutes”) |
| `document.create` / `document.update` | Create page or set content (Editables-JSON), SEO title and navigation name, optionally publish |
| `document.publish` / `document.delete` | Publish/withdraw, into the trash |
| `folder.ensure` | Create object folder path if it is missing → `id` |

**KI (provider task selectable, standard `automate`)**

| Nodes | Result |
|---|---|
| `ai.text` | Free prompt with optional role → `text` |
| `ai.summarize` | short, medium, long or meta description (≤ 155 characters) → `text` |
| `ai.classify` | Exactly one of the categories → `category` (ideal in front of a switch) |
| `ai.extract` | Structured fields from free text → `data` (JSON) |
| `ai.translate` | Text in target language → `text` |
| `object.translate` | Fill the empty languages of the translated text fields from the default language and save a draft. Existing texts stay |
| `document.translate` | Translate text-editables, save them as a draft to the landing page (without landing page only output) |
| `ai.site_check` | Website examination → Findings |

**Expenditure***

| Nodes | Effects |
|---|---|
| `mail.send` | Email document of the CMS to recipients, template data as JSON. The flow owner needs the send rights described under Security. |
| `http.request` | GET/POST/PUT/PATCH/DELETE to external APIs (Slack, Teams, CRM ...), Header, Body → `status`, `body`, `json` |
| `util.log` | Message to the running log |

## Expressions

In each parameter: `{{ path | filter }}`.

- **Paths:**
  - `trigger.…` is the trigger data.
  - `nodes.<node-id>.…` is the output of an earlier node.
  - `vars.…` are the values from `logic.set`.
  - `item`/`index` are available in loops.
  - `flow.id`/`flow.name` describes the flow.
  - `now.iso`, `now.date`, `now.time`, `now.year`, `now.month`,
    `now.day`, `now.weekday`, `now.unix` and `now.de` provide the
    Current time.
- **Filters:** `upper`, `lower`, `trim`, `text` (remove HTML), `slug`, `json`, `length`, `first`, `last`, `join:", "`, `truncate:120`, `default:"–"`, `urlencode`, `number`.
- If a parameter consists of exactly one expression, the raw value is passed (list, object, number). `for_each` necessary.
- In JSON parameters (`*_json`, HTTP-`body`) texts are escaped JSON safely, so values used cannot break the JSON.
- In `recipients` If the value contains commas or line breaks, a wildcard gives exactly one receiver. `join`: `{{ vars.recipients | join:", " }}`.
- In `headers`, an inserted value remains in its row.

## Execution, errors and logs

- **Error path:** If a node throws an error, this order applies:
  1. If the `error` output is connected, the flow continues there (`nodes.<id>.error` contains the message).
  2. Otherwise, if “Continue with error” is active, it continues over `main`.
  3. Otherwise, the run ends with mistakes.
- Deactivated nodes are skipped and the flow continues via their first output (`main`, at If/Then `true`).
- **Limits per run:** 500 nodes running, 200 loop elements, 5 minutes running time. Per flow: 60 nodes, 150 connections, no cycles.
- **Limit for data:** An expression gives a maximum of 1 MiB, all stored values of a run together a maximum of 32 MiB. Above that, the node ends with an error.
- **Run history.** `ai_flow_runs` stores the mode (`manual`, `schedule`, `event` or `webhook`), status, message, trigger data and individual steps. Tests set `trigger.test = true`. Step output is truncated to 8 KB. The last 100 runs are retained per flow.
- **Webhook response.** The response contains `{flow, run_id, status, message, response}`. A node can set `vars.response`. Failed runs return HTTP 422.

## Security

The last user to save a flow becomes its owner. Only the owner and administrators can view, run, change or delete it. Other users receive 404, even if they have `ai.manage`.

- Scheduled, event and webhook runs resolve the owner's current permissions through `Host.UserAccess`. Disabled owners and owners without automation access cannot start background runs.
- Tests and **Run now** use the permissions of the person clicking the button.
- Element events require read access to that element. Events without an element, such as `form.submitted`, require `events.view` or administrator access.
- `mail.send` requires view and publish rights on the email document and
  access to the SMTP profile of its website (`smtp.send.<profile>`). The
  website's profile is always used.
- Studio endpoints require an authenticated session and the applicable AI permission. Write requests also require CSRF validation. See [permissions](permissions.md).

### Approval after AI steps

Page texts, form entries and webhook bodies can contain instructions that
influence a language model. Once a model was asked in a run, these steps
stop with an error unless **Run after AI steps without approval**
(`allow_ai`) is enabled in the step:

- publishing, withdrawing or deleting an object or page
- creating an object or page as published
- changing the SEO title or navigation name, which are live immediately
- `mail.send` and `http.request`

Saving drafts, setting object fields and creating unpublished elements
work without it. An expression cannot enable the switch and an AI
generated flow never contains it. `ai.site_check` does not ask a model.
Enable it only where a wrong answer does no harm, for example a mail to a
fixed internal address. The rule also applies to a flow that starts because
another flow changed an element after an AI step. An edit by a person in
between starts without this mark.

**Upgrade:** Existing flows with such a step after an AI step stop there
until their owner enables the switch.

A flow cannot trigger itself. Changes from another flow only trigger a run when explicitly enabled. Chains stop at depth three. Validation rejects operations on users, roles, permissions, credentials, settings and plugins.

HTTP nodes support HTTP and HTTPS with an allowlist of methods, a 20-second
timeout, at most five requests in a redirect chain and a 256 KiB response
limit. Public calls check the resolved IP immediately before connecting.
An incoming webhook does not itself grant access to private services.

- Only an administrator may enable internal destinations. Set `allow_private`
  explicitly on the HTTP node. Expressions cannot enable that permission.
- For internal calls and calls with custom headers, configure a fixed origin
  (scheme, hostname and port). Expressions may fill the path and query, as
  in `https://service.example/orders/{{trigger.id}}`. Review existing nodes
  that construct the entire URL dynamically before upgrading.
- Internal calls, custom headers and non-GET methods require redirects to
  stay on the original origin. Configure the final service address directly.
  Anonymous public GET redirects may change host but cannot downgrade HTTPS.
  Put credentials in dedicated headers, never in the URL.
- The flow still runs under its owner's current permissions. Changes to
  permissions apply independently of these network restrictions.

Webhooks accept POST requests up to 256 KB. Each flow accepts 60 calls per minute and server instance. Unknown tokens count towards the form rate limit of the client address (`TONKAGO_FORM_RATE_*`). Both answer with HTTP 429 and `Retry-After`. Each flow has a unique token of at least 32 characters. The service compares tokens in constant time and assigns a new token when copying a flow.

## Templates

| Submission | Expiry |
|---|---|
| Empty | Manual triggers only |
| SEO titles when published | Page Published → AI Title → Set SEO Titles |
| AI Summary for New Objects | Object created → summarize → Set field |
| Weekly website check | Monday 07:00 → Examination → E-mail for findings |
| Webhook → Creating an object | Webhook → AI extracts fields → Create an object → Answer |
| Price guardians | Field `price` changed → Chat webhook |
| Classify requests | new object → AI category → switches → field / notification |
| Daily summary | daily → new objects of the last 24 h → AI-Digest → Email |

## Compatibility

Flows from the first version (trigger + step list) are automatically converted to graphs when loaded:

- `manual` → `trigger.manual`
- `schedule` → `trigger.schedule`
- `new_object` → `trigger.element` (`create`)
- `document_published` → `trigger.element` (`publish`)

Steps become a chain, and the next time you save them, they're in a new format.

## API (behind the plugin guard)

| Methodology | Path | Purpose |
|---|---|---|
| GET | `…/automations/catalog` | Nodes, classes, languages, templates, webhook base |
| GET | `…/automations/list` | Flows with status |
| GET | `…/automations/{id}` | A flow |
| GET | `…/automations/{id}/runs` | Final runs |
| POST | `…/automations/save` | Create/change; incomplete = paused draft with `issue`, `422` at `enabled: true` |
| POST | `…/automations/run` | Testing unstored graphs |
| POST | `…/automations/{id}/run` | execute stored flow (`payload` or `element`) |
| POST | `…/automations/{id}/enable` · `/delete` · `/duplicate` | Administration |
| POST | `…/automations/ai-draft` | Draft AI from Description |
| POST | `/b/ai/webhook/{token}` | Public Webhook Triggers |

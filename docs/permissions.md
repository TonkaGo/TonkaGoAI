# AI Rights, Consumption and Limits

## Rights (Roles & Rights → Group “AI”)

Each AI function has its own right.

- **Individual persons:** Create a role with the desired AI rights and assign it to the person.
- **Access to the AI menu:** Already a single AI right opens it. Each person sees only the areas, buttons and panels of their rights; the Studio module is generated per user.
- **Second check:** `internal/permissions/policy.go` maps each endpoint to its required permission. The handler in `permissions.go` checks the current caller and applies the code lock. An unmapped endpoint requires `ai.manage`.

| Legal basis | Permitted |
|---|---|
| `ai.manage` | All AI functions (includes other rights) |
| `ai.providers` | Set up and test vendors, models and API keys |
| `ai.translate` | Translating pages, objects and text |
| `ai.content` | Rewrite, shorten, expand and generate text; fill pages with content Suggest texts and tags for images. |
| `ai.check` | Checking pages, pages and objects |
| `ai.automations` | Create, edit and start automation. Flows run with the rights of their owner; if he loses the right, stop them. |
| `ai.images` | AI tool in the image editor. Storage also requires the storage right to the asset |
| `ai.image_import` | Search for or upload external images in the page assistant and create them as assets with copyright. |
| `ai.code` | Create layout, page templates, theme CSS/JS and Bricks. `theme.files` |

**Code or content only:** If you only have `ai.content`, you can edit content but never change files. Code writes the AI only with `ai.code`.

### Code lock

Under AI → Consumption & Limits, the code lock is active by default. Then `ai.code` only works together with admin rights, even at `ai.manage`.

Even when the lock is turned off, two things are reserved for admins because they run code in the browser of visitors:

- accept JavaScript files (download them to anyone with `ai.code`),
- new expenditure with `html` in templates and bricks.

## Consumption

Every vendor call of a user that can cost something is stored in `ai_usage`, with function, vendor, model, tokens and images. Flows count as automations of their owner.

- **Tokens:** They come from the provider’s answer (OpenAI `usage`, Anthropic `usage`). If he does not supply them, the bundle estimates about 4 characters per token.
- **Retention:** Entries are deleted after 400 days.
- **Own consumption:** The AI → Consumption & Limits page shows everyone their consumption for this hour, today, this week and this month, with the limits that apply to them.
- **Admins** also see the monthly consumption of all users, broken down by function.

## Limits

Only admins set limits. A line consists of:

- **Applies to:** All, one role or one person.
- **Function:** all AI functions or one of them (translation, content, testing, automation, images, code, vendor testing).
- **period:** per hour, day, week (from Monday) or month, according to calendar in server time.
- **Maximum values:** Requests, tokens, images. 0 means unlimited.

Which limit applies is decided per function and period:

1. A limit of the person replaces the role limits.
2. Role limits replace the limit for everyone.
3. For multiple roles, the most generous value applies.
4. A line with a loud 0 cancels out the limit for that person or role.

Admins are exempt.

Before each call to the provider, the meter checks all applicable limits and reserves the expected consumption, so simultaneous calls cannot exceed a limit together, after which the real consumption is entered (`provider.Meter`, a value in the request context).

- The call is omitted, and no substitute provider intervenes.
- The message specifies the limit and the time from which it goes again: “AI limit reached: 50,000 tokens per day (translate).
- Image limits apply only to image calls.

A database error during the check lets the call through and is logged. Limits limit costs and should not block the editorial team.

## API

| Methodology | Path | Purpose |
|---|---|---|
| GET | `/admin/plugins/ai/usage/api` | Own consumption and own limits. admins in addition: all users, roles, limits, code lock |
| PUT | `/admin/plugins/ai/usage/limits` | `{limits:[{scope, subject_id, feature, period, max_requests, max_tokens, max_images}]}` replaces all limits (admins only, maximum 500 lines) |
| PUT | `/admin/plugins/ai/usage/settings` | Admin only. Set exactly one of `code_admin_only` (boolean) or `history_days` (0–3650). |
| GET | `/admin/plugins/ai/usage/history` | Own eligible exchanges, newest first. Pass `before` from the previous `next` cursor. |
| PUT | `/admin/plugins/ai/usage/history` | `{"id":123,"shared":true}` shares one owned exchange. Use `false` to revoke. Requires CSRF, mode and document access. |

Migration `910008`: Tables `ai_usage`, `ai_limits` and `ai_settings`.

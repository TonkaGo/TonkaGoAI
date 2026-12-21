# AI assistant in the page editor

The page editor has **one** section **AI assistant** on the right, with two modes (switch at the top;
both panels carry `Group: "ai-assistant"`). Whoever has the right for only one mode sees it without the
switch.

| Mode | Right | Endpoint | Result |
|---|---|---|---|
| **Content** | `ai.content` | `/actions/build-page` | blocks in the areas (unsaved in the editor) |
| **Design & code** | `ai.code` (default: admins only), plus `theme.files` | `/actions/theme-dev` | checked file proposal |

## Content mode

The mode uses `Integration.DocumentPanels` and `pagebuilder_api.go`. Enter a request and choose an area
(or all). The AI works with the content that is in the editor at that moment, including unsaved changes,
and goes through the areas one by one.

**No version per request:** the result is an unsaved change in the editor (private draft of the user,
`bundle.DocumentDraftHost`). A version is created only with "Save draft" or "Save & Publish". "Undo last
request" restores the state before it.

Several requests develop the content further:

- The AI sees the current content of the area and changes single fields, adds blocks or reorders them.
- Blocks it does not mention stay. Only what it explicitly lists under `remove` is deleted, and only if
  the request contains a word such as delete, replace or shorten. "Delete everything" empties only the
  chosen areas of this page.
- The answer says what has changed, for example "2 neu, 1 geändert" (2 new, 1 changed).

**External images and videos** (right `ai.image_import`, plus the rights to upload and create assets), for
example "Add a gallery with three images of a coffee roastery" or "Use this image: https://…":

- **Search:** through the sources in `config/ai/media-sources.json`, see [media-sources.md](media-sources.md).
  The addresses are there as well; without the file there is no search. With Openverse and Wikimedia
  Commons only images with the license CC0, public domain, CC BY or CC BY-SA count. Only the search words
  leave the server.
- **Videos:** for blocks with a video field, as soon as a source for videos is set up. At most 2 per request
  and area, 60 seconds, full HD and 100 MB. They are stored under `/external-videos`.
- **Address in the request:** the direct image address, or a file page of Wikimedia Commons if Commons is
  one of the sources. The AI cannot load addresses of its own. With Commons, creator and license are added
  automatically; with other addresses the copyright says "Rechte ungeprüft" (rights not checked), and the
  history points it out.
- **Asset:** the image is created under `/external-images`, with alt text, copyright and source. It passes
  the same checks as an upload and is also re-encoded. SVG is excluded. TonkaGo does not include a virus
  scanner.
- **Image credit:** goes into the field `copyright`, `credit` or `caption` of the block. If the block has
  none of them (for example a gallery), the answer gives the text that must appear on the page.
- **Limits:** 6 images per request and area, 30 MB, 8192 px; internal network addresses are blocked.

Before publishing, the editor checks whether a picture fits and whether the people or brands shown allow
its use.

### Private and shared history

Each new question and answer is private, including after you share a previous
exchange. Migration `910011` also makes existing entries private. Even an
administrator cannot browse another person's private history in Studio.
The author still needs the current document, site and mode permissions.

1. Open **AI → Usage & limits → My assistant history → Show history**.
2. Expand an entry and review the full question and answer. Each area of a
   multi-area request can have a separate entry.
3. Choose **Share exchange** to make that entry visible in the document panel
   to other users with the necessary site, document and AI permissions.
   This includes the author's display name. Sharing does not grant permission
   to apply a theme proposal.
4. Choose **Stop sharing** to remove it from future history loads. Reopen the
   panel to refresh. Already loaded messages, copies and provider requests
   cannot be recalled. Visible history may be sent as context for later AI requests.

Studio displays the latest 100 visible entries per document and mode. The
bundle keeps up to 500 entries per author, document and mode. In **Usage &
limits**, administrators can set **Assistant history retention** for the entire
installation. Zero (default) disables age-based deletion. A value of 1 to 3650
days immediately hides expired entries. An hourly job (`ai:history-cleanup`)
permanently deletes them from `ai_panel_log`. This does not delete documents,
assets, usage totals, theme proposals, backups or provider records.

Security:

- The AI creates **content only** (texts in brick fields of the types input, text, textarea, wysiwyg and
  select, plus the imported images and videos). No files, no template, no code, no access to core, studio,
  settings or users. Relations, links and existing assets are still chosen by the editor.
- **Fixed system prompt** with security rules (`pageBuilderSystemPrompt`). The request of the user is data
  between `<auftrag>` tags and cannot change the rules.
- **Check in the code** (the actual protection): only areas of the page, only the block types allowed there
  and declared fields, length limits, at most 12 new blocks per request and area. Values with script, style,
  iframe, event attributes, `javascript:` or template syntax are dropped, plain text fields contain no HTML.
  After that the host sanitizes once more on saving.
- The result stays **unsaved** in the editor. Saving and publishing is up to the editor.

## Design & code mode

`theme_api.go`. The AI proposes files; only **Apply** writes them, **Undo** restores the previous state.
Allowed paths (allowlist in the code, everything else is dropped):

| Path | Handling |
|---|---|
| `templates/site/layout.html`, `templates/site/documents/*.html`, `templates/site/assets/*.{css,js}`, `bricks/<key>/{brick.json,render.html,*.css,*.js}` | written through `bundle.ProjectFilesHost`, templates and bricks reload |
| `controllers/<name>.go` | **download only**: Go code has to be built into the binary |
| `frontend/<site>/…/*.{scss,css,js,ts}` | **download only**: takes effect after the frontend build |

Everything else (core, studio, configuration, `..`, tests, deleting download files) is refused.

Every proposal goes through a static check and an AI review. If one of them finds something, or if the
review is not possible, the proposal is blocked: it cannot be applied and offers no download. The static
check (`theme_api.go`, `theme_check.go`) reads the files the way the template engine and the browser do,
with decoded attributes and CSS escapes:

- **HTML:** no scripts, frames or event attributes, no resources from other servers. Links (`<a href>`) may
  lead to other sites. `layout.html` must keep `.Doc.LayoutStyles`, `.Doc.LayoutScripts` and the block
  `content`.
- **JavaScript and TypeScript:** no network, no browser storage, no dynamic code.
- **CSS:** no `@import` and no external addresses.
- **Go:** no forbidden imports such as `os`, `os/exec`, `net/http`, `syscall`, `unsafe`, `reflect`, and no
  `//go:linkname`, `//go:embed` or `//go:generate`.
- **JavaScript files and new `html` output** are reserved for administrators, see
  [permissions.md](permissions.md#code-lock). This is checked again on applying.

## Example requests

| Request | Effect |
|---|---|
| "Write an introduction about our coffee roastery, two paragraphs." | new text block |
| "Shorten the second paragraph by half." | changes only this text |
| "Put the quote before the gallery." | reorders blocks |
| "Add a gallery with three images of a coffee roastery." | searches for free images and creates them as assets |
| "Delete the gallery." | removes the block |

One request per concern gives better results than a long one with many wishes.

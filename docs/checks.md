# Page check

Under AI → Page check the bundle checks all documents that the user may
view. Right: `ai.check`. The page itself is in German; the German labels are
quoted here with their meaning in brackets.

## Findings

| Code | Severity | Can be filled in |
|---|---|---|
| `seo_title_missing` | warning | yes: SEO title (at most 70 characters) |
| `seo_description_missing` | hint | yes: SEO description (at most 160 characters) |
| `image_alt_missing` | hint | yes: alt text of the image editable (at most 250 characters) |
| `empty_editable` | warning | yes: text of the editable (at most 5000 characters) |
| `translation_missing` | hint | no; only if several languages are active |
| `dead_link_target`, `dead_internal_link`, `broken_image` | error | no |
| `unpublished`, `multiple_h1` | hint | no |

How to use it:

- **Open:** a click on the page or on "Öffnen" (open) opens it as a tab in
  the studio (iframe bridge `open`). Outside the studio the link leads to
  `/admin/documents/<id>`.
- **Filter:** all findings, only those that can be filled in, only errors,
  or errors and warnings.

## Filling in all languages

"Ergänzen" (fill in) shows the field for every linked language version of
the page (translation group). Versions without this editable are locked.

- **Fill in yourself**, or use **Mit KI vorschlagen** (suggest with AI).
  This also needs `ai.content` and counts as usage of "content".
  - The AI writes for each language from the content of the page; for the
    alt text it also gets the file name and the path of the image.
  - Suggestions only go into the fields. They are saved with "Speichern"
    (save).
- **SEO title and SEO description** are saved directly in the document
  settings, exactly as in the studio settings. On published pages they apply
  at once; this needs the publish right.
  - Only this one field changes (`bundle.DocumentSettingsHost`).
- **Alt text and text** are saved as a draft. Publish in the page editor.
- **Rights:** every change goes through the core host with the rights of the
  user. Values for documents outside the translation group are refused.

## API

All calls are POST. Except for `run`, the body is
`{document_id, fix, field}`. `fix` is `seo_title`, `seo_description`,
`image_alt` or `text`; `field` names the editable.

| Path | Purpose |
|---|---|
| `/admin/plugins/ai/checks/run` | report `{scanned, findings:[{path, severity, code, message, document_id, language, fix, field}]}` |
| `/admin/plugins/ai/checks/versions` | language versions with the current value, `max_length`, `can_suggest` |
| `/admin/plugins/ai/checks/suggest` | AI suggestions `{suggestions: {document_id: text}}`; saves nothing |
| `/admin/plugins/ai/checks/apply` | save `values:[{document_id, value}]` |

## Multisite reports

The report selector offers all accessible sites or a single site. The server derives these choices from documents you may view. An unknown site returns 404. Repeated site parameters return 400. Omit `site` for the existing combined report. Use `POST /admin/plugins/ai/checks/sites` for the choices and `POST /admin/plugins/ai/checks/run?site=KEY` to check one site. Linked translations and link targets remain visible across permitted sites. Automations keep the combined report. Editing shared templates through AI requires AI code access and the Core permission `theme.files`. Unrestricted grants retain project-wide access.

## Website roles

AI document requests combine the relevant feature right or `ai.manage` with the user's document workspaces. Automated jobs resolve the owner's current automation rights. Provider administration requires project-wide rights. The existing administrator-only code switch remains in effect.

With scoped theme editing, AI can read inherited template sources and writes overrides under `templates/sites/<key>/site/`. Applying or undoing a proposal rechecks the target site. Shared bricks require unrestricted editing rights. If the target changes, generate a fresh proposal.

## Large reports

Page checks, the site picker, language-version lookup and translation status use `bundle.EachDocument` with the caller's access. The site picker retains only unique site keys. The check still keeps visible link targets and language groups available across permitted sites, and reads editables for the selected documents. Paginated automation nodes continue to use `ListDocuments` for exact totals.

## Working content and compatibility

The page check reads up to 100 documents at a time, after selecting the requested site. Folders and links with a target require no editable reads. Visible cross-site link targets remain available for validation. Saved draft fields take precedence over the entire published set. The report preserves document order and the existing checks and fixes.

If the host lacks the optional batch interface or a batch read fails, the check falls back to the individual reads for that group. Missing entries in a successful batch are skipped. Cancelling a check stops further reads. Applying a correction still uses the normal individual write and permission checks.

## Image reference checks

The check groups up to 100 distinct asset IDs per request and reuses results only within the current report. The caller's document access and site selection determine which references enter the check. Asset folder permissions determine readability. Only confirmed missing records trigger `broken_image`. A missing alternative text is evaluated separately for each placement, even when several pages reference the same image.

If the host lacks `bundle.AssetCheckHost` or a batch fails, the checker falls back to individual lookups for that group. Cancellation stops further reads. Suggested alternative text still uses the existing authorized metadata lookup. The check does not download image data or verify storage integrity.

# AI image editing (image editor in the studio)

Images can be edited with text prompts directly in the image editor of the
studio (Assets → Edit). The tool is in the same toolbar as rotating and
flipping; it has no tab of its own.

## How to use it

1. Click **AI** in the toolbar. The prompt bar appears above the image.
   - Rotating, flipping, cropping and resizing are locked while AI editing is
     open.
   - Save or reset open geometric changes first.
2. **Describe** what should change, or choose one of the **quick actions**:
   - Improve quality
   - Remove marked area
   - Replace background
   - Blur background
3. Optional: **mark the area** with the brush directly on the image (eraser,
   brush size, "Clear marking").
   - Without a marking the whole image is edited.
   - With a marking only this area changes.
   - "Remove marked area" needs a marking.
4. **Generate preview.** The result appears in the same canvas.
   - Keeping "Before" pressed shows the original.
   - A further prompt continues from the preview.
5. **Apply as new version** saves the result.
   - The original stays in the version history and can be restored there.
   - **Discard** deletes the preview.

Keyboard: Ctrl + Enter generates the preview, Del or Esc clears the marking.

## Providers

Only providers with the task **image** edit images. Text providers without
tasks do not step in here. Presets under AI → Providers:

| Preset | Image API (`image_api`) | Masks |
|---|---|---|
| OpenAI (`gpt-image-1`) | `openai`: `POST …/images/edits` (multipart) | real mask |
| Google Gemini Image (`gemini-2.5-flash-image`) | `gemini`: native `generateContent` | the area is shown to the model marked in red |
| OpenRouter (image models) | `chat`: chat with `modalities: ["image","text"]` | like Gemini |
| Own server (LocalAI and others) | `openai` | real mask |

**Google Gemini needs an active billing account.** There is no free quota
for image models. Without billing Google refuses every request with 429,
even if the same key works for text. Billing is activated in Google AI
Studio for the project of the key. Google shuts down
`gemini-2.5-flash-image` on 15 March 2027 at the earliest; the successor
Google names is `gemini-3.1-flash-lite-image` (field "Modell" (model) of the
provider, as of December 2026, see
[Google pricing](https://aistudio.google.com/docs/pricing)).

Several image providers form a fallback chain by priority. A call may take
up to 170 seconds, all attempts of one request together up to 180 seconds.

## Process and quality

1. The core delivers the image upright (EXIF orientation applied, metadata
   removed) as PNG. The working size is at most 4096 px; at most 1536 px go
   to the provider.
2. **With a marking** the bundle inserts the result into the original at the
   full working resolution, with a soft edge. Outside the marking every pixel
   stays unchanged, even if the model answers with a smaller image.
3. **Without a marking** the result is scaled to the working size if the
   aspect ratio is the same. With another aspect ratio it keeps its own size.
4. Previews are stored in `ai_image_previews` (migration `910007`). They
   belong to a user and an asset. After 2 hours they can no longer be applied,
   and the next edit deletes them.

## Security

- **Reading** needs the view right on the asset (`ImageForEdit`).
- **Saving** needs the save right of the user (`SaveImageVersion`, never with
  system access) and an asset that is not locked.
  - The core decodes the image and re-encodes it in the format of the asset.
    Foreign metadata, appended data or other file types do not survive.
  - Limits: 40 MB, 8192 px per side. Hooks and studio events run as with
    every edit.
- **Endpoints** are behind the plugin guard (session, CSRF, right).
- **Preview URL:** the generated studio module loads it only from the plugin
  path of the bundle. The preview is delivered with `no-store`, `nosniff` and
  `default-src 'none'`.
- **Masks:** only PNG data URLs up to 8 MB and 4096 px.
- **Images from provider URLs** are loaded only from the host of the provider.
- **Privacy:** with cloud providers the image leaves the server.

## API

| Method | Path | Purpose |
|---|---|---|
| POST | `/admin/plugins/ai/images/edit` | `{action:"generate", asset_id, prompt, preset, mask, token?}` → `{token, preview_url, width, height, message}` |
| POST | `/admin/plugins/ai/images/edit` | `{action:"apply", asset_id, token}` → new asset version |
| POST | `/admin/plugins/ai/images/edit` | `{action:"discard", asset_id, token}` |
| GET | `/admin/plugins/ai/images/preview/{token}` | preview (only for the same user) |

Extension points in the core: `Integration.ImageTools` (studio tool) and
`bundle.ImageAssetHost` (reading and saving).

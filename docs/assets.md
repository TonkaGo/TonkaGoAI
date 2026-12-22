# Texts and tags for images

**Suggest texts with AI** in the metadata of an image (Assets → Metadata) suggests
an alt text, a title and a description in every active language, and fitting tags.

1. Open the image and its metadata, then choose **Suggest texts with AI**.
2. Check the suggestions. Texts for empty fields are selected, texts that would
   replace an existing one are not.
3. **Apply** writes the selected texts into the form and assigns the selected tags.
   **Save** stores the texts.

- The AI never saves anything and creates no tags. It chooses only from the tags
  that the user can see. At the moment only administrators can list tags.
- It is told not to name people or guess personal characteristics. Check
  descriptions of people carefully all the same.

## Setup

Assign the task **Describe images** to a provider under AI → Providers. Its model
must be able to read images. A provider without this task never receives a picture.
OpenAI-compatible servers, Ollama and Anthropic are supported.

## Privacy and rights

- The provider receives a JPEG of at most 1024 pixels, without the embedded
  metadata, and the names of the tags. The file name is not sent.
- The user needs `ai.content` and the view right on the file. Saving needs the save
  right as usual.
- Usage counts as “Write content”. If the provider reports no tokens, an image
  counts as 1600 tokens.

Endpoint: `POST /admin/plugins/ai/assets/describe` with `{asset_id, tags: [{id, name}]}`.
The answer is `{texts: {<language>: {alt, title, description}}, tags: [id]}`.

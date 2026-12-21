# Sources for images and videos

The Page Wizard searches for images and videos in free libraries, which ones are with an address in `config/ai/media-sources.json` (other path: `TONKAGO_AI_MEDIA_FILE`). Without this file, there is no search, only images whose address is in the job. A template for copying is [media-sources.example.json](media-sources.example.json).

```json
{
  "sources": [
    { "name": "Pexels", "kind": "pexels", "url": "https://api.pexels.com/v1", "api_key_env": "PEXELS_API_KEY", "types": ["image", "video"] },
    { "name": "Wikimedia Commons", "kind": "commons", "url": "https://commons.wikimedia.org/w/api.php" }
  ]
}
```

| Field | Description |
|---|---|
| `name` | Unique name (obligation) appears in messages |
| `kind` | Format of responses: `pexels`, `pixabay`, `openverse`, `commons` or `json` for any other API (mandatory) |
| `url` | Address of API (mandatory), only `https` |
| `api_key_env` | **Name** of the environment variable with the key, for example in `.env` |
| `types` | `image`, `video`; without specifying everything the source offers |
| `disabled` | `true` turns off the source |

| Source | Pictures | Videos | Key | Border |
|---|---|---|---|---|
| [Pexels](https://www.pexels.com/api/) | Yes | Yes | Free of charge | 200 requests per hour, 20 000 per month |
| [Pixabay](https://pixabay.com/api/docs/) | Yes, until 1280 px | Yes | Free of charge | 100 requests per minute |
| [Openverse](https://openverse.org) | Yes | No | None | Few searches per day |
| [Wikimedia Commons](https://commons.wikimedia.org) | Yes | No | None | No fixed daily limit |

- **Order:** The sources are asked from top to bottom. If one finds nothing, it is disturbed or at the limit, the next one comes.
- **Limit reached:** The source pauses for as long as it requires (without specifying an hour); if no other helps, the answer indicates the waiting time.
- **Same search:** The result remains in memory for 6 hours, with Pixabay 24 as required by the rules there.
- **Keys are never in the file.** A `api_key` is rejected. The key only goes to the `url` of the entry and does not follow any forwarding.
- **Incorrect entry:** It only turns itself off, the reason is in the log and in the answer if the search does not deliver anything. If the JSON is invalid, no source applies, and the answer mentions the error.
- **Changes** to the file apply from the next job. New environment variables need a newly created container (`docker compose up -d`).

## Other sources (`json`)

Any API that responds to a GET request with JSON can be connected without code:

```json
{
  "name": "Beispiel",
  "kind": "json",
  "url": "https://api.example.com/search?q={query}&limit=20",
  "api_key_env": "EXAMPLE_API_KEY",
  "auth_header": "Authorization",
  "auth_prefix": "Bearer ",
  "types": ["image"],
  "license": "Beispiel-Lizenz",
  "results": "data.items",
  "fields": {
    "url": "files.0.link",
    "title": "description",
    "creator": "user.name",
    "page": "link",
    "width": "width",
    "height": "height"
  }
}
```

| Field | Description |
|---|---|
| `url` | Address with `{query}` for the search words If the key is in the address, insert `{key}` there |
| `auth_header`, `auth_prefix` | Header for the key; without indication `Authorization` without prefix |
| `types` | Create two entries for images and videos. |
| `license` | Name of the license under which all hits are (obligation). |
| `results` | Path to the list of hits; empty if the answer itself is the list |
| `fields.url` | Path to image or video file in a hit (mandatory) |
| Other `fields` | `title`, `creator`, `page`, `width`, `height` and for videos `duration` in seconds |

Paths separate the levels with a point, numbers count lists from 0.Whether the source allows storage and planned use, check who enters them.

## Rights

The creator, source and page are in the copyright of the asset, and the proof comes into the block. With Pexels and Pixabay it is not obligatory under the license, but both ask for it. The terms of use of the providers check who creates the key.

## Not supported

- **Unsplash:** API rules require images to be loaded directly from Unsplash.Copies stored as assets are not allowed.
- **Splitshire** and other sites without API.

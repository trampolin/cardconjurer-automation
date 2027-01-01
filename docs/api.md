# HTTP API (web UI contract)

Contract between the Go server (`pkg/api`, `go run . serve`) and the Angular app in
`frontend/`. Both sides implement exactly this. Changes to the API change this file
in the same change.

## Decisions (user, 2026-12-31)

| Topic | Decision |
|---|---|
| Start | `serve` subcommand: `go run . serve [flags]`. The CLI (`go run . [flags] deck.csv`) keeps working unchanged. |
| Files of a web run | The UI asks for a project name. The server writes `<projects-dir>/<project>/<project>.csv` and uses `<project>/artworks/` and `<project>/cards/` exactly like the CLI does for a CSV in that folder; the XML order is `<project>/<project>.xml`. Re-using a name overwrites the CSV, so custom artworks can be dropped into `artworks/` and the run repeated. |
| Form | Decklist as multiline text or CSV file upload; project name; checkboxes Skip existing, Dark text on white, Modern tap symbol; text fields Bottom text and Cards filter; number Workers; Cardback image upload. RUN button. |
| While running | Live progress via Server-Sent Events: progress bar, per-card status, Stop button (graceful stop). |
| Results page | Summary counts, Download XML, thumbnail grid of all available (rendered or skipped) cards; clicking a thumbnail opens the full-size PNG. |
| Live grid (2026-12-31, replaces the separate progress list and results grid) | The card grid shows every card from the moment the job page opens and fills in as SSE `card` events arrive. Pending cards: card-shaped grey placeholder tile with name, set and collector number plus a spinner (no queued/rendering distinction; the API has none). Rendered and skipped cards: the thumbnail with a small checkmark badge in the bottom right corner. Failed cards: the placeholder tile with the error message on it and an error badge in the bottom right corner. Not processed cards: dimmed placeholder without a spinner and a small "not processed" badge. The per-card text status list is removed. |
| Double-faced cards (2026-12-31) | Tiles of cards with a back (`backThumbnailUrl` set) show the front thumbnail plus a small flip icon button in the top right corner; the button toggles the tile between front and back thumbnail (per tile, not persisted). Clicking the image opens the full-size PNG of the face currently shown in a new tab. Cards without a back look as before. |

## Server

```
go run . serve [--addr 127.0.0.1:8080] [--projects-dir projects]
               [--frontend-dir frontend/dist/frontend/browser] [--scryfall-cache dir]
```

- `--addr` defaults to `127.0.0.1:8080` (local only; there is no authentication).
- `--projects-dir` defaults to `projects` (relative paths are resolved against the
  working directory once at start and logged as absolute paths).
- `--frontend-dir` defaults to `frontend/dist/frontend/browser`. Every request that is
  not under `/api/` is served from it; unknown paths fall back to `index.html`
  (Angular routing). If the directory does not exist, the server logs a warning and
  serves only `/api/`; non-API requests get 404.
- `--scryfall-cache`: same meaning and default as the CLI flag. One Scryfall client
  (rate limiter and cache) is shared by all jobs.
- At most one job runs at a time (Scryfall rate limits). Jobs are kept in memory for
  the lifetime of the process (not pruned; a local tool runs few jobs); restarting the
  server forgets them (the files on disk stay). After a restart the UI's SSE reconnect
  gets 404 and the page tells the user the job is no longer known to the server.
- Ctrl+C / SIGTERM: a running job is cancelled (hard stop), then the HTTP server
  shuts down.
- No CORS headers. In development, `npm start` proxies `/api` to `http://localhost:8080`
  (`frontend/proxy.conf.json`).

## Conventions

- JSON bodies use `Content-Type: application/json; charset=utf-8`, field names in
  camelCase. Timestamps are RFC 3339 strings in UTC. Optional values are `null`,
  never omitted.
- All URLs in responses are absolute paths starting with `/api/`. The frontend uses
  them as given and never builds file paths itself.

### Error shape

Every non-2xx response under `/api/` (except SSE after the stream started) has this
body:

```json
{ "error": { "code": "invalid_decklist", "message": "decklist line 3: invalid count \"x\"", "jobId": null } }
```

| Code | Status | When |
|---|---|---|
| `invalid_request` | 400 | Malformed multipart body, unknown content type, both or neither of `decklist` / `decklistText` |
| `invalid_project` | 400 | `project` missing, or has no letters or digits |
| `invalid_decklist` | 400 | CSV does not parse (message carries the line number), or it has no card rows |
| `invalid_option` | 400 | `workers` not an integer in 1..64, a boolean field not `true`/`false`, cards filter matches no card |
| `invalid_cardback` | 400 | Cardback is not a PNG or JPEG (sniffed from the content, not the file name) |
| `payload_too_large` | 413 | Request body above 25 MiB, decklist above 1 MiB, or cardback above 20 MiB |
| `not_found` | 404 | Unknown job id, card index, or a resource that does not exist (yet) |
| `job_running` | 409 | `POST /api/jobs` while another job is running or stopping; `jobId` is that job's id |
| `job_not_running` | 409 | `POST /api/jobs/{id}/stop` on a finished job |
| `internal` | 500 | Anything else (e.g. cannot create the project folder); message is safe to show |

`jobId` is `null` except for `job_running`.

A known `/api/` route called with the wrong method returns 405 with code
`invalid_request`. Unknown non-API paths are handled by the SPA fallback.

## Types

### Defaults

```json
{ "workers": 8, "maxWorkers": 64, "bottomText": "Proxy - not for sale" }
```

`workers` is the server's CPU count (capped at `maxWorkers`); `bottomText` is
`render.DefaultBottomLine`.

### Job

```json
{
  "id": "6f1c2a9e",
  "project": "my_deck",
  "state": "running",
  "createdAt": "2026-12-31T10:00:00Z",
  "finishedAt": null,
  "options": {
    "skipExisting": false,
    "darkTextOnWhite": false,
    "modernTap": false,
    "bottomText": "Proxy - not for sale",
    "cardsFilter": "",
    "workers": 8,
    "cardback": "cardback.png"
  },
  "total": 2,
  "summary": { "rendered": 1, "skipped": 0, "failed": 0, "notProcessed": 0, "pending": 1 },
  "interrupted": false,
  "xml": { "written": false, "url": null, "error": null },
  "cards": [ CardResult, ... ]
}
```

- `id`: opaque string, URL safe.
- `project`: the sanitized project name (`common.SanitizeProjectName`), which is also
  the folder name.
- `state`: `running` -> (`stopping` after a stop request) -> `done`. There is no
  separate failed state: per-card failures are in `cards`, an XML write error in
  `xml.error`.
- `options.bottomText`: the effective text; `null` means the bottom line is omitted.
- `options.cardback`: file name of the cardback in the project folder that is used for
  the XML order, or `null` for none (see `POST /api/jobs`).
- `total`: number of decklist rows in the run (after the cards filter) = `cards.length`.
- `summary` (type `Summary`, also used by the `card` SSE event): counts per status;
  `pending` counts cards without a final status. The five counts add up to `total`.
- `interrupted`: true if the job was stopped (stop request or server shutdown).
- `xml`: only meaningful when `state` is `done`. `written` true means
  `<project>/<project>.xml` was written in this job and `url` is
  `/api/jobs/{id}/order.xml`; otherwise `url` is `null`. `error` is the XML write
  error message or `null`. No XML is written when no card is available.
- `cards`: one entry per row, in decklist order (after the filter), present from the
  start with status `pending`.

### CardResult

```json
{
  "index": 0,
  "name": "Llanowar Elves",
  "set": "7ed",
  "collectorNumber": "253",
  "count": 4,
  "status": "rendered",
  "error": null,
  "imageUrl": "/api/jobs/6f1c2a9e/cards/0/image",
  "thumbnailUrl": "/api/jobs/6f1c2a9e/cards/0/thumbnail",
  "backName": null,
  "backImageUrl": null,
  "backThumbnailUrl": null
}
```

A double-faced card (`transform` / `modal_dfc`), rendered:

```json
{
  "index": 1,
  "name": "Delver of Secrets",
  "set": "isd",
  "collectorNumber": "51",
  "count": 1,
  "status": "rendered",
  "error": null,
  "imageUrl": "/api/jobs/6f1c2a9e/cards/1/image",
  "thumbnailUrl": "/api/jobs/6f1c2a9e/cards/1/thumbnail",
  "backName": "Insectile Aberration",
  "backImageUrl": "/api/jobs/6f1c2a9e/cards/1/back/image",
  "backThumbnailUrl": "/api/jobs/6f1c2a9e/cards/1/back/thumbnail"
}
```

- `index`: position in `Job.cards`.
- `name`: full name as in the decklist (`Front // Back` for multi-face rows; a
  double-faced card may also be listed by its front name only).
- `status`: `pending`, `rendered`, `skipped` (file existed, Skip existing), `failed`,
  `not_processed` (never started or aborted by a stop).
- `error`: one-line error message for `failed` and for `not_processed` when there is
  one, else `null`.
- `imageUrl`, `thumbnailUrl`: set only when `status` is `rendered` or `skipped`, else
  `null`. Front face.
- `backName`, `backImageUrl`, `backThumbnailUrl`: set only when `status` is `rendered`
  or `skipped` and the card has a back face image (a double-faced card), else `null`.
  `backName` is the back face name (from Scryfall, also when the decklist row names
  only the front).

## Endpoints

### `GET /api/defaults`

200 with `Defaults`. Used to prefill the form.

### `POST /api/jobs`

Starts a job. `Content-Type: multipart/form-data`.

| Field | Type | Required | Meaning |
|---|---|---|---|
| `project` | text | yes | Project name; sanitized server-side |
| `decklist` | file | one of | CSV file (4-column format, see `decklist-formats`) |
| `decklistText` | text | one of | CSV as text (same format) |
| `skipExisting` | text `true`/`false` | no, default `false` | `--skip-existing` |
| `darkTextOnWhite` | text `true`/`false` | no, default `false` | `--dark-text-on-white`: black text on white and colorless non-artifact cards (not artifacts or lands) |
| `modernTap` | text `true`/`false` | no, default `false` | `--modern-tap` |
| `bottomText` | text | no | Field absent: default text. Present but empty or whitespace only: no bottom line. Otherwise the text |
| `cardsFilter` | text | no | Comma-separated front-face names, trimmed, exact match like `--cards-filter`; empty = all cards |
| `workers` | text integer | no, default `Defaults.workers` | 1..64 |
| `cardback` | file | no | PNG or JPEG |

Field details:

- An empty or whitespace-only `workers` or boolean field means the default.
- A file part with no filename and no content (an untouched browser file input) counts
  as absent. An empty `decklistText` next to a `decklist` file is ignored. A decklist
  that is present but empty gives `invalid_decklist`.
- A whitespace-only `cardsFilter` means no filter (all cards), the same as the CLI's
  `--cards-filter`.
- `job_running` is checked before the body is read, so it wins over 400 / 413.
- While the server is shutting down, `POST /api/jobs` returns 500 `internal`.

Order of work: validate everything (including parsing the CSV and applying the
filter) before anything is written to disk. Then create `<projects-dir>/<project>/`,
`artworks/` and `cards/`, write `<project>.csv` (the decklist bytes as received), handle
the cardback, start the job and return.

Cardback: an uploaded file is saved as `cardback.png` or `cardback.jpg` (by sniffed
type) in the project folder, and the other of the two is removed if present. Without
an upload, an existing `cardback.png` (preferred) or `cardback.jpg` in the project
folder from an earlier run is reused. Otherwise there is no cardback.
`Job.options.cardback` reports the result.

Responses: 202 with the new `Job` (state `running`, all cards `pending`) and a
`Location: /api/jobs/{id}` header; 400 / 409 / 413 / 500 with the error shape.

### `GET /api/jobs/{id}`

200 with the current `Job`; 404 `not_found`.

### `GET /api/jobs/{id}/events`

Server-Sent Events (`Content-Type: text/event-stream`, `Cache-Control: no-cache`).
404 `not_found` (JSON error shape) for an unknown id.

| Event | `data` | When |
|---|---|---|
| `snapshot` | `Job` | First event on every connection (reconnects resync from it) |
| `card` | `{ "card": CardResult, "summary": Summary, "state": "running" }` | Each time a card gets its final status; `state` is the job state at that moment |
| `done` | `Job` | Once, when the job is finished (after the XML step). The server closes the stream after it |

- `data` is single-line JSON. Events carry no `id:` field; `Last-Event-ID` is ignored.
- Connecting to a finished job yields `snapshot` then `done` immediately, then the
  stream closes.
- A comment line `: ping` is sent every 15 s while the job runs.
- The client should close its `EventSource` after `done` (otherwise the browser
  reconnects and receives `snapshot` + `done` again).

### `POST /api/jobs/{id}/stop`

Graceful stop: in-flight cards finish, cards not started become `not_processed`, the
XML is still written for the available cards. 202 with the `Job` (state `stopping`, or
`done` if it finished in the meantime). Calling it again while `stopping` is fine
(202). 409 `job_not_running` if the job was already `done` when the request arrived;
404 `not_found` for an unknown id.

### `GET /api/jobs/{id}/cards/{index}/image`

The rendered front PNG (`image/png`, 1644 x 2244 with black bleed) from the project's
`cards/` folder. 404 `not_found` if the index is out of range, the card is not
`rendered`/`skipped`, or the file is missing on disk. Supports conditional requests
(`Last-Modified`).

### `GET /api/jobs/{id}/cards/{index}/thumbnail`

A small preview of the same card: `image/jpeg`, the card without the bleed, scaled to
375 x 525 px. Same 404 rules. The server may cache thumbnails in memory; it must not
write files into the project folder.

### `GET /api/jobs/{id}/cards/{index}/back/image`

The rendered back face PNG of a double-faced card, same format and rules as
`/image`. 404 `not_found` additionally when the card has no back face image
(`backImageUrl` is `null`).

### `GET /api/jobs/{id}/cards/{index}/back/thumbnail`

Thumbnail of the back face, same format and rules as `/thumbnail`. 404 `not_found`
additionally when the card has no back face image.

### `GET /api/jobs/{id}/order.xml`

The MPC Autofill XML written by this job (`application/xml`,
`Content-Disposition: attachment; filename="<project>.xml"`). 404 `not_found` unless the
job is `done` and `xml.written` is true.

## Frontend routes

| Route | Page |
|---|---|
| `/` | Form (new run). On 202, navigate to `/jobs/{id}`. On `job_running`, show the message with a link to `/jobs/{jobId}` |
| `/jobs/:id` | Always: the live card grid with one tile per `Job.cards` entry in decklist order (see "Live grid" above); tiles with an `imageUrl` open it in a new tab on click; tiles with a `backThumbnailUrl` have a flip button (see "Double-faced cards" above). While `running`/`stopping`: progress bar (`total - pending` of `total`) and Stop button above the grid. When `done`: summary counts, Download XML button (if `xml.url`), XML error if any, link back to `/` for a new run, above the grid |

Routes are lazy-loaded. Reloading `/jobs/:id` works while the server process lives
(the SSE `snapshot` restores the page); an unknown id shows a "job not found" message.

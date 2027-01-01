# HTTP API (web UI contract)

Contract between the Go server (`pkg/api`, `go run . serve`) and the Angular app in
`frontend/`. Both sides implement exactly this. Changes to the API change this file
in the same change.

## Decisions (user, 2026-12-31)

| Topic | Decision |
|---|---|
| Start | `serve` subcommand: `go run . serve [flags]`. The CLI (`go run . [flags] deck.csv`) keeps working unchanged. |
| Files of a web run | The UI asks for a project name. The server writes `<projects-dir>/<project>/<project>.csv` and uses `<project>/artworks/` and `<project>/cards/` exactly like the CLI does for a CSV in that folder; the XML order is `<project>/<project>.xml`. Re-using a name overwrites the CSV, so custom artworks can be dropped into `artworks/` and the run repeated. |
| Form | Decklist as multiline text or CSV file upload; project name; checkboxes Skip existing, Dark text on white, Modern tap symbol, Artist line (since 2027-01-01, default off); text fields Bottom text and Cards filter; number Workers; Cardback image upload. RUN button. |
| While running | Live progress via Server-Sent Events: progress bar, per-card status, Stop button (graceful stop). |
| Results page | Summary counts, Download XML, thumbnail grid of all available (rendered or skipped) cards; clicking a thumbnail opens the full-size PNG (since 2027-01-01: the card modal). |
| Live grid (2026-12-31, replaces the separate progress list and results grid) | The card grid shows every card from the moment the job page opens and fills in as SSE `card` events arrive. Pending cards: card-shaped grey placeholder tile with name, set and collector number plus a spinner (no queued/rendering distinction; the API has none). Rendered and skipped cards: the thumbnail with a small checkmark badge in the bottom right corner. Failed cards: the placeholder tile with the error message on it and an error badge in the bottom right corner. Not processed cards: dimmed placeholder without a spinner and a small "not processed" badge. The per-card text status list is removed. |
| Double-faced cards (2026-12-31) | Tiles of cards with a back (`backThumbnailUrl` set) show the front thumbnail plus a small flip icon button in the top right corner; the button toggles the tile between front and back thumbnail (per tile, not persisted). Cards without a back look as before. (Clicking the image opened the full-size PNG in a new tab until 2027-01-01; it now opens the card modal.) |
| Card modal (2027-01-01) | Clicking a tile with an image opens a modal dialog with the full-size rendered card; double-faced cards show front and back side by side. Previous / Next buttons and the Left / Right arrow keys move through the cards that have an image, in decklist order (no wrap-around). The modal has: a versions grid with one tile per distinct artwork of the card on Scryfall (paper printings only, the full Scryfall card image per tile with set, collector number, year and artist), and per face an upload of custom artwork and a Clear button. |
| Choosing a version (2027-01-01) | Switches the printing: the row's set and collector number become the chosen printing, so art, artist and flavor text come from it. The card is re-rendered, the row in `<project>.csv` is updated, the PNG gets its new file name (the old one is removed) and the XML order is rewritten, so a later run keeps the choice. |
| Name-list decklists (2027-01-01) | The decklist (text or upload) may also be a plain list of card names, one per line, optional count (`4 Forest`, `4x Forest`, `Sol Ring`), optional pinned printing (`1 Sol Ring (C21) 263`), comments and section headers. The format is detected automatically. Lines without a pinned printing get the **oldest paper printing** (details in "Decklist formats" below). The lookup runs inside the job (RUN returns at once); unknown names fail only their own card. |
| Open a project (2027-01-01) | The form page `/` has an "Open project" dropdown listing the project folders that have a `<name>/<name>.csv`, newest first. Selecting one opens its card grid at once: the server starts a job on that CSV with Skip existing forced on, so cards already on disk show up as done right away, missing cards are rendered and the XML order is rewritten. The card modal (versions, artwork) works as after any run. |
| Project settings (2027-01-01) | Each web run saves its render options (dark text on white, modern tap, artist line, bottom text, workers) in `<project>/settings.json`; opening a project uses them. Projects without the file (older runs, CLI runs) open with the defaults. |
| Stamped printings (user, 2027-01-01) | Printings with a date stamp (prerelease/release promos) or a promo-pack planeswalker stamp show the stamp in the art, so they are avoided everywhere: a stamped printing is replaced by the oldest unstamped paper printing of the same card with the **same artwork**, if one exists. This applies to explicitly named printings too (CSV rows, `(SET) 123` pins, a version chosen in the card modal) and changes the row in the project CSV. Details in "Stamped printings" below. |
| Custom artwork in the modal (2027-01-01) | Per face: upload a PNG or JPEG (saved as `artworks/<face name>.png`, the file the pipeline looks for) or clear the existing custom artwork; both re-render the card. Custom artwork keeps winning over Scryfall art, so choosing a version on a card with custom artwork changes printing data (artist, flavor) but not the art; the modal says so (orchestrator assumption, not asked). |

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
  them as given and never builds file paths itself. URLs may carry a query string
  (e.g. `?v=2` on card images after an edit, to defeat the browser cache). The only
  exception to `/api/` are the Scryfall image URLs in `Printing`
  (`https://cards.scryfall.io/...`), which the browser loads directly.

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
| `invalid_decklist` | 400 | CSV or name list does not parse (message carries the line number), or it has no card rows; also the `<project>.csv` of a project being opened |
| `invalid_option` | 400 | `workers` not an integer in 1..64, a boolean field not `true`/`false`, cards filter matches no card |
| `invalid_cardback` | 400 | Cardback is not a PNG or JPEG (sniffed from the content, not the file name) |
| `invalid_artwork` | 400 | Uploaded artwork is missing, or not a PNG or JPEG (sniffed), cannot be decoded, is above 100 megapixels, or the face name cannot be a file name (`/`, `\`, NUL, `.`, `..`, longer than 251 bytes) |
| `invalid_printing` | 400 | Body of `PUT .../printing` malformed, printing unknown to Scryfall, or a printing of a different card (other `oracle_id`) |
| `payload_too_large` | 413 | Request body above 25 MiB, decklist above 1 MiB, cardback or artwork above 20 MiB |
| `not_found` | 404 | Unknown job id, card index, face index, project that cannot be opened, or a resource that does not exist (yet) |
| `job_running` | 409 | `POST /api/jobs` or `POST /api/projects/{name}/open` while another job is running or stopping, or a card edit while any job is running or stopping; `jobId` is that job's id |
| `job_not_running` | 409 | `POST /api/jobs/{id}/stop` on a finished job |
| `busy` | 409 | Another card edit is in progress (card edits, `POST /api/jobs` and `POST /api/projects/{name}/open` wait for nothing, they fail fast) |
| `job_outdated` | 409 | Card edit on a job that is not the newest job of its project in this server process (a later run rewrote the CSV) |
| `render_failed` | 500 | A card edit could not render the card; message is the render error. Nothing was changed except a saved or cleared artwork file |
| `scryfall_unavailable` | 502 | A Scryfall request failed (network, 429 after retries, 5xx): the search of `GET .../printings`, or the lookup of the current or new printing in `GET .../artwork`, the artwork edits and `PUT .../printing`; also when the cached printing has no `oracle_id` (old cache entry served stale) |
| `internal` | 500 | Anything else (e.g. cannot create the project folder); message is safe to show |

`jobId` is `null` except for `job_running`.

A known `/api/` route called with the wrong method returns 405 with code
`invalid_request`. Unknown non-API paths are handled by the SPA fallback.

## Decklist formats

The same rules apply to the CLI (`go run . deck.txt`) and to `POST /api/jobs`
(`decklist` file or `decklistText`). Shared parser in `pkg/decklist_parser`.

### Detection

After stripping a UTF-8 BOM, the first line that is not blank decides. The whole input
is the 4-column CSV with its existing rules if that line reads as a CSV record and

- has at least 2 fields and its first field (trimmed) is an integer or the word
  `count` (case-insensitive), so `1,Island,lea` fails with the CSV field-count error
  for line 1; or
- has exactly 4 fields (a header with any wording, e.g.
  `Quantity,Name,Edition code,Collector number`) and the next non-blank line reads as
  a CSV record with at least 2 fields whose first field (trimmed) is an integer.

Otherwise the whole input is a name list (`1 Urza, Lord High Artificer`,
`Alexi, Zephyr Mage` and a lone `a,b,c,d` are name-list lines). A file name or
extension plays no role. Mixing both formats in one input is not supported.

### Name list

One card per line. Per line (after trimming):

| Line | Meaning |
|---|---|
| blank | ignored |
| starts with `#` or `//` | comment, ignored |
| a section header: `Deck`, `Main`, `Mainboard`, `Sideboard`, `Commander`, `Companion`, `Maybeboard` (case-insensitive, optional trailing `:`) | ignored; the cards of every section are included |
| `[<count>[x\|X]] <name> [(<SET>) <collector>] [*F*\|*E*]` | a card row |

- `<count>`: optional integer >= 1 at the start, optionally followed directly by `x`
  or `X` (`4 Forest`, `4x Forest`, `4X Forest`), then whitespace. Without a count the
  count is 1. `0 Forest` or a negative count is an error with the line number. A card
  whose name starts with a number needs an explicit count (`1 7 Dwarves`).
- `<name>`: the rest of the line, trimmed; not empty. Multi-face names with ` // `
  follow the CSV rules (front = first face). Matching on Scryfall is
  case-insensitive and tolerates missing diacritics (`sol ring`, `Lim-Dul the
  Necromancer`).
- `(<SET>) <collector>` at the end (Moxfield / MTG Arena export): pins that exact
  printing; the row then behaves like a CSV row (set case-insensitive, collector
  number kept as written). The set code is letters and digits only.
- A trailing ` *F*` or ` *E*` (Moxfield foil / etched marker) is ignored.
- Errors (400 `invalid_decklist` in the API, a failed start in the CLI) carry the
  1-based line number of the input: bad count, empty name, empty face, or no card
  rows at all.

### Oldest printing (rows without a pinned printing)

- One Scryfall search per distinct front name (case-insensitive), search-class rate
  limit (2/s): `GET /cards/search` with
  `q=!"<front name>" game:paper -is:oversized -border:gold -st:memorabilia`,
  `unique=prints`, `order=released`, `dir=asc`; only the first page is needed.
  Inner whitespace of the name is collapsed to single spaces. Scryfall does not
  support backslash escapes inside `!"…"` (checked 2027-01-01: `!"Kongming,
  \"Sleeping Dragon\""` gives 404); a name containing `"` is quoted with single quotes
  instead (`!'Kongming, "Sleeping Dragon"'` finds ptk 9). A name containing both `"`
  and `'` fails that card as not found.
  So: paper printings only, no oversized cards, no gold-bordered reprints (World
  Championship decks, Collectors' Edition) and no memorabilia sets; promos count.
- The chosen printing is the one with the earliest `released_at`; ties are broken by
  the lowest collector number (numeric order, then text), then by set code. All copies
  of a row use that one printing (`4 Forest` -> 4 x Alpha Forest lea 294; Alpha's second
  Forest art can be picked later in the card modal).
- A Scryfall 404 (no result) fails that card with the message
  `no paper printing of "<name>" found on Scryfall`; a Scryfall error (network, 429
  after retries, 5xx) fails that card with its error. Other cards go on.
- Results are cached on disk like printings searches (7 days, stale on failure).
- After the lookup, the card's name is Scryfall's `name` (e.g. `Sol Ring`,
  `Delver of Secrets // Insectile Aberration`), and it is rendered like a CSV row with
  that set and collector number.
- Examples (verified 2027-01-01): `sol ring` -> Sol Ring lea 269; `forest` -> Forest
  lea 294; `fire` or `Fire // Ice` -> Fire // Ice apc 128.
- If the chosen printing is stamped (see "Stamped printings"), the oldest unstamped
  printing on the same result page with the same front illustration is taken instead
  (no extra request); if the page has none, the general stamp check below still runs.

### Stamped printings

A printing is **stamped** when its Scryfall `promo_types` contains `datestamped`
(prerelease/release date in the art) or `stamped` (promo-pack planeswalker symbol in
the art). Example: Arcane Adaptation pxln 46s (datestamped) and pxln 46p (stamped)
share the artwork of xln 46.

- **Replacement:** the oldest printing (same order as "Oldest printing") from one
  Scryfall search (search class, 2/s): `GET /cards/search` with
  `q=oracleid:<oracle_id> illustrationid:<front illustration_id> game:paper -is:datestamped -is:stamped -is:oversized -border:gold -st:memorabilia`,
  `unique=prints`, `order=released`, `dir=asc`, first page only. `oracle_id` and the
  illustration are the front face's for double-faced cards (verified 2027-01-01:
  Archangel Avacyn psoi 5s -> soi 5; Arcane Adaptation pxln 46s -> xln 46). Results
  that are stamped or have another front illustration are ignored. A 404 or no
  usable result means there is no replacement: the stamped printing stays. Results
  (including "none") are cached on disk per illustration, 7 days, stale on failure.
- **Which rows:** every row with a printing, whatever its source: 4-column CSV rows,
  pinned name-list rows, looked-up name-list rows, and the version chosen in the
  card modal (`PUT .../printing`). A printing without an illustration id or oracle id
  is left alone.
- **When:** before rendering, in the lookup phase of the job (web) or before the
  pipeline starts (CLI). Stamped rows are found with the normal cached batch lookup
  (`/cards/collection`), so unstamped decks cost no search.
- **The replaced row** keeps its count and the name as written; only set and
  collector number change, so the PNG file name and the XML follow the new printing.
- **Failures never fail a card here:** if the batch lookup or the replacement search
  fails (network, 429, 5xx), the row keeps its printing, a warning is logged, and the
  normal rendering lookup reports any error as before.
- **Files:**
  - API, CSV job (`POST /api/jobs` with a CSV, and `POST /api/projects/{name}/open`):
    after the check, each replaced row of `<project>/<project>.csv` gets the new set
    and collector number (same row rewrite as `PUT .../printing`: other rows, header
    and values kept, quoting may be normalized; written once, atomically). A row the
    file no longer holds, or every row when the file cannot be read or written, is
    not replaced: the job keeps the stamped printing for that card (warning logged),
    so the job and the CSV always agree and later card edits find their row.
  - API and CLI, name list: the resolved CSV (see "Resolved CSV") holds the
    replacements.
  - CLI, 4-column CSV input: the input file is never rewritten. The replacement is
    used for this run only and logged at info level (`using <set> <number> instead of
    stamped <set> <number> for "<name>"; update the CSV to keep it`); each run repeats
    the (cached) check. Only the rows left after `--cards-filter` are checked.
- An older PNG of the stamped printing in `cards/` (from a run before this rule) is
  not removed; it is no longer referenced by the XML.

### Resolved CSV

After the lookup a normal 4-column CSV is written with header
`count,name,set,collector` and one row per card row of the list, in list order:
looked-up rows with Scryfall's name and the found printing, pinned rows as written
(they are checked by the normal lookup during rendering, like CSV rows); in both,
a stamped printing is already replaced (see "Stamped printings"). Rows whose
name was not found are left out (the CLI logs a warning per left-out line). Later runs
and card edits use it like any CSV.

- API: `<project>/<project>.csv` (overwrites an older one). The name list as received
  is saved as `<project>/<project>.txt` when the job starts. If the job is stopped
  before the lookup finished, no CSV is written.
- CLI: `<input dir>/<input stem>.csv`, written after the lookup and before rendering.
  An existing file is overwritten with a warning. If that path is the input file
  itself (a name list saved as `.csv`), nothing is written (warning).
- The cards filter (`cardsFilter` / `--cards-filter`) matches the front name as
  written in the list (trimmed, exact), because it is checked before the lookup. The
  lookup still covers every row, so the resolved CSV holds the whole deck.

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
    "artistLine": false,
    "bottomText": "Proxy - not for sale",
    "cardsFilter": "",
    "workers": 8,
    "cardback": "cardback.png"
  },
  "total": 2,
  "summary": { "rendered": 1, "skipped": 0, "failed": 0, "notProcessed": 0, "pending": 1 },
  "interrupted": false,
  "decklistFormat": "csv",
  "resolving": false,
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
- `decklistFormat`: `csv` or `names` (name list, see "Decklist formats").
- `resolving`: true while the printings are being looked up on Scryfall before
  rendering (state `running` or `stopping`): for a name list the oldest-printing
  lookup plus the stamp check, for a CSV job the stamp check only (see "Stamped
  printings"; usually short, one cached batch lookup). Rendering starts after that.
  False once the job is `done`.
- `options.artistLine`: whether the `Illus. <artist>` line is drawn (default `false`).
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
  double-faced card may also be listed by its front name only). For looked-up rows
  of a name list: the name as written until the lookup, then Scryfall's `name`.
- `set`, `collectorNumber`: strings, or `null` for a row of a name list whose printing
  is not known yet (during the lookup) or was not found (then `status` is `failed`)
  or never looked up (stopped during the lookup, `not_processed`).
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
- After a card edit (see "Card edits") `set` / `collectorNumber` show the current
  printing and the four image URLs carry a new `?v=<n>` query.

### CardArtwork

The faces of a card that can have custom artwork, and their current state:

```json
{
  "faces": [
    { "face": 0, "name": "Delver of Secrets", "customArtwork": "Delver of Secrets.png" },
    { "face": 1, "name": "Insectile Aberration", "customArtwork": null }
  ]
}
```

- One entry per artwork the pipeline looks up for this card, in the order it does:
  single-faced cards (incl. sagas, planeswalkers) have one face named like the
  decklist front name; double-faced cards have front and back (Scryfall face names);
  split cards have their two halves (Scryfall half names, e.g. `Fire`, `Ice`).
- `face`: index used in the artwork URLs below.
- `customArtwork`: file name (no directory) of the custom artwork in
  `<project>/artworks/` that the pipeline would use for this face (`artwork.Find`:
  exact `<name>.png` first, else the single sanitized match), or `null` when the
  face uses Scryfall art.

### Printing

One printing per distinct artwork, as listed by `GET .../printings`:

```json
{
  "set": "m10",
  "setName": "Magic 2010",
  "collectorNumber": "146",
  "releasedAt": "2009-07-17",
  "artist": "Rob Alexander",
  "imageUrl": "https://cards.scryfall.io/normal/front/....jpg",
  "backImageUrl": null,
  "current": false
}
```

- `releasedAt`: `YYYY-MM-DD` as Scryfall gives it.
- `artist`: the front face's artist (Scryfall `artist`, or `card_faces[0].artist`).
- `imageUrl`: Scryfall's `normal` image of the front (top-level `image_uris.normal`,
  or `card_faces[0].image_uris.normal` for double-faced cards). `backImageUrl`: the
  back face's `normal` image for double-faced cards, else `null`. Both are Scryfall
  CDN URLs, not `/api/` paths.
- `current`: true for the printing(s) whose front illustration (`illustration_id`)
  equals that of the card's current printing.

### Project

One openable project folder, as listed by `GET /api/projects`:

```json
{ "name": "my_deck", "modifiedAt": "2027-01-01T10:00:00Z" }
```

- `name`: the folder name, which is also the sanitized project name.
- `modifiedAt`: the latest modification time of `<name>/<name>.csv` and
  `<name>/<name>.xml` (the XML only if it exists), RFC 3339 in UTC.

## Project settings file

`<projects-dir>/<project>/settings.json`, written by `POST /api/jobs` and read by
`POST /api/projects/{name}/open`. Not read or written by the CLI.

```json
{ "darkTextOnWhite": false, "modernTap": false, "artistLine": false, "bottomText": "Proxy - not for sale", "workers": 8 }
```

- The values of the run that wrote it, with the meaning of `Job.options`:
  `bottomText` is the effective text or `null` for no bottom line. Skip existing,
  the cards filter and the cardback are not saved (opening forces Skip existing on,
  uses no filter, and reuses the cardback file in the folder).
- Reading is lenient: a missing file means all defaults (`Defaults`, bottom text
  `render.DefaultBottomLine`); a file that cannot be read or parsed means all
  defaults plus a logged warning; a missing key means the default of that key
  (so a file written before `artistLine` existed opens without the artist line, user
  decision 2027-01-01);
  `workers` outside 1..64 means `Defaults.workers`. It never fails the request.
- Written atomically, pretty-printed with a trailing newline; unknown keys are not
  kept.

## Card edits

Changing a card after its job finished: choosing another printing, uploading or
clearing custom artwork. Each edit re-renders that one card synchronously (like a
one-card run with the job's options: dark text, modern tap, artist line, bottom text; never
skipped), then responds with the updated `Job`.

Preconditions, checked in this order before anything is changed:

1. Job and card exist, the card's `status` is `rendered` or `skipped` (else 404
   `not_found`); for artwork endpoints also the face index (404).
2. No job is `running` or `stopping` (409 `job_running` with that job's id; this
   includes the job itself).
3. The job is the newest job of its project in this server process (409
   `job_outdated`).
4. No other card edit is in progress (409 `busy`). While an edit runs,
   `POST /api/jobs` and `POST /api/projects/{name}/open` also return 409 `busy`.

For `PUT .../artwork/{face}` the upload is read and checked right after step 1, so a
bad upload (400 `invalid_artwork`, 413) wins over the 409s and a slow upload does not
hold the edit slot; an upload that then fails a 409 is discarded. The other edits
read their body after step 4.

After a successful edit:

- The card's `status` is `rendered`, `error` is `null`, its image URLs get a new
  `?v=<n>`; cached thumbnails of the card are dropped. `summary` is recounted.
- The XML order `<project>/<project>.xml` is rewritten from all available cards of
  the job (the job's cardback as before); `xml` reports the result (`written`, `url`,
  `error`). An XML error does not fail the edit (200 with `xml.error` set).
- No SSE events are sent (the stream of a finished job is closed); the response is
  the new state.

If the render fails, the response is 500 `render_failed`, the card's files, the CSV,
the XML and the `Job` stay unchanged (an uploaded artwork stays saved, a cleared one
stays removed).

## Endpoints

### `GET /api/defaults`

200 with `Defaults`. Used to prefill the form.

### `GET /api/projects`

200 with `{ "projects": [ Project, ... ] }`, sorted by `modifiedAt` descending, ties
by `name` ascending. Lists every directory directly in `--projects-dir` (symlinks are
not followed) whose name

- equals its own sanitized form (`common.SanitizeProjectName(name) == name` and
  `common.IsFallbackProjectName(name)` is false), so the name can be used in the URL
  below and points at the same folder, and
- contains a regular file `<name>.csv`.

Everything else (files, hidden or unsanitized folder names, folders without the CSV,
e.g. a name list stopped during its lookup) is left out silently. A missing
projects directory gives an empty list. Allowed while a job runs. No Scryfall call,
no file is written.

### `POST /api/projects/{name}/open`

Opens an existing project by starting a job on its CSV. No request body (any body is
ignored). `{name}` must be a project that `GET /api/projects` would list, else 404
`not_found` (the name is never sanitized or used as a path before that check).

Checks, in this order: busy (409 `job_running` / `busy`, 500 `internal` while
shutting down, exactly as `POST /api/jobs`), project exists (404), then
`<name>/<name>.csv` is read (404 if it vanished in the meantime; at most 1 MiB, else
413 `payload_too_large`) and parsed
with the CSV rules (name lists are not accepted here: `ParseAuto` detecting a name
list or any parse error gives 400 `invalid_decklist`, as does a CSV without card
rows).

The job is then started like a `POST /api/jobs` CSV job for that project, with:

- options from `settings.json` (see "Project settings file"), `skipExisting` forced
  to `true`, `cardsFilter` `""` (all rows);
- the cardback: an existing `cardback.png` (preferred) or `cardback.jpg` in the
  folder, else none;
- `decklistFormat` `csv`.

Nothing is written before the job starts: the CSV, `settings.json`, the `.txt` and
the cardback stay as they are. Inside the job, the stamp check (see "Stamped
printings") may rewrite rows of the CSV. The job renders missing cards (cards whose PNG exists
are `skipped` after the usual cached Scryfall lookup) and rewrites the XML order. The
new job becomes the newest job of the project (older jobs of it get `job_outdated`
on card edits).

Responses: 202 with the new `Job` and a `Location: /api/jobs/{id}` header; 400 / 404
/ 409 / 413 / 500 with the error shape.

### `POST /api/jobs`

Starts a job. `Content-Type: multipart/form-data`.

| Field | Type | Required | Meaning |
|---|---|---|---|
| `project` | text | yes | Project name; sanitized server-side |
| `decklist` | file | one of | 4-column CSV or name list (see "Decklist formats") |
| `decklistText` | text | one of | The same as text |
| `skipExisting` | text `true`/`false` | no, default `false` | `--skip-existing` |
| `darkTextOnWhite` | text `true`/`false` | no, default `false` | `--dark-text-on-white`: black text on white and colorless non-artifact cards (not artifacts or lands) |
| `modernTap` | text `true`/`false` | no, default `false` | `--modern-tap` |
| `artistLine` | text `true`/`false` | no, default `false` | `--artist-line`: draw the `Illus. <artist>` line |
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

Order of work: validate everything (including parsing the decklist and applying the
filter) before anything is written to disk. Then create `<projects-dir>/<project>/`,
`artworks/` and `cards/`, write `<project>.csv` (a CSV decklist, bytes as received)
or `<project>.txt` (a name list, bytes as received; `<project>.csv` follows after the
lookup, see "Resolved CSV"), write `settings.json` (see "Project settings file"),
handle the cardback, start the job and return. The
Scryfall lookup of a name list and the stamp check of every job (see "Stamped
printings", which may rewrite rows of `<project>.csv`) run inside the job, never in
this request.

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
| `resolved` | `Job` | Every job, once, when the lookup of the printings finished (`resolving` false; looked-up cards have `set` / `collectorNumber` and Scryfall's name, not-found cards are `failed`, replaced stamped printings have their new `set` / `collectorNumber`). Not sent when the job was stopped during the lookup |
| `card` | `{ "card": CardResult, "summary": Summary, "state": "running" }` | Each time a card gets its final status; `state` is the job state at that moment |
| `done` | `Job` | Once, when the job is finished (after the XML step). The server closes the stream after it |

- `data` is single-line JSON. Events carry no `id:` field; `Last-Event-ID` is ignored.
- Cards that fail in the lookup get no `card` event; the `resolved` `Job` carries them.
- A stop (or server shutdown) during the lookup ends it: every card that has no final
  status yet becomes `not_processed`, nothing is rendered, no resolved CSV is written
  and no CSV row is rewritten, no XML is written, then `done` follows.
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

### `GET /api/jobs/{id}/cards/{index}/artwork`

200 with `CardArtwork`. 404 `not_found` for an unknown job or index, or a card whose
`status` is not `rendered`/`skipped`. Allowed while the job runs. Uses the card data
from the (cached) Scryfall lookup for face names; no Scryfall search.

### `PUT /api/jobs/{id}/cards/{index}/artwork/{face}`

Uploads custom artwork for one face. `Content-Type: multipart/form-data` with one file
field `artwork` (PNG or JPEG, sniffed, at most 20 MiB). The image is saved as
`<project>/artworks/<face name>.png` (JPEG is converted to PNG; an existing file of
that name is replaced atomically). The face name is `CardArtwork.faces[face].name`
as is (not sanitized), so the exact-name rule of `artwork.Find` picks it. Then the
card is re-rendered (see "Card edits"). 200 with the `Job`. Errors: 400
`invalid_artwork`, 413 `payload_too_large`, 404, 409, 500.

### `DELETE /api/jobs/{id}/cards/{index}/artwork/{face}`

Clears the custom artwork of one face: removes every file in `<project>/artworks/`
that `artwork.Find` could pick for the face name (the exact `<name>.png` and all
sanitized matches), then re-renders the card with Scryfall art. 200 with the `Job`.
404 `not_found` also when the face has no custom artwork.

### `GET /api/jobs/{id}/cards/{index}/printings`

Lists the paper printings of the card with distinct artwork:
`{ "printings": [ Printing, ... ] }`, newest first. 404 as for `.../artwork`.
Allowed while the job runs.

Server side: Scryfall `/cards/search` with
`q=oracleid:<oracle_id> game:paper`, `unique=art`, `order=released`, `dir=desc`,
following `next_page` up to 10 pages (1750 printings; the rest is cut off and
logged). The `oracle_id` comes from the card's current printing (top-level, or
`card_faces[0].oracle_id` if Scryfall has none at the top level). Uses the
search-class rate limit (2/s) and the on-disk cache like card JSON (7 days); a
Scryfall 404 (no results) gives an empty list. 502 `scryfall_unavailable` when
Scryfall fails. The tiles are Scryfall's choice per artwork (it prefers the unstamped
set printing; stamped ones are replaced only when chosen, see `PUT .../printing`).

### `PUT /api/jobs/{id}/cards/{index}/printing`

Switches the card to another printing. JSON body:

```json
{ "set": "m10", "collectorNumber": "146" }
```

The printing is looked up (same cached batch lookup as a run); it must exist and
have the same `oracle_id` as the current printing (else 400 `invalid_printing`).
If it is stamped, it is replaced by its unstamped same-art printing (see "Stamped
printings") and everything below uses the replacement; if the replacement search
fails, the chosen printing is used (warning logged). Choosing the current printing
re-renders it (no error). Then, in this order:

1. Render the card from the new printing into memory (custom artwork still wins,
   as in a run). On failure: 500 `render_failed`, nothing changed.
2. Write the new PNG(s) under the new file names (`common.CardFileName` /
   `CardFileNameBackFace` with the new set and collector number).
3. Update the row in `<project>/<project>.csv` that produced this card: its set and
   collector number columns get the new values. The file is parsed and written back
   with `encoding/csv` (header and all other rows keep their values; quoting may be
   normalized), atomically.
4. Remove the old PNG(s) if their path changed and no other card of the job still
   refers to them.
5. Rewrite the XML order (see "Card edits").

200 with the `Job` (`cards[index].set` / `collectorNumber` updated to the printing
actually used, which differs from the request body when a stamped printing was
replaced).

## Frontend routes

| Route | Page |
|---|---|
| `/` | Above the form: an "Open project" section with a Material select labeled "Open project" listing `GET /api/projects` (option text: the name, plus the `modifiedAt` date as secondary text). Selecting a project calls `POST /api/projects/{name}/open` at once (no extra button; the select is disabled with a spinner while the request is in flight) and on 202 navigates to `/jobs/{id}`; errors are shown in the section (on `job_running` with the link to `/jobs/{jobId}`, like the form) and the selection is reset. An empty list shows the disabled select with the hint "No projects yet"; a failed list load shows an error with a Retry button and does not block the form. Then the form (new run). On 202, navigate to `/jobs/{id}`. On `job_running`, show the message with a link to `/jobs/{jobId}`. The decklist field is labeled "Decklist" (not "Decklist (CSV)"), with a hint that it takes a CSV (`count,name,set,collector`) or one card per line (`4 Forest`, `Sol Ring`, `1 Sol Ring (C21) 263`; cards without set and number get their oldest printing). The upload accepts `.csv` and `.txt` |
| `/jobs/:id` | Always: the live card grid with one tile per `Job.cards` entry in decklist order (see "Live grid" above); tiles with an `imageUrl` open the card modal on click (see "Card modal" below); tiles with a `backThumbnailUrl` have a flip button (see "Double-faced cards" above). While `running`/`stopping`: progress bar (`total - pending` of `total`) and Stop button above the grid; while `resolving` additionally the text "Looking up printings on Scryfall…", and the progress bar is indeterminate. Pending tiles whose `set` is `null` show only the name (no set and number). When `done`: summary counts, Download XML button (if `xml.url`), XML error if any, link back to `/` for a new run, above the grid |

### Card modal (job page)

- Angular Material dialog, opened from a tile with an `imageUrl`. Shows the card's
  name, set and collector number, and the full-size image (`imageUrl`); with a
  `backImageUrl` front and back side by side. A link opens the full-size PNG in a new
  tab.
- Previous / Next buttons and ArrowLeft / ArrowRight keys step through the cards
  that have an `imageUrl`, in decklist order; disabled at the ends (no wrap). Escape
  closes. The modal follows live updates of the job (SSE while running, edit
  responses afterwards).
- Custom artwork section (from `GET .../artwork`): per face its name and either the
  custom file name or "Scryfall art"; an Upload button (file picker, PNG/JPEG) and,
  with custom artwork, a Clear button.
- Versions section (from `GET .../printings`, loaded when the modal shows the card):
  grid of tiles with the Scryfall `imageUrl` (lazy loaded) and a caption
  `SET #number · year · artist`; the `current` tiles are highlighted. Clicking a tile
  calls `PUT .../printing`. If any face has custom artwork, a hint says the custom
  artwork stays on the card. Loading spinner while the list loads; an error message
  with a Retry button when it fails; "No other versions" for a one-element list.
- Edits (upload, clear, choosing a version) are disabled while the job is not `done`
  (hint: "available when the job is finished"), and while an edit is in flight
  (spinner). The response `Job` replaces the page's job; the artwork and printings
  lists are reloaded for the card. Edit errors (409 `job_outdated`, `busy`,
  `render_failed`, ...) are shown in the modal.

Routes are lazy-loaded. Reloading `/jobs/:id` works while the server process lives
(the SSE `snapshot` restores the page); an unknown id shows a "job not found" message.

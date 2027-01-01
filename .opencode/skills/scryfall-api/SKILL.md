---
name: scryfall-api
description: Scryfall REST API for Magic card data - required headers, hard rate limits, exact printings by set and collector number, batch lookup via /cards/collection, printings with distinct art via /cards/search, the oldest paper printing of a card name (name-list decklists), replacing stamped printings (date stamp, promo-pack stamp) by the unstamped printing with the same art, card fields needed to render a card (oracle text, flavor, colors, color identity, artist, border color, keywords), art_crop images incl. split halves and the creature-saga trim, layouts the renderer supports (normal, saga, split, transform, modal_dfc) and card_faces, the versioned on-disk cache and fixtures. Use when resolving or validating decklist printings, building or changing pkg/scryfall or pkg/resolver, mapping Scryfall data to render.Card, fetching artwork, listing printings for the web UI, or adding any code that calls api.scryfall.com.
---

# Scryfall API

Base URL `https://api.scryfall.com`. Docs: https://scryfall.com/docs/api.
Headers and rate limits below were verified against the docs on 2026-12-01; re-check
the docs if behavior seems different.

## Rules (mandatory)

- Every request sends `User-Agent: cardconjurer-automation/<version>` and
  `Accept: application/json`. Never let the HTTP library pick the User-Agent.
- Hard rate limits:
  - `/cards/search`, `/cards/named`, `/cards/random`, `/cards/collection`: **2 per second** (500 ms).
  - `/cards/manifest`: 10 per minute.
  - All other endpoints (e.g. `/cards/{set}/{number}`): 10 per second (100 ms).
  - Image files on `*.scryfall.io` have no rate limit (still fetch them politely, with
    bounded concurrency).
- HTTP 429 blocks the client for 30 seconds; repeated abuse gets the app banned. Use
  a shared rate limiter (e.g. `golang.org/x/time/rate`) per endpoint class, honor
  429 with backoff, and never retry in a tight loop. In `pkg/scryfall` the 2/s class
  is `classSearch` (used by `/cards/collection` and `/cards/search`).
- Cache responses for at least 24 hours (e.g. JSON files keyed by
  `<set>/<collector_number>`, and downloaded images by URL path). For large lookups use
  the bulk data files instead.
- Data use: do not repackage or proxy Scryfall data; it must add value (rendering
  proxies for personal use from it does).
- Unit tests never call the API: recorded responses live in `testdata/` and are
  served by a fake or `httptest.Server`.
- Agent downloads go only through the exact commands in the agent definitions, into
  the gitignored scratch directory `.tmp/<task>/`: `backend` downloads card JSON and
  images with `curl` (at most 10 API requests per task, prefer `/cards/{set}/{number}`
  over `/cards/search`); `backend` and `tester` run live CLI renders
  (`go run . --workers 1 ... .tmp/<task>/deck.csv`, 1-3 cards, at most 3 runs per
  task). One request or run at a time, never as parallel tool calls, never in a loop;
  stop after a 429 or 5xx.

## Useful endpoints

| Need | Endpoint |
|---|---|
| Exact printing | `GET /cards/{set}/{collector_number}` (set code lowercase; collector numbers may contain letters, `-`, `★`, e.g. `124p`, `SNC-51` for `plst`; URL-escape the path segment) |
| Batch of printings | `POST /cards/collection` with `{"identifiers":[{"set":"7ed","collector_number":"253"}, ...]}`; max 75 identifiers per request; response has `data` (found cards) and `not_found` (unmatched identifiers) |
| Printings of a card with distinct art | `GET /cards/search?q=oracleid:<oracle_id> game:paper&unique=art&order=released&dir=desc` (search class, 2/s); paginated (175 per page), follow `next_page` (`Client.Printings` follows at most `MaxSearchPages` = 10 pages and only `next_page` URLs on the API host); a 404 means no results |
| Oldest paper printing of a name | `GET /cards/search?q=!"<name>" game:paper -is:oversized -border:gold -st:memorabilia&unique=prints&order=released&dir=asc` (search class, 2/s), first page only (`Client.OldestPrinting`, query from `OldestPrintingQuery`, pick by `PickOldest`: earliest `released_at`, then lowest collector number with the numeric prefix compared numerically, then set code; if that pick is stamped, the oldest unstamped printing in the same slice with the same front illustration wins). The name's inner whitespace is collapsed. Scryfall does **not** accept backslash escapes inside `!"…"` (checked 2027-01-01: `!"Kongming, \"Sleeping Dragon\""` gives 404); a name containing `"` is quoted with single quotes (`!'Kongming, "Sleeping Dragon"'` finds ptk 9); a name with both `"` and `'` is not searched (not found). A 404 gives `*NoPrintingError` (matches `ErrNotFound`) |
| Unstamped printing with the same art | `GET /cards/search?q=oracleid:<oracle_id> illustrationid:<front illustration_id> game:paper -is:datestamped -is:stamped -is:oversized -border:gold -st:memorabilia&unique=prints&order=released&dir=asc` (search class, 2/s), first page only (`Client.UnstampedPrinting(ctx, card)`; no request when the card is not stamped or lacks an oracle or front illustration id; results that are stamped or have another front illustration or oracle are dropped, then `PickOldest`; a 404 or no usable result means "no replacement"). `is:datestamped`, `is:stamped` and `illustrationid:` were verified live on 2027-01-01 (Arcane Adaptation pxln 46s -> xln 46; Archangel Avacyn psoi 5s -> soi 5 with the face-0 illustration id) |
| By name | `GET /cards/named?exact=<name>` or `?fuzzy=<name>`, optional `&set=<code>` |
| Errors | non-2xx returns an error object: `{"object":"error","status":404,"code":"not_found","details":"..."}` |

Identifier forms for `/cards/collection`: `{"id"}`, `{"mtgo_id"}`, `{"multiverse_id"}`,
`{"oracle_id"}`, `{"illustration_id"}`, `{"name"}`, `{"name","set"}`,
`{"set","collector_number"}`. Our CSV has set and collector number, so use that form.
`data` is not guaranteed to be in request order: match results back by
`set` + `collector_number` (case-insensitive). Scryfall matches collector numbers
case-sensitively; `Lookup` sends the original casing and retries uppercased on a miss.
The `{"name"}` form does not match full split names (`Fire // Ice` is not_found, `fire`
matches; checked 2027-01-01), which is why the oldest-printing lookup uses the exact-name
search (`!"fire"` finds Fire // Ice; lowercase and missing diacritics match, e.g.
`lim-dul the necromancer`). Verified picks: `sol ring` -> lea 269, `forest` -> lea 294
(lea 295 has the same date), `fire` -> apc 128.

## Stamped printings

A printing is stamped (`Card.IsStamped()`) when `promo_types` contains `datestamped`
(prerelease/release date in the art) or `stamped` (promo-pack planeswalker symbol in
the art); both show in the `art_crop` fallback. The user wants them avoided
everywhere (`docs/api.md`, "Stamped printings"): `pkg/resolver.Unstamp` runs one
batch `Lookup` of all rows with a printing, then `UnstampedPrinting` per distinct
stamped printing (sequential), and replaces those rows before the pipeline. Lookup
or search failures keep the row (warning), they never fail a card. Unstamped decks
cost no search. Scryfall's `unique=art` representatives and the oldest-printing pick
already prefer the unstamped set printing in the cases checked (ties on date go to
the lower collector number: `46` < `46p` < `46s`), so the main real-world source of
stamped printings is pinned rows (CSV, Moxfield `(PXLN) 46s`).

## Card fields for rendering (`render.Card`)

| Scryfall field | Use |
|---|---|
| `name` | Title (multi-face: `"Front // Back"`, use the face's `name`) |
| `mana_cost` | `ManaCost`, e.g. `{3}{W}{W}`; empty string for lands |
| `type_line` | `TypeLine`, with em dash U+2014 (`Creature — Elf Druid`, `Basic Land — Forest`; Wastes is just `Basic Land`; sagas `Enchantment — Saga`, `Enchantment Creature — Saga Knight`, `Enchantment Land — Urza's Saga`) |
| `oracle_text` | `OracleText`, current Oracle wording, `\n` between abilities, reminder text in parentheses; saga chapters as `I, II — ...` lines |
| `flavor_text` | `FlavorText`, from the printing; absent on many cards |
| `power`, `toughness` | strings (`*`, `1+*` occur); absent on non-creatures (creature sagas have them) |
| `loyalty` | `Loyalty` of planeswalkers (string, e.g. `3`, `X`) |
| `colors` | card colors in WUBRG letters; empty for lands and colorless |
| `color_identity` | used for land frames (`Adarkar Wastes`: `["U","W"]`) |
| `produced_mana` | mana a land can add (alternative signal for land colors) |
| `artist` | `Illus. <artist>` line |
| `keywords` | card-level keyword list; used for `Aftermath` (split cards fail) and `Daybound`/`Nightbound` (werewolf markers) |
| `border_color` | `black`, `borderless`, ...; card-level (no per-face value). `borderless` creature sagas get no top trim of their `art_crop` |
| `layout` | which layouts the renderer supports (see below) |
| `image_uris.art_crop` | fallback artwork when the user has none |

Not rendered, used by the web UI card edits (`pkg/api`): `oracle_id` (printings
search, same-card check on a printing switch; per face in `card_faces` when absent at
the top level), `illustration_id` (marks the current art in the printings list; per
face for double-faced cards), `set_name`, `released_at`, `image_uris.normal` (tile
image, per face for double-faced cards). `promo_types` (`Card.PromoTypes`) feeds
`IsStamped` (see "Stamped printings").

Example (7ed 253, verified 2026-12-31): Llanowar Elves, `{G}`,
`Creature — Elf Druid`, `{T}: Add {G}.`, flavor "Llanowar covers a million square
miles, ...", 1/1, colors `["G"]`, artist Jerry Tiritilli, layout `normal`,
frame `1997`.

Saga example (dom 21, verified 2027-01-01): History of Benalia, `{1}{W}{W}`,
`Enchantment — Saga`, layout `saga`, frame `2015`, Oracle text
`(As this Saga enters and after your draw step, add a lore counter. Sacrifice after III.)\nI, II — Create a 2/2 white Knight creature token with vigilance.\nIII — Knights you control get +2/+1 until end of turn.`,
`art_crop` 312 x 752 (portrait).

## Images

- `image_uris` (single-faced, also `split` and `saga`) or `card_faces[i].image_uris`
  (double-sided layouts): `small`, `normal`, `large` (672 x 936), `png` (745 x 1040),
  `art_crop`, `border_crop`.
- `art_crop` is a JPEG crop of the art only, only a few hundred pixels wide (size
  varies). It is upscaled into a 600 DPI art box, so it prints soft; prefer the user's
  own artwork and log which cards used the fallback.
- Split cards: one wide top-level `art_crop` with both halves' art side by side;
  `scryfall.SplitArtHalves` cuts it in the middle.
- Sagas: the `art_crop` is portrait (e.g. 312 x 752), matching the tall saga art box.
- Creature sagas (all are Final Fantasy "Summon" frames, FIN/FIC: 22 `saga` cards and
  8 transform back faces such as Ifrit, Warden of Inferno): the `art_crop` still
  contains printed parts - a full-width reminder strip at the top (about 13%) and the
  type line bar at the bottom (from about 88.7%). `scryfall.CreatureSagaArt(img,
  borderless)` cuts the top 14% unless `border_color` is `borderless` (those crops have
  no top strip) and keeps rows up to 87.5%. `IsCreatureSaga(typeLine)` = `Creature`
  before the em dash plus `render.IsSaga`. The pipeline applies it per face to the
  Scryfall fallback only, never to custom artwork. Measured on the real crops in
  `pkg/scryfall/testdata/artcrop/` (fin 36, fin 77, fin 133 back, fic 60, fin 359
  borderless); re-measure if Scryfall changes its crops.
- URLs carry a `?<timestamp>` cache buster; strip it for the cache key.
- The web UI's versions grid loads the `normal` images directly from the Scryfall CDN
  in the browser (URLs passed through by `GET .../printings`); the server does not
  download them.

## Layouts and faces

- `layout`: `normal`, `split`, `flip`, `transform`, `modal_dfc`, `meld`,
  `adventure`, `battle`, `reversible_card`, `token`, `double_faced_token`,
  `art_series`, `saga`, `class`, `planar`, ...
- `card_faces[]`: present for multi-face layouts, each with `name`, `mana_cost`,
  `type_line`, `oracle_text`, `flavor_text`, `power`, `toughness`, `loyalty`,
  `colors`, `artist` and, for physically double-sided layouts, per-face `image_uris`.
  Top-level `oracle_text` is then absent and a top-level `mana_cost` may be a combined
  `A // B` string; read each face. Split faces have no `colors`.
- **Needs a printed back:** `transform`, `modal_dfc`, `battle`, `reversible_card`,
  `double_faced_token` (`common.IsDoubleFacedLayout`). `meld` back halves are
  separate cards. **Single physical face** despite `//` in the name: `split`, `flip`,
  `adventure`. `saga` is single-faced. Do not infer it from `//` alone.
- Saga faces on DFCs: Scryfall reports them as `transform` (Fable of the
  Mirror-Breaker, the Kamigawa sagas, the praetors' backs, the Avatar legends); the
  face's type line has the `Saga` subtype.
- What the renderer supports (`scryfall.ToRenderFaces`):
  - `normal` (incl. planeswalkers and basic lands) and `saga` -> one `render.Card`
    (`ToRenderCard`);
  - `split` with exactly two halves (classic, fuse, Rooms) -> one card with `Halves`;
    `Aftermath` (keyword) and 3+ faces fail with `render.ErrUnsupported`;
  - `transform`, `modal_dfc` -> two cards (front, back) with `render.Face`; a face
    whose type line has `Battle`, `Class` or `Case` fails the whole card;
  - every other layout fails with `render.ErrUnsupported` and shows up in the summary.
  Dungeons, attractions and sticker sheets have layout `normal` and currently render
  as normal cards (backlog #65).

## Cache (`pkg/scryfall/lookup.go`, `search.go`, `oldest.go`, `unstamped.go`, `client.go`)

- Card JSON: one file per printing under the cache dir
  (`os.UserCacheDir()/cardconjurer-automation/scryfall` by default), fresh for 7 days
  (`DefaultCardTTL`), then refetched; an expired entry is served as stale when the
  refetch fails (offline, 429, 5xx). Images are kept until deleted, keyed by URL
  without the `?timestamp`.
- The cache stores our `Card` struct, not Scryfall's raw response, so it is versioned:
  `{"cc_cache_version": 4, "card": {...}}` (`cacheEntryVersion`; version 2 added
  `border_color`, version 3 added `oracle_id`, `illustration_id`, `set_name`,
  `released_at` and per-face `oracle_id` / `illustration_id`, version 4 added
  `promo_types` for stamped printings). Bump the version whenever code starts relying
  on a newly added `Card` field, and keep the previous version as a stale fallback.
  Old unversioned entries (a bare `Card`) and version-3 entries count as expired
  (refetched, rewritten as the current version) but are still served as stale when
  Scryfall is unreachable (a version-3 card then counts as unstamped). Entries of any
  other version (incl. version 2), corrupt files, `card: null` and entries for the
  wrong printing are plain misses (no stale use). Outdated entries log at Debug,
  corrupt ones at Warn.
- Printings searches: one file per oracle id under `<cache>/search/<oracle_id>.json`
  (`{"cc_cache_version": 4, "cards": [...]}`), same version and 7-day TTL as card
  JSON, served stale when a refetch fails (not after a cancellation); version-3
  entries count as expired but are served stale the same way; other versions and
  corrupt files are misses.
- Oldest-printing searches: one file per normalized name (`NormalizeName`: lowercase,
  trimmed, inner whitespace collapsed) under
  `<cache>/oldest/<safe name, max 80 bytes>-<sha256 prefix>.json`
  (`{"cc_cache_version": 4, "name": "<normalized>", "card": {...}}`), same version,
  TTL and stale rules as the printings search; an entry whose `name` differs is a miss.
- Unstamped-printing searches: one file per front illustration id under
  `<cache>/unstamped/<safe illustration id>.json`
  (`{"cc_cache_version": 4, "illustration_id": "...", "oracle_id": "...", "card": {...}|null}`;
  `card: null` caches "no replacement"), same TTL and stale rules (never after a
  cancellation); another version, illustration or oracle id is a miss. Only a 404
  is cached as "none"; other errors are not cached.
- Writes are atomic and run under per-key locks.

## How it fits this project

- Phase 2 of `docs/design-renderer.md`: `pkg/scryfall` resolves every decklist row
  via `/cards/collection` in batches of 75 (at most 2 requests per second), caches the
  JSON on disk, maps it to `render.Card`, and fetches `art_crop` when no custom
  artwork exists. `not_found` rows are reported with their CSV line.
- Name-list decklists (`docs/api.md`, "Decklist formats"): rows without set and number
  are resolved first by `pkg/resolver.Resolve` with `Client.OldestPrinting`, one search
  per distinct front name, sequentially (about 50 s for a new 100-card deck, cached
  afterwards); `Resolve` then runs the stamp step (`Unstamp`) on all rows; then they
  go through the batch lookup like CSV rows.
- Stamped printings of CSV rows are replaced by `pkg/resolver.Unstamp` before the
  pipeline (CLI: filtered rows, in memory only; web: all rows, replaced rows rewritten
  in `<project>.csv`), and on a printing switch in the card modal (`pkg/api`).
- The web UI's card modal lists a card's paper printings with distinct art
  (`Client.Printings(ctx, oracleID)`, part of the `Source` interface) and can switch
  a card to one of them (`docs/api.md`, "Card edits").
- Keep the client behind an interface so unit tests use a fake (fakes implement
  `Lookup`, `ArtCrop`, `Printings`, `OldestPrinting` and `UnstampedPrinting`;
  `resolver.Finder` needs `OldestPrinting`, `Lookup` and `UnstampedPrinting`); record
  the JSON for the renderer fixtures (Llanowar Elves, Serra Angel, Wrath of God,
  Prodigal Sorcerer, Lightning Helix, Adarkar Wastes, Forest, Island, Wastes) in
  `testdata/`. Saga and DFC fixtures are Go literals in the tests; real creature-saga
  `art_crop`s live in `testdata/artcrop/` (provided by the user, not modified by
  agents). New fixtures are downloaded into `.tmp/<task>/` first and then written
  (trimmed) into `testdata/`; binary files are copied by the user.

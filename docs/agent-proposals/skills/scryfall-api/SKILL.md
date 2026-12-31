---
name: scryfall-api
description: Scryfall REST API for Magic card data - required headers, hard rate limits, exact printings by set and collector number, batch lookup via /cards/collection, card fields needed to render a card (oracle text, flavor, colors, color identity, artist), art_crop images, double-faced layouts and card_faces, caching and fixtures. Use when resolving or validating decklist printings, building or changing pkg/scryfall, mapping Scryfall data to render.Card, fetching artwork, or adding any code that calls api.scryfall.com.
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
  429 with backoff, and never retry in a tight loop.
- Cache responses for at least 24 hours (e.g. JSON files keyed by
  `<set>/<collector_number>`, and downloaded images by URL path). For large lookups use
  the bulk data files instead.
- Data use: do not repackage or proxy Scryfall data; it must add value (rendering
  proxies for personal use from it does).
- Unit tests never call the API: recorded responses live in `testdata/` and are
  served by a fake or `httptest.Server`. Live calls only when the user asked, 1-3
  cards.

## Useful endpoints

| Need | Endpoint |
|---|---|
| Exact printing | `GET /cards/{set}/{collector_number}` (set code lowercase; collector numbers may contain letters, `-`, `★`, e.g. `124p`, `SNC-51` for `plst`; URL-escape the path segment) |
| Batch of printings | `POST /cards/collection` with `{"identifiers":[{"set":"7ed","collector_number":"253"}, ...]}`; max 75 identifiers per request; response has `data` (found cards) and `not_found` (unmatched identifiers) |
| By name | `GET /cards/named?exact=<name>` or `?fuzzy=<name>`, optional `&set=<code>` |
| Errors | non-2xx returns an error object: `{"object":"error","status":404,"code":"not_found","details":"..."}` |

Identifier forms for `/cards/collection`: `{"id"}`, `{"mtgo_id"}`, `{"multiverse_id"}`,
`{"oracle_id"}`, `{"illustration_id"}`, `{"name"}`, `{"name","set"}`,
`{"set","collector_number"}`. Our CSV has set and collector number, so use that form.
`data` is not guaranteed to be in request order: match results back by
`set` + `collector_number` (case-insensitive).

## Card fields for rendering (`render.Card`)

| Scryfall field | Use |
|---|---|
| `name` | Title (multi-face: `"Front // Back"`, use the face's `name`) |
| `mana_cost` | `ManaCost`, e.g. `{3}{W}{W}`; empty string for lands |
| `type_line` | `TypeLine`, with em dash U+2014 (`Creature — Elf Druid`, `Basic Land — Forest`; Wastes is just `Basic Land`) |
| `oracle_text` | `OracleText`, current Oracle wording, `\n` between abilities, reminder text in parentheses |
| `flavor_text` | `FlavorText`, from the printing; absent on many cards |
| `power`, `toughness` | strings (`*`, `1+*` occur); absent on non-creatures |
| `colors` | card colors in WUBRG letters; empty for lands and colorless |
| `color_identity` | used for land frames (`Adarkar Wastes`: `["U","W"]`) |
| `produced_mana` | mana a land can add (alternative signal for land colors) |
| `artist` | `Illus. <artist>` line |
| `layout` | which layouts the renderer supports (see below) |
| `image_uris.art_crop` | fallback artwork when the user has none |

Example (7ed 253, verified 2026-12-31): Llanowar Elves, `{G}`,
`Creature — Elf Druid`, `{T}: Add {G}.`, flavor "Llanowar covers a million square
miles, ...", 1/1, colors `["G"]`, artist Jerry Tiritilli, layout `normal`,
frame `1997`.

## Images

- `image_uris` (single-faced) or `card_faces[i].image_uris` (double-sided layouts):
  `small`, `normal`, `large` (672 x 936), `png` (745 x 1040), `art_crop`, `border_crop`.
- `art_crop` is a JPEG crop of the art only, only a few hundred pixels wide (size
  varies). It is upscaled into a 600 DPI art box, so it prints soft; prefer the user's
  own artwork and log which cards used the fallback.
- URLs carry a `?<timestamp>` cache buster; strip it for the cache key.

## Layouts and faces

- `layout`: `normal`, `split`, `flip`, `transform`, `modal_dfc`, `meld`,
  `adventure`, `battle`, `reversible_card`, `token`, `double_faced_token`,
  `art_series`, `saga`, `class`, `planar`, ...
- `card_faces[]`: present for multi-face layouts, each with `name`, `mana_cost`,
  `type_line`, `oracle_text`, `flavor_text`, `power`, `toughness`, `colors`,
  `artist` and, for physically double-sided layouts, per-face `image_uris`. Top-level
  `oracle_text` is then absent and a top-level `mana_cost` may be a combined
  `A // B` string; read each face.
- **Needs a printed back:** `transform`, `modal_dfc`, `battle`, `reversible_card`,
  `double_faced_token` (`common.IsDoubleFacedLayout`). `meld` back halves are
  separate cards. **Single physical face** despite `//` in the name: `split`, `flip`,
  `adventure`. Do not infer it from `//` alone.
- The native renderer currently supports `normal` only (plus basic lands); every other
  layout must fail clearly with `render.ErrUnsupported` and show up in the summary.

## How it fits this project

- Phase 2 of `docs/design-renderer.md`: `pkg/scryfall` resolves every decklist row
  via `/cards/collection` in batches of 75 (at most 2 requests per second), caches the
  JSON on disk, maps it to `render.Card`, and fetches `art_crop` when no custom
  artwork exists. `not_found` rows are reported with their CSV line.
- Keep the client behind an interface so unit tests use a fake; record the JSON for
  the renderer fixtures (Llanowar Elves, Serra Angel, Wrath of God, Prodigal Sorcerer,
  Lightning Helix, Adarkar Wastes, Forest, Island, Wastes) in `testdata/`.

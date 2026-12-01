---
name: scryfall-api
description: Scryfall REST API for Magic card data - required headers, hard rate limits, looking up exact printings by set and collector number, batch lookup via /cards/collection, double-faced card layouts and card_faces, and caching rules. Use when validating decklists before rendering, resolving printings or back faces, or adding any code that calls api.scryfall.com.
---

# Scryfall API

Base URL `https://api.scryfall.com`. Docs: https://scryfall.com/docs/api.
Headers and rate limits below were verified against the docs on 2026-12-01.

## Rules (mandatory)

- Every request sends `User-Agent: cardconjurer-automation/<version>` and
  `Accept: application/json`. Never let the HTTP library pick the User-Agent.
- Hard rate limits:
  - `/cards/search`, `/cards/named`, `/cards/random`, `/cards/collection`: **2 per second** (500 ms).
  - `/cards/manifest`: 10 per minute.
  - All other endpoints (e.g. `/cards/{set}/{number}`): 10 per second (100 ms).
  - Image files on `*.scryfall.io` have no rate limit.
- HTTP 429 blocks the client for 30 seconds; repeated abuse gets the app banned. Use
  a shared rate limiter (e.g. `golang.org/x/time/rate`) per endpoint class, honor
  429 with backoff, and never retry in a tight loop.
- Cache responses for at least 24 hours (e.g. a JSON cache keyed by
  `set/collector_number`). For large lookups, use the bulk data files instead.
- Data use: do not repackage or proxy Scryfall data; it must add value (validation
  before rendering does).

## Useful endpoints

| Need | Endpoint |
|---|---|
| Exact printing | `GET /cards/{set}/{collector_number}` (set code lowercase; collector numbers may contain letters, `-`, `★`, e.g. `124p`, `SNC-51` for `plst`) |
| Batch of printings | `POST /cards/collection` with `{"identifiers":[{"set":"lci","collector_number":"135"}, ...]}`; max 75 identifiers per request; response has `data` (found cards) and `not_found` (unmatched identifiers) |
| By name | `GET /cards/named?exact=<name>` or `?fuzzy=<name>`, optional `&set=<code>` |
| Errors | non-2xx returns an error object: `{"object":"error","status":404,"code":"not_found","details":"..."}` |

Identifier forms for `/cards/collection`: `{"id"}`, `{"mtgo_id"}`, `{"multiverse_id"}`,
`{"oracle_id"}`, `{"illustration_id"}`, `{"name"}`, `{"name","set"}`,
`{"set","collector_number"}`. Our CSV has set and collector number, so use that form.

## Card object fields we care about

- `name` (double-faced cards: `"Front // Back"`), `set`, `collector_number`, `lang`.
- `layout`: `normal`, `split`, `flip`, `transform`, `modal_dfc`, `meld`,
  `adventure`, `battle`, `reversible_card`, `token`, `double_faced_token`, `art_series`, ...
- `card_faces[]`: present for multi-face layouts, each with `name`, `mana_cost`,
  `type_line`, `oracle_text` and, for physically double-sided layouts
  (`transform`, `modal_dfc`, `battle`, `reversible_card`, `double_faced_token`),
  per-face `image_uris`.
- **Needs a printed back:** `transform`, `modal_dfc`, `battle`, `reversible_card`,
  `double_faced_token`. `meld` back halves are separate cards.
  **Single physical face** despite `//` in the name: `split`, `flip`, `adventure`.
  Use this to decide whether a card needs a `<backs>` entry in the MPC order
  (see the `mpc-autofill-xml` skill). Do not infer it from `//` alone.

## How it fits this project

- Pre-flight validation (before any Chrome starts): resolve every CSV row via
  `/cards/collection` in batches of 75, 2 requests per second at most. Report
  `not_found` rows and name mismatches to the user, and classify each card as
  single- or double-faced.
- Keep the Scryfall client behind an interface so unit tests use a fake; put recorded
  JSON responses in `testdata/`. Never hit the live API in unit tests.

// Package scryfall is a small Scryfall API client for cardconjurer-automation. It
// resolves decklist printings (set + collector number) through POST /cards/collection,
// caches the card JSON and the art_crop images on disk, and maps cards to render.Card.
//
// Scryfall etiquette (https://scryfall.com/docs/api/rate-limits) is built in:
//
//   - Every request, API and image, sends an explicit User-Agent
//     ("cardconjurer-automation/<version>"); API requests also send
//     "Accept: application/json". net/http never picks the User-Agent.
//   - Rate limits are enforced client-wide by per-endpoint-class limiters shared by all
//     goroutines: /cards/search, /cards/named, /cards/random and /cards/collection get
//     2 requests per second (500 ms), every other API endpoint 10 per second (100 ms).
//     Image files on *.scryfall.io have no documented limit and are not rate-limited
//     here: only the ImageConcurrency bound applies. A 429 from the image host is
//     returned as an error and does not trigger the API pause. Redirect targets are
//     re-validated (https on scryfall.io only).
//   - HTTP 429 blocks the client for at least 30 seconds (longer if Retry-After says
//     so, up to DefaultMaxBlockWait; a longer block fails requests immediately with
//     ErrRateLimited, still without sending anything early). The block pauses ALL API
//     requests of the client. Lookup stops requesting further chunks after a 429 and
//     callers must not loop on LookupResult.Failed; retry later. A request is retried at most
//     twice after a 429; 5xx and transport errors are retried at most twice with
//     backoff; other 4xx are never retried. Waiting always respects the context.
//   - Card JSON is cached for 7 days by default (Scryfall requires at least 24 h);
//     images are kept forever, keyed by URL path without the "?<timestamp>" query.
//     When a refetch of a stale entry fails, the stale entry is used and a warning is
//     logged.
//
// The cache lives in os.UserCacheDir()/cardconjurer-automation/scryfall by default and is
// shared by all projects.
package scryfall

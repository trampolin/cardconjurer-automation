# Backlog

Known issues found in the initial project review (2026-12-01). Line numbers refer to
that state of the code and may drift. Severity: H = high, M = medium, L = low.

## Direction change (2026-12-31)

The chromedp automation of cardconjurer.app is being replaced by a native Go renderer
for the 7th edition frame, then print-ready PDF sheets. See `docs/design-renderer.md`
for decisions and phases.

| Phase | Status |
|---|---|
| 0. Setup: CardConjurer assets in `pkg/render/assets/`, reference JS in `docs/reference/cardconjurer/` | done |
| 1. Spike `pkg/render` with golden images | done (2026-12-31), review fix rounds 1-2 applied |
| 2. Scryfall client, art fallback, CLI wiring | in progress: `pkg/scryfall` client (lookup, cache, rate limit, `art_crop`, mapping to `render.Card`); art fallback and CLI wiring not started |
| 3. Remove `pkg/cardconjurer`, chromedp, `--base-url`, `--headless` | not started |
| 4. Fidelity iterations | not started |
| 5. PDF sheets (`pkg/sheet`) | not started |
| 6. More layouts (DFC, split, adventure, hybrid, planeswalker, set symbol) | not started |

All items in "Core pipeline (Go)" below except #28 and #34 are about the chromedp
automation and become obsolete in phase 3; they are not worth fixing any more.

## Renderer (`pkg/render`)

| # | Sev | Issue | Where |
|---|---|---|---|
| 38 | L | Basic-land detection checks the words before the separator only when there is no separator: `Basic Legendary Land — Forest` counts as basic (no real card has this). `Basic Land — ` with an empty subtype is not basic. Matching is case-sensitive (fine for Scryfall data). | `pkg/render/basic.go:29-57` |
| 39 | L | Two-color land rules box uses a soft 40-60% ramp because CardConjurer's `maskRightHalf.png` was not copied. Accepted by the user; revisit only if a hard split is wanted. | `pkg/render` (right-half mask) |
| 40 | L | Old-style tap symbol is drawn at the modern symbol's size and looks small in rules text (Prodigal Sorcerer golden). Ask the user after the first real-art review. | `pkg/render/draw.go`, `richtext.go` |
| 41 | L | Artist line was moved to y=1888/2100, size 0.023 (CardConjurer: 1908/2100, 0.0267) to avoid touching the bottom line; both lines still sit very close. | `pkg/render/geometry.go` |
| 42 | L | `WithDarkTextOnWhite` affects frame letter `w` only. Artifact (`a`, light grey) cards probably have the same readability problem in print; consider extending the option when artifacts are reviewed. | `pkg/render/render.go`, `card.go` |
| 43 | L | Unused land frame variants (`lAlliances`, `lMirage`, ...) are embedded and add to the binary size. Keep if a land-style option is planned, otherwise drop from `go:embed`. | `pkg/render/assets.go` |
| 44 | L | No `Warm()`/preload for the asset caches; the first card of each frame pays the decode/rasterize cost. Consider for the phase-2 worker pool. | `pkg/render/assets.go` |
| 45 | L | Basic-land glyph fill colors for W/U/B/R/C were picked by the backend from the land frames, only Forest (G) was compared with a real 7ED card. Check against real 7ED Plains/Island/Swamp/Mountain scans. The unused `assets/symbols/old/old{w,u,b,r,g}.svg` can be deleted. | `pkg/render/basic.go` (`basicGlyphColors`) |
| 46 | L | Outdated comment: `CardStem` "is the MPC <id>", but `pkg/mpc` writes the absolute PNG path as `<id>` (`mpc.go:123`). Fix the comment. | `pkg/common/naming.go:94-95` |

## Scryfall client (`pkg/scryfall`)

Added 2026-12-31 (reviewed, two fix rounds). Not wired into the CLI yet (rest of phase 2).

| # | Sev | Issue | Where |
|---|---|---|---|
| 47 | L | The unlock func returned by `keyLocks.lock` is not idempotent: a second call can steal another holder's token or block, and drives the refcount negative. Latent (the only caller uses `defer unlock()` once). Wrap it in `sync.Once`. | `pkg/scryfall/lookup.go` (`keyLocks`) |
| 48 | L | Accepted: a goroutine that already passed `waitUnblocked` can still send one request right after another goroutine got a 429 (at most one or two extra requests under the 2/s and 10/s limiters). Closing it fully needs serialized requests. Add a comment saying it is accepted. Also comment why the 429 block uses `time.Now()` and not the cache clock `c.now`. | `pkg/scryfall/client.go` (`doAPI`, `setBlocked`) |
| 49 | L | Test files are named after review rounds (`fix_test.go`, `probe_test.go`, `probe3_test.go`, `round2_test.go`, `edge_test.go`). Rename by topic (e.g. `ratelimit_test.go`, `keylocks_test.go`, `lookup_test.go`, `artcrop_test.go`) when the package is next touched. | `pkg/scryfall/*_test.go` |
| 50 | L | `DefaultUserAgent` is `cardconjurer-automation/0.1`; the CLI should set `Config.UserAgent` to the real build version when it wires the client. | `pkg/scryfall/client.go` |
| 51 | L | Things the CLI wiring must handle: share one `Client` across all workers (limiters and the 429 block are per client); map rows with `LookupResult.For` (`ErrNotFound` -> CSV-line error, `Failed` -> retry later, never in a loop); `ToRenderCard` returns `render.ErrUnsupported` for non-`normal` layouts (summary); `ArtCrop` errors for multi-face cards; stale cache entries are served silently on chunk failure; log which cards used the `art_crop` fallback (low resolution). | `main.go` (future) |

## Core pipeline (Go)

| # | Sev | Issue | Where |
|---|---|---|---|
| 20 | M | Ctrl+C handling (#8 fix) is unit-tested with fake processors only. Not verified with real Chrome: that a graceful stop lets the in-flight card finish and a hard stop (second Ctrl+C) aborts chromedp, closes Chrome and removes the worker temp dir without hanging in `cancelAlloc`. Needs a manual run by the human (agents cannot send signals). | `main.go`, `pkg/cardconjurer/cardconjurer.go`, `workspace.go` |
| 25 | L | Each render step now waits for the canvas to stay unchanged for 750 ms after the import, the margin and the artwork. The live integration run went from about 29 s to about 41 s for 4 cards. Consider a page-state signal for frame images, or a shorter quiet period, if throughput matters. Frame and set-symbol images that load later than 750 ms after the art are still guarded only by the quiet period. | `pkg/cardconjurer/page_helpers.go` |
| 27 | L | `--skip-existing`: when both face files of a " // " card already exist, the back is trusted from disk (`HasBack=true`, Info log) without checking the layout. A stray back PNG for a split/adventure card would be put in `<backs>`. | `pkg/cardconjurer/faces.go` (`planCard`), `worker.go` |
| 28 | L | MPC golden files contain `/abs/cards/...` built with `filepath.Join`; the tests would fail on Windows. | `pkg/mpc/testdata`, `xml_order_test.go` |
| 29 | L | `--skip-existing` re-imports every split/adventure/flip " // " card (including 3+ face names since #14) on each run to learn again that it has no back (no back file ever exists). One extra page import per such card per run. Could be cached (e.g. a marker file). | `pkg/cardconjurer/faces.go` (`planCard`), `worker.go:109-117` |
| 30 | L | Cards with `NameBack` search the exact `"<front> // <back>"`. If the decklist's back name differs from Scryfall's (typo, flavor name), the import finds nothing and the card fails, where a front-only search would have found it. Consider a front-only fallback search when no printing matches. | `pkg/cardconjurer/page_helpers.go` (`importSearchName`), `load_card.go` |
| 31 | L | The back-face layout pre-check in `loadCard` (`checkBackLayout`: non-DFC layout -> `errNotDoubleFaced`, unreadable layout -> explicit error) is unit-tested only; it was added after the last live run and has not run against cardconjurer.app. | `pkg/cardconjurer/load_card.go` (`checkBackLayout`) |
| 32 | L | The comment above `chromedp.Flag("headless", ...)` ("already enables headless; this sets it explicitly") is misleading: the flag overrides the default, and `hide-scrollbars`/`mute-audio` from the defaults stay on in both modes. `--headless` is verified only with 1 worker and 1 card (`TestIntegrationHeadless`), not with 2 workers or through the CLI. | `pkg/cardconjurer/browser.go:23` |
| 33 | L | Names with 3+ faces (#14 fix) search CardConjurer with the full name (e.g. `Who // What // When // Where // Why`). Unit-tested only; not verified live that CardConjurer/Scryfall finds the printing and that `selectFaceOption` picks the first face. | `pkg/decklist_parser`, `pkg/cardconjurer/page_helpers.go` (`importSearchName`) |
| 34 | L | `SanitizeToken` drops punctuation, so distinct collector numbers such as `12` and `1-2` (or `1a` and `1-a`), and The List's `DOM-130` style numbers vs. `dom130`, give the same `CardStem`; the later card overwrites the earlier file. Pinned in `TestStemCollisionOnPunctuatedCollector`. Map `-` to a kept character or reject duplicate stems in the parser. Also `SanitizeProjectName` drops `.` and `/` instead of mapping them to `_` (`My Deck/../x` gives `my_deckx`); safe but can merge names. `Card.Name` keeps the raw untrimmed column (display only, `GetFullName`). | `pkg/common/naming.go` (`SanitizeToken`), `pkg/decklist_parser` |
| 35 | L | The narrowed import search (#26 fix) types `<name>%20set:<set>%20cn:<collector>` into `#import-name`, relying on CardConjurer putting the value into the Scryfall URL unencoded (`creator-23.js` `fetchScryfallData`; only spaces -> `_`). If CardConjurer starts encoding the input, every narrowed search returns nothing and all cards fall back to the plain search (#26 regresses silently, apart from the Info log `search: plain`). Verified live only for plain ASCII names and collectors (`lea 288`, `plst SNC-51`, a DFC, a split card). Not verified live: `★` collectors (non-ASCII in the unencoded URL), names with `&`, `#`, `+`, `%` (escaped by `escapeSearchPart`), and the leading-zero collector fallback (`07` vs `7`, unit-tested only). | `pkg/cardconjurer/page_helpers.go` (`importSearchText`, `escapeSearchPart`, `resolvePrinting`) |
| 36 | L | Search completion is detected by a JS hook that wraps `XMLHttpRequest.prototype.open/send` for `api.scryfall.com/cards/search` and counts started/finished requests (`window.__ccSearchStarted/__ccSearchDone`). It is re-injected before each search; a search XHR started before the hook exists (e.g. right after a page reload) is invisible to it. The hook depends on CardConjurer using XHR (not `fetch`) for the search. | `pkg/cardconjurer/load_card.go` (`searchHookJS`, `searchImportOptions`) |
| 37 | L | Search-wait hardening (review findings, not observed live): (a) `pollBounded` turns any non-parent-context `chromedp.Run` error (JS exception, detached target) into a timeout, so the card fails with "not triggered" / "did not finish within 10s" and the real cause is lost; return the error unless it is the poll deadline. (b) `searchHookJS` counts `started` before `send.apply`; if `send` throws, or a pending XHR is re-`open`ed, `loadend` never fires and every later card on that page fails with "previous import search did not finish" (wrap `send` in try/catch and count it as done). (c) If one Tab ever fired two searches, options could be read between the first `loadend` and the second `send`; a short re-check that the counters are unchanged would close it. The "still in flight" path has no live coverage. | `pkg/cardconjurer/load_card.go` (`pollBounded`, `searchHookJS`) |

## Web UI

Status: scaffold only.

- Backend: `serve()` commented out (`main.go:66`) because `ListenAndServe` blocks the CLI.
  Only `/api/hello`; `api.New` gets `nil`. Static path is relative to the CWD. No endpoints
  for decklist/artwork upload, job start, progress, or result download.
- Frontend: toolbar plus a 2-step stepper. Step 1 is a single "Moxfield or Archidekt link"
  field with only a `required` check; form not wired to the stepper. No HTTP service.
  `frontend/dist` is a stale starter build. Test config uses a different Material theme
  (`cyan-orange`) than the build (`azure-blue`). Wizard and base-layout specs are still
  generator defaults (`should create` only).
- `npm run build` warns: initial bundle 505 kB exceeds the 500 kB budget (with only
  a scaffold). Revisit budget or lazy-load routes once real features land.
- Prerequisite in the core: `CardConjurer` is one-shot with no job or progress concept
  and uses CWD-relative paths. (The `~/Downloads` dependency is gone: each worker
  downloads into its own temp dir. Headless Chrome is available via
  `Config.Headless` / `--headless`, verified live with 1 worker and 1 card only.)
- Open decision: URL import from Moxfield/Archidekt (unofficial APIs) vs CSV upload only.

## Housekeeping

- No root README (CSV format, flags incl. `--cardback`, base URL undocumented).
- `requirements.txt` is a leftover from the deleted Python version; `.gitignore` is the
  Python template.
- Local `port-to-go` branch is stale; `main` lacks the web UI work.
- Go unit tests exist for `pkg/decklist_parser`, `pkg/mpc`, `pkg/common` (naming) and
  the pure parts of `pkg/cardconjurer` (workspace cleanup, download tracking, file
  move, printing match, page JS helpers); none for the chromedp steps themselves,
  `pkg/api` or `main.go`. The opt-in live tests in `pkg/cardconjurer/integration*_test.go`
  (8 cards in total, at most 2 workers) cover rendering, per-worker downloads, naming,
  temp-dir cleanup, distinct output for two printings with different illustrations,
  failure on an unknown printing, an artwork upload, a double-faced card plus a
  split card (`integration_dfc_test.go`), and the narrowed search for an old
  printing of a common name plus a The List printing (`integration_search_test.go`).
  They do not cover
  failed/cancelled downloads. The artwork test only checks that a valid PNG is
  produced, not that the custom art is visible.
- Skill notes: the details previously listed here (parser rules after #12/#14/#19,
  downloads and lifecycle after #1-#3, printing match and canvas waits after #4/#6,
  MPC order after #7/#9, CLI flags after #10, artwork lookup after #11, import search
  after #24/#26) are now in the staged skills in `docs/agent-proposals/skills/`.
- Agent config and skills: proposed native V2 replacements for `opencode.json`,
  `.opencode/agents/*.md` and all `.opencode/skills/*/SKILL.md` (plus a new
  `render-7ed` skill) are staged in `docs/agent-proposals/` (2026-12-31; agent files
  reviewed). They fix the protection gap (agent allows overriding global denies for
  `pkg/render/assets/`), pin Playwright MCP, deny Code Mode for subagents, update the
  prompts for the native renderer, and bring every skill up to date with the code
  (the per-fix skill notes that used to be listed here are folded into them). Copy
  them over (see its README), then remove this item and the outdated notes below.
  The tester's "Permission denied: shell" in two sessions (2026-12-31) is unexplained.
- Agent config: `@playwright/mcp@latest` is unpinned (pin to a tested version).
  Unverified whether opencode's shell scanner treats `>` redirects as separate
  resources or strips `VAR=value` prefixes before matching. Config still uses V1
  `permission` syntax (V2 is `permissions` arrays). `npm start` cannot be run by
  agents (long-running), so e2e needs the human to start the dev servers.
- Agent config, design limits (accepted): backend and tester can write `*_test.go`
  and run `go test`, so they can always execute arbitrary code through a test; the
  shell allowlist limits accidents, not a malicious agent. `gofmt -w` (backend) and
  `ls` accept paths outside the repo. `CC_BASE_URL=*` is `ask` for any command
  after the prefix, so read the full command before approving. Git denies for
  outside paths (` /`, ` ~`, `../`, `$`) are pattern-based and best effort (e.g. a
  symlink inside the repo pointing outside is not caught).

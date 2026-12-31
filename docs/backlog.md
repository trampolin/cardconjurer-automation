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
| 2. Scryfall client, art fallback, CLI wiring | not started |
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
- `go.mod` marks chi/cors as indirect (`go mod tidy`).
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
- Skill `decklist-formats` (lines 10-13) still describes the old parser ("No header
  expected; rows whose first column is not an integer are skipped"). Since #12 was
  fixed: optional header in the first row only, UTF-8 BOM stripped, later bad counts
  or counts < 1 fail with file and line number. Agents cannot edit skills; update by
  hand. Since #14/#19 were fixed (2026-12-30), the skill should also say: name, set and
  collector are trimmed; an empty name, face, set or collector (or a set/collector
  that `common.SanitizeToken` reduces to empty, e.g. `-`) fails with file and line;
  names with 3+ faces are accepted (`NameFront` = first face, `NameBack` = remaining
  faces joined with `" // "`, so CardConjurer searches the full name; all such cards
  are split cards and render front only). The project name is
  `common.SanitizeProjectName(<csv stem>)` (transliterated, fallback `project`).
- Skills `cardconjurer-ui` and `mpc-autofill-xml` are outdated since #1-#3 were fixed
  (2026-12-30). Update by hand: downloads now use
  `browser.SetDownloadBehavior(AllowAndName).WithDownloadPath(<tmp>/cardconjurer-workerN-*/downloads).WithEventsEnabled(true)`;
  `saveCard` waits for `EventDownloadProgress` `completed` for the GUID from
  `EventDownloadWillBegin` (30 s timeout) and moves the file atomically to
  `<OutputCardsFolder>/<project>_<name>_<set>_<collector>.png` (`common.CardFileName`);
  `browserSession.close()` runs `chromedp.Cancel` -> ctx cancel -> allocator cancel ->
  `os.RemoveAll` of the `os.MkdirTemp` dir. MPC `<id>` is `common.CardStem`
  (`name_set_collector`), `<name>` is `common.CardFileName`.
  Since #4/#6 were fixed (2026-12-30), `cardconjurer-ui` should also say:
  - The printing is chosen by parsing the trailing `(SET #num)` of the
    `#import-index` option text. The code sets `.value` and dispatches a `change`
    event, because the inline `onchange="changeCardIndex();"` handler does not fire
    on a plain value set. A missing printing fails the card (`ErrPrintingNotFound`).
  - Import, margin and artwork each wrap their action in `waitForCanvasChange`.
    It takes an in-page 64x90 FNV-1a fingerprint of `#previewCanvas`, waits for the
    fingerprint to change, then waits until it is stable for 750 ms and `art.complete`
    is true (`art` is read with a `typeof art !== 'undefined'` guard, not `window.art`,
    since 2026-12-30).
  - Two printings that share a Scryfall `illustration_id` render identically
    (Seventh frame, set symbol removed).
  The backend agent also reported that it could not read the `cardconjurer-ui` skill
  file in fix round 2; check its path.
  Since #7/#9 were fixed (2026-12-30), both skills are further outdated:
  - `mpc-autofill-xml`: the "Implications" section is now implemented. Root `<order>`,
    one `<card>` per distinct image with slot lists in decklist order, `<id>` =
    absolute PNG path plus `<sourceType>Local File</sourceType>`, stock
    `(S30) Standard Smooth`, quantity > 612 keeps the real quantity with bracket
    612 and a warning, DFC backs in `<backs>` with the front's slots, optional
    `<cardback>` from `--cardback`.
  - `cardconjurer-ui`: CardConjurer lists one `#import-index` option per face (same
    `(SET #num)`), and `scryfallCard[index].layout` holds the Scryfall layout. Cards
    with `NameBack` search `"<front> // <back>"`; the face is picked by name
    (`selectFaceOption`). Backs are rendered only for `transform`, `modal_dfc`,
    `double_faced_token`, `reversible_card`, `battle`, into
    `<project>_<back>_<set>_<collector>.png`, with artwork `<artworks>/<back name>.png`.
    Skip-existing works per face.
  Since #10 was fixed (2026-12-30), `cardconjurer-ui` should also say: `--base-url`
  defaults to `https://cardconjurer.app/`; `--headless` (default off) sets
  `Config.Headless`, which overrides chromedp's default headless flag and adds
  `WindowSize(1920, 1080)` in headless mode only.
  Since #11 was fixed (2026-12-30), `cardconjurer-ui` should also say: the import
  tab is opened once (`openTab("import", "#import-name", "#autoFrame")`). Artwork
  is resolved by `findArtwork` before the `art` tab is opened (faces without
  artwork skip the tab): `<artworks>/<face name>.png` wins, otherwise the single
  `.png` (any case) whose `SanitizeName(stem)` equals `SanitizeName(face name)`
  (e.g. `sol_ring.png`, `Urza’s Tower.png`); several sanitized matches fail the
  card; non-Latin names need the exact file. Skill line 54 ("`<front name>.png`")
  is outdated.
  Since #24/#26 were fixed (2026-12-30), `cardconjurer-ui` should also say:
  - CardConjurer (`js/creator-23.js`, `importChanged` -> `fetchScryfallData`) puts
    the `#import-name` value into
    `https://api.scryfall.com/cards/search?order=released&include_extras=true&unique=prints&q=name%3D<value>%20lang%3Den`
    unencoded (only spaces -> `_`) and uses only the first result page (175 cards).
    With Import All Prints checked a 404 changes nothing (no options, no alert).
    `importCard` replaces `#import-index` with one option per face,
    `<name> (<SET> #<collector>)`, `value` = index into the response, then calls
    `changeCardIndex()`. The List prints show as `(PLST #SNC-51)`.
  - `loadCard` searches `<name>%20set:<set>%20cn:<collector>` first (literal `%20`
    becomes a space; `%`, `&`, `#`, `+` are percent-escaped), then the plain name
    (`findPrinting`). Completion is detected by an XHR hook counting
    `window.__ccSearchStarted/__ccSearchDone`, not by the option count.
  - Collectors match exactly (case-insensitive) first, then by a unique
    leading-zero-stripped match (`07` = `7`, Warn log).
- Agent config: proposed native V2 replacements for `opencode.json` and
  `.opencode/agents/*.md` are staged in `docs/agent-proposals/` (2026-12-31, reviewed).
  They fix the protection gap (agent allows overriding global denies for
  `pkg/render/assets/`), pin Playwright MCP, deny Code Mode for subagents and update
  the prompts for the native renderer. Copy them over (see its README), then remove
  this item and the outdated notes below. The tester's "Permission denied: shell" in
  two sessions (2026-12-31) is unexplained.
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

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
| 2. Scryfall client, art fallback, CLI wiring | done (2026-12-31): `pkg/scryfall`, `pkg/artwork`, `pkg/pipeline`, `main.go` wired natively (reviewed, one fix round) |
| 3. Remove `pkg/cardconjurer`, chromedp, `--base-url`, `--headless` | done (2026-12-31): package, `cardconjurer-ui` skill, chromedp deps and the old mana glyphs removed; `pkg/api` decoupled |
| 4. Fidelity iterations | not started |
| 5. PDF sheets (`pkg/sheet`) | not started |
| 6. More layouts (DFC, split, adventure, hybrid, planeswalker, set symbol) | in progress: planeswalkers (layout `normal`) done 2026-12-31; double-faced cards (`transform`, `modal_dfc`, incl. planeswalker faces) done 2027-01-01 (`docs/design-renderer.md`, "Double-faced cards"); split cards (classic, fuse, Rooms) done 2027-01-01 ("Split cards"; aftermath and 3+ halves still fail); sagas (`saga`, Saga faces of DFCs, creature sagas, artifact/colorless sagas with generated frames) done 2027-01-01 ("Sagas"); hybrid cards (two-color hybrid frame, split rules box, dark text over the white half) done 2027-01-01 ("Hybrid cards"); inventory of all uncovered layouts and symbols in `docs/special-layouts.md` |

The chromedp-specific items (#25, #30-#33, #35-#37) were dropped with
`pkg/cardconjurer` in phase 3 (#30, the back-name search mismatch, is obsolete: the
lookup goes by set and collector number). #20, #27 and #29 now refer to the native
pipeline.

## Renderer (`pkg/render`)

| # | Sev | Issue | Where |
|---|---|---|---|
| 38 | L | Basic-land detection checks the words before the separator only when there is no separator: `Basic Legendary Land — Forest` counts as basic (no real card has this). `Basic Land — ` with an empty subtype is not basic. Matching is case-sensitive (fine for Scryfall data). | `pkg/render/basic.go:29-57` |
| 39 | L | Two-color land rules box uses a soft 40-60% ramp because CardConjurer's `maskRightHalf.png` was not copied. Accepted by the user; revisit only if a hard split is wanted. | `pkg/render` (right-half mask) |
| 40 | L | Old-style tap symbol is drawn at the modern symbol's size and looks small in rules text (Prodigal Sorcerer golden). Ask the user after the first real-art review. | `pkg/render/draw.go`, `richtext.go` |
| 41 | L | Artist line was moved to y=1888/2100, size 0.023 (CardConjurer: 1908/2100, 0.0267) to avoid touching the bottom line; both lines still sit very close. | `pkg/render/geometry.go` |
| 42 | L | `WithDarkTextOnWhite` affects frame letters `w` and `c` (colorless non-artifact, user 2027-01-01). Artifact (`a`, light grey) cards probably have the same readability problem in print; consider extending the option when artifacts are reviewed. | `pkg/render/render.go`, `card.go` |
| 43 | L | Unused land frame variants (`lAlliances`, `lMirage`, ...) are embedded and add to the binary size. Keep if a land-style option is planned, otherwise drop from `go:embed`. Same for `frames/planeswalker/*.png` and `fonts/beleren-bsc.ttf` (only used by the dropped CardConjurer shield design; delete them unless wanted later). | `pkg/render/assets.go` |
| 44 | L | No `Warm()`/preload for the asset caches; the first card of each frame pays the decode/rasterize cost. Consider for the phase-2 worker pool. | `pkg/render/assets.go` |
| 45 | L | Basic-land glyph fill colors for W/U/B/R/C were picked by the backend from the land frames, only Forest (G) was compared with a real 7ED card. Check against real 7ED Plains/Island/Swamp/Mountain scans. | `pkg/render/basic.go` (`basicGlyphColors`) |
| 65 | L | Dungeons, Attractions and sticker sheets have Scryfall layout `normal`, so they do not fail clearly as `docs/design-renderer.md` intends: they render as normal cards (room map, attraction lights and sticker layout missing). Should fail with `ErrUnsupported` until supported (`docs/special-layouts.md`, section B). Planeswalkers, the original M case, are supported since 2026-12-31. | `pkg/scryfall/card.go` (`ToRenderCard`) |
| 66 | L | `{P}` is Scryfall's Bloomburrow pawprint, but `symbolKey` maps it to `p.svg`, the generic Phyrexian glyph; wrong symbol, no error. `{PW}` and `{½}` have files (`planeswalker.svg`, `half.svg`) but no mapping. Full list in `docs/special-layouts.md`. | `pkg/render/richtext.go` (`symbolKey`) |
| 67 | L | `go test -race ./...` times out in `pkg/render` after the default 10 minutes (seen 2026-12-31 in `TestConcurrentMixedOptionsDeterministic`, which was still rasterizing SVG masks, not deadlocked). The race detector makes the golden and concurrency tests very slow. Plain `go test ./...` is fine. Options: `testing.Short()` skips for the heavy goldens under race, fewer cards in the concurrency test, or document `-timeout 30m` for race runs. | `pkg/render/*_test.go` |
| 75 | L | Split half without a colored mana symbol (e.g. a `{X}` or `{2}` half) takes the card-level colors (user decision), so on a two-color split card it gets a gold frame instead of an artifact/colorless one. No real card known; revisit if one shows up. | `pkg/render/split.go` (`splitHalfColors`), `pkg/scryfall/card.go` (`toRenderSplit`) |
| 76 | L | Split layout assumes the top and right outer frame edges mirror the measured left (80 px) and bottom (83 px) edges (`splitFrameInsetX/Y`); goldens look symmetric but the top/right edges were not measured. | `pkg/render/split.go` |
| 77 | L | Rules text never returns `ErrTextOverflow` in practice: it shrinks down to 8 px (of 2100), where even ~19k characters fit; only one-line fields (title) overflow. Applies to normal cards and split halves alike. Consider a readable minimum size that fails instead. | `pkg/render` (`drawField`) |
| 78 | L | `splitArtCenterTrim` (0) is an unused tuning hook; the live check (Fire // Ice) showed no seam in the split `art_crop`. Remove it, or keep it if a modern split/Room art_crop turns out to have a gutter. Rooms and fuse cards were not live-checked. | `pkg/scryfall/card.go` |
| 79 | L | Line wrapping can break between a word and an adjacent mana symbol: `“{T}: Add {C}.”` leaves `“` at a line end (seen on the Urza's Saga golden; also `“{2}` / `, Sacrifice ...` split across lines on the `hybrid-lavinia` golden; applies to all rules text). `tokenizeInline` (`richtext.go:101-141`) emits the symbol as its own segment and `layoutText` (`layout.go:96`) breaks at every segment. Fix: no break between segments without a space. May change existing goldens, so its own change. Skipped regression test `TestWrapKeepsOpeningQuoteWithSymbol` in `pkg/render/saga_edge_test.go`. | `pkg/render/layout.go`, `richtext.go` |
| 81 | L | Modal DFC saga faces render without the MDFC hint line (the saga layout has no rules box for it). No such card is known to be in a decklist; revisit if one shows up. | `pkg/render/saga.go` |
| 82 | L | Saga test files are named after review rounds (`saga_fix_test.go`, `saga_round_edge_test.go`, `saga_edge_test.go`), like #49 and #61; rename by topic when the package is next touched. | `pkg/render/saga*_test.go` |
| 86 | L | Hybrid frames (2027-01-01) were only checked on goldens with synthetic art, not in a live run with real art. Hybrid detection needs a hybrid symbol in the face's own cost, so a two-color face or half without a cost (e.g. a DFC back of a hybrid front) gets gold. No such card is known to be in a decklist. | `pkg/render/frame.go` (`hasHybridPair`) |

## Scryfall client (`pkg/scryfall`)

Added 2026-12-31 (reviewed, two fix rounds), wired into the CLI via `pkg/pipeline`.

| # | Sev | Issue | Where |
|---|---|---|---|
| 49 | L | Test files are named after review rounds (`fix_test.go`, `probe_test.go`, `probe3_test.go`, `round2_test.go`, `edge_test.go`). Rename by topic (e.g. `ratelimit_test.go`, `keylocks_test.go`, `lookup_test.go`, `artcrop_test.go`) when the package is next touched. | `pkg/scryfall/*_test.go` |
| 83 | L | Cache version 3 (2027-01-01, card modal) made all version-2 card entries plain misses, not stale fallbacks. Since version 4 (2027-01-01, `promo_types` for stamped printings) version-3 entries of the card, oldest and search caches are served as stale when the refetch fails, so the 3 -> 4 bump keeps offline runs working; version-2 entries are still plain misses. Each future bump needs the same previous-version fallback. | `pkg/scryfall/lookup.go` (`readCard`), `oldest.go`, `search.go` |

## Pipeline (`pkg/pipeline`, `main.go`)

Added 2026-12-31 (reviewed, one fix round, live-checked with 3 cards).

| # | Sev | Issue | Where |
|---|---|---|---|
| 52 | L | A hard cancel that hits a card in flight reports `NotProcessed` with the wrapped processing error (`card "X": ...: context canceled`), not bare `ctx.Err()`; `errors.Is(err, context.Canceled)` holds. A genuine card error that races with the cancel is also reported as `NotProcessed`. | `pkg/pipeline/pipeline.go` (worker result) |
| 53 | L | A crash or `kill -9` during a write leaves hidden `.tmp-*.png` files in the cards folder. Harmless (`pkg/mpc` never scans the folder); could be cleaned up at the start of `Run`. | `pkg/pipeline/pipeline.go` (`writePNGAtomic`) |
| 54 | L | The run wiring was extracted into `pkg/runner` (tested); `run()` in `main.go` itself (flag handling, logger, signal setup) is still untested as a whole. | `main.go` |
| 55 | L | `art_crop` fallback is about 626 px wide and visibly soft when scaled to the 1255 px art box. Custom artwork stays PNG-only (`pkg/artwork`); consider JPEG/WebP custom art. | `pkg/pipeline`, `pkg/artwork` |
| 20 | L | Two-stage Ctrl+C (first graceful, second hard) is unit-tested only (`watchSignals`, `Pipeline.Stop`, context cancel). Not verified in a real CLI run that a graceful stop finishes the in-flight cards and still writes the XML, and that a hard stop exits promptly. Needs a manual run by the human (agents cannot send signals). Was M while it covered real Chrome; L since phase 3. | `main.go`, `pkg/pipeline/pipeline.go` |
| 67 | L | DFC write order is back first, then front. If the back write succeeds and the front write fails, a stray back PNG stays in `cards/`. Harmless (a missing front means the card is re-rendered next time), but not cleaned up. | `pkg/pipeline/pipeline.go` (`process`) |
| 68 | L | `--skip-existing` with a failed Scryfall lookup and an existing front falls back to the old trust-the-disk skip; the card is reported as `skipped` and the lookup failure is only logged as a warning, not shown in the summary. | `pkg/pipeline/pipeline.go` (`resolve`, `fallbackSkip`) |
| 69 | L | `common.CardFileNameBack` / `CardStemBack` (CSV back name) are no longer used in production code since the Scryfall back face name became the source of truth (`CardFileNameBackFace`); remove or keep for tests only. | `pkg/common/naming.go` |
| 71 | L | `--skip-existing` offline fallback (lookup failed, front exists): a DFC row naming only the front is reported without its back (`HasBack=false`), because the back file name comes from Scryfall. The XML then lacks the back and the UI shows no flip button. Could read `card_faces[1].name` from a stale cache entry. | `pkg/pipeline/pipeline.go` (`fallbackSkip`) |
| 72 | L | When the CSV back name differs from Scryfall's, an earlier back PNG under the CSV name stays orphaned in `cards/`. | `pkg/pipeline/pipeline.go` |
| 73 | L | Day/night marker detection uses the `Werewolf` subtype or `Daybound`/`Nightbound` only. Older sun/moon transform cards that are neither (e.g. Arlinn Kord // Arlinn, Embraced by the Moon, soi) get the INR triangle, although the printed card has a sun and moon. Consistent with the user's decision; revisit if wanted (Scryfall `frame_effects: sunmoondfc` would be a possible signal). | `pkg/scryfall/card.go` (`isDayNight`) |
| 74 | L | MDFC ▶/◀ markers are small and the dark outline takes up a fair part of the fill at print size. Possible later tweak (thinner outline or slightly larger). | `pkg/render/dfcmarker.go` |
| 84 | L | Name lists: `writeFileAtomic` exists twice (`main.go` and `pkg/api`); could move to a small shared internal package. A name containing both `"` and `'` cannot be searched and reports the generic "no paper printing" message (no such card exists today). Archidekt `[Category]` suffixes and Moxfield `#tags` are not stripped and fail the lookup. | `main.go`, `pkg/api`, `pkg/scryfall/oldest.go`, `pkg/decklist_parser/names.go` |
| 85 | L | Name lists under a cards filter still look up every row (so the resolved CSV holds the whole deck); on a new large deck this costs one search per distinct name (2/s) even for a one-card filter. | `pkg/resolver`, `main.go`, `pkg/api/create.go` |
| 87 | L | Format detection (fixed 2027-01-01 for headers of any wording): a header-only CSV (a 4-field header with no card row, e.g. `Quantity,Name,Edition code,Collector number`) is detected as a name list, so the header is looked up as a card name and fails as not found (before 9afec4a: empty CSV). Detection splits on `\n`, so a quoted header field spanning lines is misread (pre-existing, very rare). Detection reads lines with lazy quotes, `ParseReader` strictly, so a stray quote gives a CSV quote error (intended). | `pkg/decklist_parser/names.go` (`DetectFormat`) |

## Naming and MPC order (Go)

| # | Sev | Issue | Where |
|---|---|---|---|
| 28 | L | MPC golden files contain `/abs/cards/...` built with `filepath.Join`; the tests would fail on Windows. | `pkg/mpc/testdata`, `xml_order_test.go` |
| 34 | L | `SanitizeToken` drops punctuation, so distinct collector numbers such as `12` and `1-2` (or `1a` and `1-a`), and The List's `DOM-130` style numbers vs. `dom130`, give the same `CardStem`; the later card overwrites the earlier file. More likely now that The List (`plst`) printings resolve (Scryfall collector numbers are case-sensitive; fixed 2026-12-31 in `pkg/scryfall` Lookup). Pinned in `TestStemCollisionOnPunctuatedCollector`. Map `-` to a kept character or reject duplicate stems in the parser. Also `SanitizeProjectName` drops `.` and `/` instead of mapping them to `_` (`My Deck/../x` gives `my_deckx`); safe but can merge names. `Card.Name` keeps the raw untrimmed column (display only, `GetFullName`). | `pkg/common/naming.go` (`SanitizeToken`), `pkg/decklist_parser` |

## Web UI

Status: first version done (2026-12-31). `go run . serve` (`pkg/api`, shared run
wiring in `pkg/runner`) plus the Angular form page `/` and job page `/jobs/:id`;
contract and user decisions in `docs/api.md`. Not yet checked end to end with a real
server and browser (needs the human: `go run . serve` + `npm start`, or a built
`frontend/dist`).

Card modal (2027-01-01): clicking a rendered tile opens a dialog with the full-size
card (DFC faces side by side), prev/next navigation (buttons, arrow keys), a grid of
the card's Scryfall paper printings with distinct art (choosing one switches the
printing: re-render, CSV row, PNG name and XML updated) and per-face custom artwork
upload/clear. Contract and user decisions in `docs/api.md` ("Card edits", "Card modal
(job page)"). Not yet checked with a real server, browser and Scryfall.

Open project (2027-01-01): the form page lists the project folders with a
`<name>.csv` (newest first); selecting one starts a job on that CSV with Skip existing
forced on and opens its grid. Web runs save their render options in
`<project>/settings.json`, which opening uses (defaults without it; the CLI neither
reads nor writes it). Contract in `docs/api.md` ("GET /api/projects", "POST
/api/projects/{name}/open", "Project settings file"). Not yet checked with a real
server and browser.

| # | Sev | Issue | Where |
|---|---|---|---|
| 56 | L | No artwork upload in the UI: custom artworks must be copied into `projects/<project>/artworks/` by hand, then the run repeated. | `pkg/api`, `frontend/` |
| 58 | L | `--frontend-dir` defaults to a CWD-relative path (`frontend/dist/frontend/browser`); `go:embed` of the dist would remove that but needs the frontend built before `go build`. | `main.go` (`serve`) |
| 59 | L | `pkg/pipeline.Config.Render` takes no context, so a hard stop (server shutdown) only takes effect between cards. Fine for the current renderer speed. | `pkg/pipeline` |
| 60 | L | Toolbar title does not link back to `/`. | `frontend/src/app/components/base-layout` |
| 61 | L | `pkg/api` test files `edge_test.go` / `edge2_test.go` are named after test rounds; merge into `api_test.go` or rename by topic (e.g. `validation_test.go`) when the package is next touched (like #49). | `pkg/api/*_test.go` |
| 63 | L | Material Icons font is loaded from the Google Fonts CDN (`frontend/src/index.html`); offline, the job grid badges and form icons show as text. Self-host the font or use inline SVGs. | `frontend/src/index.html` |
| 64 | L | Live job grid (2026-12-31): pending cards are not split into queued vs. rendering (user chose frontend-only). A `rendering` status would need a pipeline start callback and a new SSE event. Layout with 100+ tiles not checked in a real browser. | `pkg/pipeline`, `pkg/api`, `frontend/src/app/features/job` |
| 62 | L | Docker (`make start`): image build, start, `/api/defaults`, `/` and a clean stop are verified; a real render job in the container is not (Scryfall cache writes into the `/cache` volume as the host UID, PNG/XML ownership in `projects/`, XML paths usable by MPC Autofill on the host). Base images pinned by tag, not digest; `hadolint` not run (not installed). | `deploy/`, `Makefile` |
| 88 | L | Open project (2027-01-01), review nits left open: `setRenderOptions` has an unneeded special case that leaves the pipeline's bottom line empty when the text equals the default (same output); after an open fails with `not_found` and the list reload also fails, the select stays enabled with the stale list next to the Retry error (a second open gives 404 again). The CLI does not read or write `settings.json`, so a project rendered only by the CLI opens with default options. | `pkg/api/create.go` (`setRenderOptions`), `frontend/src/app/features/new-run/new-run.ts`, `main.go` |

- Artist line (2027-01-01): the `Illus. <artist>` line is optional and off by default
  (`--artist-line`, API `artistLine`, form checkbox "Artist line"; decision in
  `docs/design-renderer.md`). Live-checked in the CLI (off); the checkbox has not been
  tried in a real browser.
- `frontend/dist` is a stale starter build until `npm run build` is run.
- Open decision: URL import from Moxfield/Archidekt (unofficial APIs) vs CSV upload only.
- Name-list decklists (2027-01-01): CLI and web UI accept a plain list of card names;
  rows without set and number get the oldest paper printing (`docs/api.md`, "Decklist
  formats"; decisions in `docs/design-renderer.md`). Not yet live-checked against
  Scryfall with a real list.
- Stamped printings (2027-01-01): date-stamped and promo-pack-stamped printings are
  replaced by the oldest unstamped printing with the same art everywhere (`docs/api.md`,
  "Stamped printings"). Unit-tested with fixtures only; not yet live-checked. Known
  limits: an older PNG of the stamped printing stays orphaned in `cards/` (like #72);
  the CLI re-does the (cached) check on every run of a CSV input because it never
  rewrites the input; the card modal's versions grid still shows Scryfall's
  representative per art (unstamped in every case checked), the swap happens on
  choosing it.

## Housekeeping

- No root README (CSV format, flags incl. `--cardback` and the renderer options,
  Scryfall cache undocumented).
- Local `port-to-go` branch is stale; `main` lacks the web UI work.
- Go unit tests exist for every package (`pkg/decklist_parser`, `pkg/common`,
  `pkg/mpc`, `pkg/render` with goldens, `pkg/scryfall` with fixtures, `pkg/artwork`,
  `pkg/pipeline`, `pkg/report`, `pkg/api` stub) and for the helpers in `main.go`, but
  not for `run()` as a whole (#54). There are no integration tests since phase 3; the
  only live check is a manual 1-3 card CLI run against Scryfall.
- Agent config: the V2 config, pinned Playwright MCP (0.0.88) and updated skills
  were applied on 2026-12-31. Still unverified whether opencode's shell scanner
  treats `>` redirects as separate resources or strips `VAR=value` prefixes before
  matching. The tester's "Permission denied: shell" in two sessions (2026-12-31,
  old config) is unexplained; watch for it with the new config. `npm start` cannot
  be run by agents (long-running), so e2e needs the human to start the dev servers.
- Agent config, design limits (accepted): backend and tester can write `*_test.go`
  and run `go test`, so they can always execute arbitrary code through a test; the
  shell allowlist limits accidents, not a malicious agent. `gofmt -w` (backend) and
  `ls` accept paths outside the repo. Git denies for
  outside paths (` /`, ` ~`, `../`, `$`) are pattern-based and best effort (e.g. a
  symlink inside the repo pointing outside is not caught).

# Backlog

Known issues found in the initial project review (2026-12-01). Line numbers refer to
that state of the code and may drift. Severity: H = high, M = medium, L = low.

## Core pipeline (Go)

| # | Sev | Issue | Where |
|---|---|---|---|
| 4 | H | If the requested set/collector number is not in the import dropdown, the default printing is rendered with only a warning. | `load_card.go:148` |
| 5 | H | Failed cards are dropped silently: no XML entry, no summary, exit code 0. If every card fails, `mpc.Run` writes no XML file at all (pinned in `TestRunZeroCardsWritesNothing`). | `worker.go:51`, `mpc.go:32-57` |
| 6 | H | Margin wait reads the "before" canvas snapshot after the click, and embeds a multi-MB data URL into JS polled every 200 ms. No wait after artwork upload, so the download can happen before the art is drawn. | `visuals.go:40-77,114` |
| 7 | H | Double-faced cards: only the front is rendered; `<backs>` and `<cardback>` are always empty. | `pkg/mpc`, `pkg/cardconjurer` |
| 8 | M | On cancellation `outputChan` is never closed, so `mpc.Run` would block. No SIGINT handling; context is `Background`. | `cardconjurer.go:58-63`, `main.go:105` |
| 9 | M | MPC XML format unverified: root `<Order>` (MPC Autofill uses `<order>`), `<id>` is a name not a Drive ID/path, one entry per copy instead of slot lists, empty `<stock>`, order depends on worker completion, silent cap at 612. Verify against the `mpc-autofill` reference. | `pkg/mpc/*` |
| 10 | M | `--base-url` is required but not validated; headless is hard-coded off. | `main.go:31`, `browser.go:32` |
| 11 | L | Import tab is clicked twice; empty `InputArtworkFolder` check is a no-op; artwork looked up by raw front name while outputs use the sanitized name; `’`->`'` replacement is dead code. | `load_card.go:15,22`, `visuals.go:84,101`, `card.go:31` |
| 13 | L | `mpc := mpc.New(...)` shadows the package; `mpc.Run` error ignored. | `main.go:132-136` |
| 14 | L | Names with more than two faces (`A // B // C`, e.g. Unhinged's "Who // What // When // Where // Why") keep only the first two; later faces are dropped silently (pinned in `TestParseEdgeCases`). | `decklist_parser.go` (`strings.Split` on `" // "`) |
| 15 | L | `pkg/mpc` cleanups: German comment (`xml_order.go:8`); `GetXml` error logged and swallowed (`mpc.go:44-48`); XML path built with `fmt.Sprintf` instead of `filepath.Join` (`mpc.go:51`); `ctx` is the second parameter of `Run` (`mpc.go:28`). | `pkg/mpc` |
| 16 | M | Per-worker CDP downloads (`Browser.setDownloadBehavior` + `downloadWillBegin`/`downloadProgress` events, fix for former #2) are unit-tested only; not yet verified against real Chrome and cardconjurer.app. Needs one opt-in integration run (1 worker, 1-3 cards). | `pkg/cardconjurer/browser.go`, `download.go`, `download_wait.go` |
| 17 | L | Project name is used unsanitized in output file names (`<project>_<stem>.png`); a project name with `/` or non-ASCII characters breaks or leaks into the path. | `pkg/common/naming.go` (`CardFileName`) |
| 18 | L | `CardInfo.GetSanitizedNameFront/Back` are unused outside tests since naming moved to `pkg/common/naming.go`; cards skipped by `--skip-existing` are not logged as skipped. | `pkg/common/card_info.go`, `pkg/cardconjurer/worker.go` |
| 19 | L | `CardStem` skips empty parts, so a row with an empty set code can collide with another card (`"A B C","","1"` and `"A B","C","1"` both give `a_b_c_1`); an all-empty card gives `<project>_.png` (pinned in `TestCardStemEmptyEverything`). Reject empty set/collector in the parser or use a placeholder. | `pkg/common/naming.go` (`CardStem`), `pkg/decklist_parser` |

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
- Prerequisite in the core: `CardConjurer` is one-shot with no job or progress concept,
  depends on a visible Chrome window, and uses CWD-relative paths. (The `~/Downloads`
  dependency is gone: each worker downloads into its own temp dir.)
- Open decision: URL import from Moxfield/Archidekt (unofficial APIs) vs CSV upload only.

## Housekeeping

- No root README (CSV format, flags, base URL undocumented).
- `requirements.txt` is a leftover from the deleted Python version; `.gitignore` is the
  Python template.
- `go.mod` marks chi/cors as indirect (`go mod tidy`).
- Local `port-to-go` branch is stale; `main` lacks the web UI work.
- Go unit tests exist for `pkg/decklist_parser`, `pkg/mpc`, `pkg/common` (naming) and
  the pure parts of `pkg/cardconjurer` (workspace cleanup, download tracking, file
  move); none for the chromedp steps, `pkg/api` or `main.go`.
- Skill `decklist-formats` (lines 10-13) still describes the old parser ("No header
  expected; rows whose first column is not an integer are skipped"). Since #12 was
  fixed: optional header in the first row only, UTF-8 BOM stripped, later bad counts
  or counts < 1 fail with file and line number. Agents cannot edit skills; update by
  hand.
- Skills `cardconjurer-ui` and `mpc-autofill-xml` are outdated since #1-#3 were fixed
  (2026-12-30). Update by hand: downloads now use
  `browser.SetDownloadBehavior(AllowAndName).WithDownloadPath(<tmp>/cardconjurer-workerN-*/downloads).WithEventsEnabled(true)`;
  `saveCard` waits for `EventDownloadProgress` `completed` for the GUID from
  `EventDownloadWillBegin` (30 s timeout) and moves the file atomically to
  `<OutputCardsFolder>/<project>_<name>_<set>_<collector>.png` (`common.CardFileName`);
  `browserSession.close()` runs `chromedp.Cancel` -> ctx cancel -> allocator cancel ->
  `os.RemoveAll` of the `os.MkdirTemp` dir. MPC `<id>` is `common.CardStem`
  (`name_set_collector`), `<name>` is `common.CardFileName`.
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

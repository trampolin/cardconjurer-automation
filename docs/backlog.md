# Backlog

Known issues found in the initial project review (2026-12-01). Line numbers refer to
that state of the code and may drift. Severity: H = high, M = medium, L = low.

## Core pipeline (Go)

| # | Sev | Issue | Where |
|---|---|---|---|
| 1 | H | Temp Chrome profile never deleted: `closeBrowser` removes the relative name `w.tempDirName` instead of the dir returned by `os.MkdirTemp`; could delete a same-named dir in the CWD. Allocator/context cancel funcs are never called on success. | `pkg/cardconjurer/browser.go:14,37-40,66` |
| 2 | H | `download.default_directory` is passed as a Chrome flag (it is a preference), so it has no effect. Downloads land in `~/Downloads`; parallel workers race on same-named files (`X (1).png`, deleting each other's files). Use CDP `Browser.setDownloadBehavior` with a per-worker dir. | `browser.go:33`, `download.go:31-41` |
| 3 | H | Output name and XML `<id>` use only the sanitized front name, so two printings of the same card collide. Sanitizer strips non-ASCII letters (Mjolnir -> `mjlnir`). | `download.go:41`, `xml_cards.go:18`, `decklist_parser/card.go:25` |
| 4 | H | If the requested set/collector number is not in the import dropdown, the default printing is rendered with only a warning. | `load_card.go:148` |
| 5 | H | Failed cards are dropped silently: no XML entry, no summary, exit code 0. | `worker.go:51` |
| 6 | H | Margin wait reads the "before" canvas snapshot after the click, and embeds a multi-MB data URL into JS polled every 200 ms. No wait after artwork upload, so the download can happen before the art is drawn. | `visuals.go:40-77,114` |
| 7 | H | Double-faced cards: only the front is rendered; `<backs>` and `<cardback>` are always empty. | `pkg/mpc`, `pkg/cardconjurer` |
| 8 | M | On cancellation `outputChan` is never closed, so `mpc.Run` would block. No SIGINT handling; context is `Background`. | `cardconjurer.go:58-63`, `main.go:105` |
| 9 | M | MPC XML format unverified: root `<Order>` (MPC Autofill uses `<order>`), `<id>` is a name not a Drive ID/path, one entry per copy instead of slot lists, empty `<stock>`, order depends on worker completion, silent cap at 612. Verify against the `mpc-autofill` reference. | `pkg/mpc/*` |
| 10 | M | `--base-url` is required but not validated; headless is hard-coded off. | `main.go:31`, `browser.go:32` |
| 11 | L | Import tab is clicked twice; empty `InputArtworkFolder` check is a no-op; artwork looked up by raw front name while outputs use the sanitized name; `’`->`'` replacement is dead code. | `load_card.go:15,22`, `visuals.go:84,101`, `card.go:31` |
| 12 | L | CSV: header row skipped only via failed `Atoi`; exactly 4 columns required and undocumented; `Parse()` twice duplicates cards; `New` ignores stat errors other than not-exist. | `decklist_parser.go` |
| 13 | L | `mpc := mpc.New(...)` shadows the package; `mpc.Run` error ignored. | `main.go:132-136` |

## Web UI

Status: scaffold only.

- Backend: `serve()` commented out (`main.go:66`) because `ListenAndServe` blocks the CLI.
  Only `/api/hello`; `api.New` gets `nil`. Static path is relative to the CWD. No endpoints
  for decklist/artwork upload, job start, progress, or result download.
- Frontend: toolbar plus a 2-step stepper. Step 1 is a single "Moxfield or Archidekt link"
  field with only a `required` check; form not wired to the stepper. No HTTP service.
  `app.spec.ts` still asserts the starter heading and fails. `frontend/dist` is a stale
  starter build. Test config uses a different Material theme than the build.
- `npm run build` warns: initial bundle 505 kB exceeds the 500 kB budget (with only
  a scaffold). Revisit budget or lazy-load routes once real features land.
- Prerequisite in the core: `CardConjurer` is one-shot with no job or progress concept,
  depends on `~/Downloads` and a visible Chrome window, and uses CWD-relative paths.
- Open decision: URL import from Moxfield/Archidekt (unofficial APIs) vs CSV upload only.

## Housekeeping

- No root README (CSV format, flags, base URL undocumented).
- `requirements.txt` is a leftover from the deleted Python version; `.gitignore` is the
  Python template.
- `go.mod` marks chi/cors as indirect (`go mod tidy`).
- Local `port-to-go` branch is stale; `main` lacks the web UI work.
- No Go tests; Angular specs are generator defaults.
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

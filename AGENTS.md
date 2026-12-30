# cardconjurer-automation

Renders Magic: The Gathering proxy cards in bulk. It reads a decklist, drives the
CardConjurer web app (https://cardconjurer.app/) in Chrome with chromedp, swaps in
custom artwork, downloads the rendered PNGs, and writes an MPC Autofill XML order
so the cards can be printed at MakePlayingCards.

## Layout

| Path | What |
|---|---|
| `main.go` | CLI entry point (flags, project naming, wiring of the pipeline) |
| `pkg/decklist_parser` | CSV decklist -> `common.CardInfo` |
| `pkg/common` | Shared `CardInfo` interface |
| `pkg/cardconjurer` | Worker pool; each worker owns one Chrome instance and renders cards (`load_card.go`, `visuals.go`, `download.go`, `browser.go`) |
| `pkg/mpc` | Builds the MPC Autofill XML order from rendered cards |
| `pkg/api` | HTTP API for the web UI (stub, `serve()` in `main.go` is disabled) |
| `frontend/` | Angular 20 + Angular Material web UI (early scaffold) |
| `projects/` | Local user data (CSV, artworks, rendered cards). Gitignored, never commit, never delete |
| `docs/` | Design docs. `docs/api.md` is the backend/frontend API contract, `docs/backlog.md` lists known issues |

## Pipeline

CSV -> `decklist_parser` -> card list (filtered by `--cards-filter`) -> `cardconjurer.Run`
(N workers: import card -> add margin -> replace artwork -> remove set symbol -> download)
-> output channel -> `mpc.Run` writes `<project>.xml` next to the CSV.

CLI: `go run . [--base-url https://cardconjurer.app/] [--headless] [--workers 2] [--skip-existing] [--cards-filter "A,B"] [--cardback back.png] path/to/deck.csv`
(`--base-url` defaults to `https://cardconjurer.app/` and must be an absolute http(s) URL;
`--headless` defaults to false, i.e. a visible Chrome window.)

## Commands

Backend (repo root):
- Build: `go build ./...`
- Vet: `go vet ./...`
- Format check: `gofmt -l .` (must print nothing)
- Unit tests: `go test ./...`
- Integration compile check (no browser, no network; type-checks `//go:build integration`
  files without running them): `go vet -tags integration ./...`
- Integration tests (open real Chrome, hit the live site, opt-in only):
  `CC_BASE_URL=https://cardconjurer.app/ go test -tags integration ./...`

Frontend (`frontend/`):
- Build: `npm run build`
- Unit tests: `npm test -- --watch=false --browsers=ChromeHeadless`
- Dev server: `npm start` (http://localhost:4200; started by the human, not by agents)
- Do not use `npx`: without `node_modules` it silently downloads packages from npm.

Agents run only the shell commands listed in their agent definition
(`.opencode/agents/*.md`); everything else is denied by `opencode.json` and the agent
permissions. Use the Read, Grep and Glob tools instead of `cat`/`grep`/`find`. If a
needed command is missing, report it instead of working around it.

## Conventions

- English only in code, comments, logs, and docs.
- Go: standard `gofmt` formatting; zap `*zap.SugaredLogger` passed in, never global;
  wrap errors with `fmt.Errorf("...: %w", err)`; every created context gets its cancel
  called; no reliance on `~/Downloads` or the current working directory for new code.
- Angular: standalone components, signals, new control flow (`@if`/`@for`), Material
  components, one typed API service that matches `docs/api.md`.
- Unit tests must not need a browser or network. Anything that does goes behind the
  `integration` build tag (Go) or is clearly marked e2e.
- Be gentle with cardconjurer.app: it is a public site we do not control. Integration
  and e2e runs use at most 2 workers and tiny decklists (1-3 cards).

## Definition of done

1. `go build ./...`, `go vet ./...`, `go vet -tags integration ./...`, `gofmt -l .` clean,
   `go test ./...` green.
2. If `frontend/` changed: `npm run build` and the headless unit tests pass.
3. New behavior has tests; fixed bugs have a regression test where practical.
4. `docs/api.md` updated in the same change if the API changed.
5. Reviewer found no open high-severity issues.

## Git rules

- Agents never commit, push, merge, rebase, stash, reset, or restore. The human does.
- The orchestrator ends with a suggested commit message.
- Never touch `projects/`, `artworks/`, `cards/`, the built binary, `frontend/dist`,
  `frontend/node_modules`, or `frontend/.angular`.

# cardconjurer-automation

Renders Magic: The Gathering proxy cards in bulk. It reads a decklist, looks the
printings up on Scryfall, renders each card natively in the 7th edition frame (custom
artwork first, else Scryfall's `art_crop`), writes one PNG per card with MPC bleed,
and writes an MPC Autofill XML order so the cards can be printed at MakePlayingCards.
The old path that drove the CardConjurer web app with chromedp (`pkg/cardconjurer`)
is no longer used by the CLI and is removed in phase 3 (`docs/design-renderer.md`).

## Layout

| Path | What |
|---|---|
| `main.go` | CLI entry point (flags, project naming, wiring of the pipeline) |
| `pkg/decklist_parser` | CSV decklist -> `common.CardInfo` |
| `pkg/common` | Shared `CardInfo` interface, file naming |
| `pkg/scryfall` | Rate-limited, cached Scryfall client: batch lookup, `art_crop`, mapping to `render.Card` |
| `pkg/artwork` | Finds the custom artwork file for a card face |
| `pkg/render` | Native 7th edition renderer, embedded assets, golden image tests |
| `pkg/pipeline` | Worker pool: lookup -> artwork -> render -> atomic PNG write, one `report.Result` per card |
| `pkg/report` | Result statuses, run summary, exit code |
| `pkg/cardconjurer` | LEGACY chromedp automation of cardconjurer.app, unused by the CLI, removed in phase 3 |
| `pkg/mpc` | Builds the MPC Autofill XML order from rendered cards |
| `pkg/api` | HTTP API for the web UI (stub, `serve()` in `main.go` is disabled) |
| `frontend/` | Angular 20 + Angular Material web UI (early scaffold) |
| `projects/` | Local user data (CSV, artworks, rendered cards). Gitignored, never commit, never delete |
| `docs/` | Design docs. `docs/api.md` is the backend/frontend API contract, `docs/backlog.md` lists known issues |

## Pipeline

CSV -> `decklist_parser` -> card list (filtered by `--cards-filter`) -> `pipeline.Run`
(one batch Scryfall lookup, then N workers: artwork -> render -> write PNG)
-> output channel -> `mpc.Run` writes `<project>.xml` next to the CSV.
Only Scryfall layout `normal` is supported; other layouts fail clearly.

CLI: `go run . [--workers N] [--skip-existing] [--cards-filter "A,B"] [--cardback back.png] [--input artworks/] [--output cards/] [--dark-text-on-white] [--modern-tap] [--bottom-text "..."] [--scryfall-cache dir] path/to/deck.csv`
(`--workers` defaults to the number of CPUs; `--bottom-text` defaults to
`Proxy - not for sale`, an explicit empty or whitespace-only value omits the line; `--scryfall-cache`
defaults to `<user cache dir>/cardconjurer-automation/scryfall`.)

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

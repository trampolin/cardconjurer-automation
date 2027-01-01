# cardconjurer-automation

Renders Magic: The Gathering proxy cards in bulk. It reads a decklist, looks the
printings up on Scryfall, renders each card natively in the 7th edition frame (custom
artwork first, else Scryfall's `art_crop`), writes one PNG per card with MPC bleed,
and writes an MPC Autofill XML order so the cards can be printed at MakePlayingCards.
The frame layout is ported from CardConjurer's "Seventh" pack (reference JS in
`docs/reference/cardconjurer/`); the old chromedp automation of cardconjurer.app was
removed in phase 3 (`docs/design-renderer.md`).

## Layout

| Path | What |
|---|---|
| `main.go` | CLI entry point (flags, project naming, wiring of the pipeline) |
| `pkg/decklist_parser` | Decklist (4-column CSV or name list, detected) -> `common.CardInfo` |
| `pkg/common` | Shared `CardInfo` interface, file naming |
| `pkg/scryfall` | Rate-limited, cached Scryfall client: batch lookup, `art_crop`, mapping to `render.Card` |
| `pkg/resolver` | Oldest-printing lookup for name-list rows without set and number, shared by CLI and API |
| `pkg/artwork` | Finds the custom artwork file for a card face |
| `pkg/render` | Native 7th edition renderer, embedded assets, golden image tests |
| `pkg/pipeline` | Worker pool: lookup -> artwork -> render -> atomic PNG write, one `report.Result` per card; `RenderCard` / `WriteCard` for single-card re-renders |
| `pkg/runner` | Shared run wiring for CLI and API: cards filter, pipeline, result callback, MPC XML, summary |
| `pkg/report` | Result statuses, run summary, exit code |
| `pkg/mpc` | Builds the MPC Autofill XML order from rendered cards |
| `pkg/api` | HTTP API for the web UI (`go run . serve`): jobs, SSE progress, images, thumbnails, XML, SPA serving, card edits after a run (printings list, printing switch, custom artwork upload/clear; `edit.go`), project list and reopening a project with its saved `settings.json`; contract in `docs/api.md` |
| `frontend/` | Angular 20 + Angular Material web UI: form page `/` (with the "Open project" dropdown), job page `/jobs/:id` with the card modal (`features/job/card-dialog`) |
| `deploy/` | Container setup: `Dockerfile` (node -> Go -> distroless), `Dockerfile.dockerignore`, `compose.yaml`, `README.md` |
| `Makefile` | `make start` / `make stop` / `make logs` / `make build` for the container |
| `projects/` | Local user data (CSV, artworks, rendered cards). Gitignored, never commit, never delete |
| `.tmp/` | Agents' scratch directory (sample decklists, Scryfall downloads, test renders), one folder per task `.tmp/<task>/`. Gitignored, ignored by `go ... ./...`; nothing may reference it. Agents may create and delete files only here |
| `docs/` | Design docs. `docs/api.md` is the backend/frontend API contract, `docs/backlog.md` lists known issues |

## Pipeline

CSV or name list -> `decklist_parser` (format detected from the first line) -> card list
(filtered by `--cards-filter`) -> oldest-printing lookup for name-list rows without set
and number (writes the resolved `<stem>.csv`) -> `pipeline.Run`
(one batch Scryfall lookup, then N workers: artwork -> render -> write PNG)
-> output channel -> `mpc.Run` writes `<project>.xml` next to the decklist.
Supported Scryfall layouts: `normal` (incl. planeswalkers), `transform` and `modal_dfc`
(front and back PNG), `split` with two halves (classic, fuse, Rooms; one PNG), `saga`
(retro saga frame, also Saga faces of DFCs and creature sagas). Other
layouts, aftermath and split cards with 3+ halves fail clearly (`docs/special-layouts.md`).

CLI: `go run . [--workers N] [--skip-existing] [--cards-filter "A,B"] [--cardback back.png] [--input artworks/] [--output cards/] [--dark-text-on-white] [--modern-tap] [--artist-line] [--bottom-text "..."] [--scryfall-cache dir] path/to/deck.csv|deck.txt`
(the decklist is the 4-column CSV or a plain name list such as `4 Forest` / `Sol Ring`,
rules in `docs/api.md`, "Decklist formats"; `--workers` defaults to the number of CPUs; `--bottom-text` defaults to
`Proxy - not for sale`, an explicit empty or whitespace-only value omits the line; `--scryfall-cache`
defaults to `<user cache dir>/cardconjurer-automation/scryfall`.)

Web UI: `go run . serve [--addr 127.0.0.1:8080] [--projects-dir projects] [--frontend-dir frontend/dist/frontend/browser] [--scryfall-cache dir]`
serves the API and the built Angular app; a web run writes to
`<projects-dir>/<project>/` like the CLI layout. In development run `npm start` in
`frontend/` (proxies `/api` to `:8080`). In Docker: `make start` (http://127.0.0.1:8080),
`make stop`; see `deploy/README.md`.

## Commands

Backend (repo root):
- Build: `go build ./...`
- Vet: `go vet ./...`
- Format check: `gofmt -l .` (must print nothing)
- Unit tests: `go test ./...`
- Integration compile check (no network; type-checks `//go:build integration` files
  without running them; there are none at the moment): `go vet -tags integration ./...`
- Live check: a CLI run against Scryfall with a 1-3 card decklist in the scratch
  directory, `go run . --workers 1 .tmp/<task>/deck.csv` (output lands next to it),
  never into `projects/`. `backend` and `tester` may run it when a task needs real
  card data (at most 3 runs per task); `backend` may also download card JSON and
  images with `curl` into `.tmp/<task>/` (at most 10 API requests per task). One
  request at a time, never in parallel.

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
- Be gentle with Scryfall: it is a public service we do not control. Follow its rate
  limits (`scryfall-api` skill); live runs use tiny decklists (1-3 cards), agent
  downloads stay within the budgets above and go into `.tmp/` only.

## Definition of done

1. `go build ./...`, `go vet ./...`, `go vet -tags integration ./...`, `gofmt -l .` clean,
   `go test ./...` green.
2. If `frontend/` changed: `npm run build` and the headless unit tests pass.
3. New behavior has tests; fixed bugs have a regression test where practical.
4. `docs/api.md` updated in the same change if the API changed.
5. Reviewer found no open high-severity issues.

## Skills and agent definitions (`.opencode/`)

Agents cannot edit `.opencode/**` (skills and agent definitions) or `opencode.json`;
the user copies updates in by hand.

- Every agent: if your change makes a statement in a skill or agent definition wrong
  or incomplete (renamed constants, new files or tests, changed workflow, a lesson
  learned), list it under "Open issues / follow-ups" in your report: the file and
  section, what is now wrong, and the corrected wording.
- Orchestrator: before the final report, check whether the change made any
  `.opencode/` file stale (your own reading, subagent and reviewer findings). If so,
  write the complete updated file, not a diff, to `docs/proposed/` under the same
  relative path, e.g. `docs/proposed/.opencode/skills/render-7ed/SKILL.md`. Change
  only what the task made stale and keep the rest word for word. Do the same when the
  user asks for an update to a skill or agent definition.
- In the final report, list each proposed file with the copy command, and the cleanup
  command for after the copy:
  `cp docs/proposed/.opencode/skills/<skill>/SKILL.md .opencode/skills/<skill>/SKILL.md`,
  then `rm -r docs/proposed`. `docs/proposed/` is a staging area only: never commit it
  and never treat it as documentation.

## Git rules

- Agents never commit, push, merge, rebase, stash, reset, or restore. The human does.
- The orchestrator ends with a suggested commit message.
- Never touch `projects/`, `artworks/`, `cards/`, the built binary, `frontend/dist`,
  `frontend/node_modules`, or `frontend/.angular`.

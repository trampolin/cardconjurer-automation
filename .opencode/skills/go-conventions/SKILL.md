---
name: go-conventions
description: Go coding and testing conventions for cardconjurer-automation - zap logging, error wrapping, context and cancel rules, goroutine and channel ownership, file paths, package layout, embedded assets, table-driven tests, golden files (XML and images), fixtures instead of network, and the integration build tag. Use when writing, reviewing or testing any Go code in main.go, cmd/ or pkg/.
---

# Go conventions

Go 1.24 (`go 1.24.3` in `go.mod`; do not bump it), module `cardconjurer-automation`.
Dependencies: zap, `golang.org/x/image`, `srwiley/oksvg` + `rasterx` (renderer),
`golang.org/x/time/rate` (Scryfall limiter), chi + cors (HTTP API).

## Formatting and imports

- `gofmt` clean. Import groups: standard library, blank line, third party, blank line,
  module-local (`cardconjurer-automation/pkg/...`).
- English identifiers, comments and log messages.

## Logging

- `*zap.SugaredLogger` is injected via constructors. Never use `zap.L()`, globals or
  `log`/`fmt.Print` for diagnostics. Pure packages (e.g. `pkg/render`) do not log at
  all; they return errors.
- Structured fields: `logger.Infow("card rendered", "card", name, "worker", id)`.
  Derive scoped loggers with `With(...)` instead of mutating a shared field.
- Log an error once, where it is handled. Lower layers return wrapped errors and do
  not also log them.

## Errors

- Wrap with context: `fmt.Errorf("card %q: %w", name, err)`.
- Sentinel or typed errors for conditions callers branch on (e.g.
  `render.ErrUnsupported`, `scryfall.ErrNotFound`), checked with
  `errors.Is` / `errors.As`.
- Never discard errors silently. `_ =` needs a comment explaining why.
- Library code never calls `log.Fatal`, `os.Exit` or `panic` for runtime errors;
  only `main` decides to exit. Bad input returns an error, never a panic.

## Context, goroutines, channels, caches

- Every `context.WithCancel/WithTimeout`: call the
  cancel func (`defer cancel()` or stored and called on close).
- Exactly one owner closes a channel: the sender side. Close output channels on all
  return paths (including cancellation), typically with `defer close(out)`.
- No goroutine without a defined way to stop (context or closed input channel).
- Shared caches: per-key `sync.Once` (see `pkg/render` `onceCache`); hold a mutex only
  for the map lookup, never while decoding or doing I/O.
- `main` implements a two-stage interrupt (first signal graceful, second hard).
- Run `go test -race` on the changed packages when touching concurrency (the
  renderer's race run takes minutes: add `-timeout 15m`).

## Files and paths

- Use `path/filepath`, not `path`, for filesystem paths.
- No dependence on the current working directory or `~/Downloads`; take directories
  from config. Read-only assets are embedded with `//go:embed`.
- Temp dirs: keep the path returned by `os.MkdirTemp` and `os.RemoveAll` exactly that.
- File names and MPC ids come from `pkg/common/naming.go` only.
- Never read or write under `projects/`, `artworks/` or `cards/` in tests.

## Package layout

- `pkg/<area>` packages with constructor `New(...)` and a `Config` struct where
  configuration is needed.
- Keep pure logic (parsing, naming, matching, XML, layout) separate from I/O
  (HTTP, files) so it can be unit tested.
- Interfaces are defined where they are consumed (`common.CardInfo` is the shared
  decklist card model; `render.Card` is the renderer's input).

## Dependencies

- Prefer pure Go and few modules. Before `go get`, check the module's own `go`
  directive (`go mod download -json <module>@<version>`, read `GoMod`); a newer
  directive would bump ours, so pin an older version instead.
- Keep indirect dependencies free of versions with known advisories; require a newer
  version explicitly if an old one is pulled in.

## Tests

- File `<name>_test.go` next to the code, same package for internals or `_test` package
  for public API tests.
- Table-driven with `t.Run(tc.name, ...)`; use `t.TempDir()`, `t.Helper()`,
  `t.Setenv()`. Standard library `testing` only; no assertion libraries.
- Golden files in `testdata/` with an `-update` flag:
  `var update = flag.Bool("update", false, "update golden files")`.
  - XML goldens (`pkg/mpc/testdata`): exact comparison.
  - Image goldens (`pkg/render/testdata/golden`): stored downscaled, compared with a
    tolerance (see the `render-7ed` skill). Look at every changed image.
  - Regenerate only when the change is meant to alter output, and say which files
    changed and why.
- Unit tests: no network, no browser, no sleeping. External API data (Scryfall) comes
  from fixtures: recorded JSON in `testdata/` for client and mapping code (served by a
  fake or `httptest.Server`), or Go literals copied from Scryfall for renderer tests
  (`pkg/render/fixtures_test.go`). Use
  `zap.NewNop().Sugar()` or `zaptest.NewLogger(t).Sugar()` for loggers.
- Integration tests: first line `//go:build integration`; skip unless their env var
  is set; 1 worker, 1-3 cards; they need explicit user approval to run
  (`<ENV_VAR>=... go test -tags integration <pkgs>`). None exist at the moment.
- Agents can delete files only in the gitignored scratch directory `.tmp/`: put
  throwaway files (sample decklists, downloads, preview renders; output of opt-in
  generators via an absolute path, since `go test` runs in the package directory)
  into `.tmp/<task>/`, never into the source tree. Go ignores `.tmp/` in `./...`; no
  code or test may reference it. List anything stale outside `.tmp/` under "Files to
  delete".

## Checks before done

One command per call: `gofmt -l .` (empty), `go build ./...`, `go vet ./...`,
`go vet -tags integration ./...`, `go test ./...`, plus `go test -race <pkgs>` when
concurrency changed.

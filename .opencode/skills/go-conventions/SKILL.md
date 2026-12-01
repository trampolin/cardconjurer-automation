---
name: go-conventions
description: Go coding and testing conventions for cardconjurer-automation - zap logging, error wrapping, context and cancel rules, goroutine and channel ownership, file paths, package layout, table-driven tests, golden files and the integration build tag. Use when writing, reviewing or testing any Go code in main.go, cmd/ or pkg/.
---

# Go conventions

Go 1.24, module `cardconjurer-automation`. Dependencies: chromedp, zap, chi + cors.

## Formatting and imports

- `gofmt` clean. Import groups: standard library, blank line, third party, blank line,
  module-local (`cardconjurer-automation/pkg/...`).
- English identifiers, comments and log messages.

## Logging

- `*zap.SugaredLogger` is injected via constructors. Never use `zap.L()`, globals or
  `log`/`fmt.Print` for diagnostics.
- Structured fields: `logger.Infow("card rendered", "card", name, "worker", id)`.
  Prefer `With(...)` to derive scoped loggers instead of mutating a shared field
  (the current `worker.handleCard` swaps `w.logger`, which is unsafe if a worker
  ever becomes concurrent).
- Log an error once, where it is handled. Lower layers return wrapped errors and do
  not also log them.

## Errors

- Wrap with context: `fmt.Errorf("import card %q: %w", name, err)`.
- Sentinel or typed errors for conditions callers branch on (e.g.
  `ErrPrintingNotFound`), checked with `errors.Is` / `errors.As`.
- Never discard errors silently. `_ =` needs a comment explaining why.
- Library code never calls `log.Fatal`, `os.Exit` or `panic` for runtime errors;
  only `main` decides to exit.

## Context, goroutines, channels

- Every `context.WithCancel/WithTimeout` and chromedp allocator/context: call the
  cancel func (`defer cancel()` or stored and called on close).
- Exactly one owner closes a channel: the sender side. Close output channels on all
  return paths (including cancellation), typically with `defer close(out)`.
- No goroutine without a defined way to stop (context or closed input channel).
- `main` wires `signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)`.
- Run `go test -race ./...` when touching concurrency.

## Files and paths

- Use `path/filepath`, not `path`, for filesystem paths.
- No dependence on the current working directory or `~/Downloads` in new code; take
  directories from config.
- Temp dirs: keep the path returned by `os.MkdirTemp` and `os.RemoveAll` exactly that.
- Never read or write under `projects/` in tests.

## Package layout

- `pkg/<area>` packages with constructor `New(cfg, logger, ...)` and a `Config` struct.
- Keep pure logic (parsing, naming, matching, XML) separate from chromedp and HTTP so
  it can be unit tested.
- Interfaces are defined where they are consumed (`common.CardInfo` is the shared
  card model).

## Tests

- File `<name>_test.go` next to the code, same package for internals or `_test` package
  for public API tests.
- Table-driven with `t.Run(tc.name, ...)`; use `t.TempDir()`, `t.Helper()`,
  `t.Setenv()`. Standard library `testing` only; no assertion libraries unless the
  team decides to add one.
- Golden files in `testdata/`, with an `-update` flag to regenerate:
  `var update = flag.Bool("update", false, "update golden files")`.
- Unit tests: no network, no browser, no sleeping. Use `zap.NewNop().Sugar()` or
  `zaptest.NewLogger(t).Sugar()` for loggers.
- Integration tests: first line `//go:build integration`; skip when `CC_BASE_URL` is
  unset; 1 worker, 1-3 cards; run with
  `CC_BASE_URL=https://cardconjurer.app/ go test -tags integration ./...`.

## Checks before done

`gofmt -l .` (empty), `go build ./...`, `go vet ./...`, `go test ./...`.

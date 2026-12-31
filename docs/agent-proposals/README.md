# Proposed agent configuration (2026-12-31)

Replacement files for `opencode.json` and `.opencode/agents/*.md`. The orchestrator
cannot edit those files, so they are staged here for you to copy.

## Install

From the repo root:

```sh
cp docs/agent-proposals/opencode.json opencode.json
cp docs/agent-proposals/agents/*.md .opencode/agents/
cp -R docs/agent-proposals/skills/. .opencode/skills/
```

OpenCode reloads config on save; `/reload` forces it. Afterwards you can delete this
folder (`rm -r docs/agent-proposals`) or keep it as a record.

Quick check after copying: start a new session, ask the orchestrator for a trivial
task that makes the tester run `go test ./pkg/common` and the reviewer run
`go test ./...`, and confirm neither gets "Permission denied".

Unverified until installed (nobody could load these files into OpenCode before you
copy them):
- whether the shell scanner strips a leading `CC_BASE_URL=...` assignment (harmless
  either way: the command still asks through `go test *-tags*`);
- whether `~` is expanded in the global `edit` deny for
  `~/.local/share/opencode/repos/*` (the docs say it is; if not, that path falls back
  to `ask`);
- that the MCP tool actions are really named `playwright_*` / `context7_*`.

## What changed and why

### All files: native V2 format

- `permission` maps (V1) became ordered `permissions` lists (V2): `bash` -> `shell`,
  `task` -> `subagent`. V1 still loads through a compatibility layer, but V2 rule
  order is explicit: **the last matching rule wins**, so each list goes broad deny,
  then allows, then specific denies.
- `mcp.<name>` became `mcp.servers.<name>`; `enabled: true` dropped (default);
  `timeout` split into `catalog` and `execution`.
- In V2 `*` also matches `/`, so `pkg/**` became `pkg/*` with the same meaning.
- The orchestrator's `todowrite: allow` was dropped: todos are an experimental,
  default-off feature in V2.

### Protection fixes

- **Agent rules override global rules** (they are appended last). The backend's
  `pkg/*` allow therefore re-opened `pkg/render/assets/`. Each agent list now ends
  with its own denies for protected paths; the global list also denies
  `pkg/render/assets/*` and `docs/reference/*` for every agent (including the
  built-in `build`).
- **Code Mode `execute` is denied for all subagents.** Its JavaScript runtime has
  its own `fetch`, which is not covered by the `webfetch` permission, so a subagent
  could reach any URL through it. Subagents keep their MCP tools (context7,
  Playwright); with `execute` denied they are listed as direct tools. The orchestrator
  keeps Code Mode for research (Scryfall lookups, docs, repo trees).
- Subagents explicitly cannot launch subagents, ask questions or generate images.
- The tester can no longer edit golden images or run `go test ... -update`.
- `external_directory`: V2 allows outside paths by default; the V1 "ask" behavior is
  kept explicitly, with allows for the Go module cache and the OpenCode reference
  checkouts (`~/.local/share/opencode/repos/*`, read-only).
- Playwright MCP pinned to `@playwright/mcp@0.0.88` (was `@latest`).
- `go test` denies extended with `*-test.*` and `*-fuzz*` (global, backend, tester):
  `-test.outputdir`, `-test.gocoverdir`, `-test.fuzzcachedir` and `-fuzz` write files
  and were not caught by the old `*-o*` style patterns (also a gap in the live files).
- Accepted risk, not fixable with permissions: backend and tester can edit
  `*_test.go` and run `go test`, so a test could start any program via `os/exec`.
  Reviewing their diffs is the check.
- Frontend: because `*` now crosses `/`, the `frontend/*.js` ask rule matches JS at
  any depth (V1: top level only). `frontend/src/*.js` and `frontend/e2e/*.js` are
  explicitly allowed after it; JS elsewhere under `frontend/` (e.g. `public/`) now
  asks.

### Capability fixes

- **Reviewer** may run `go test ./...` (exact form). Every review so far ended with
  "tests not run" under "Not checked".
- **Orchestrator** may run `go test -race ./...`, so the race check no longer depends
  only on subagent claims.
- **Backend**: `go mod download -json` documented (used to check a module's `go`
  directive before adding it); `.opencode/skills/*/SKILL.md` edits are `ask` for every
  skill (was two named skills).

### Prompt updates

- Project state: the native renderer (`pkg/render`) is the main path; chromedp
  (`pkg/cardconjurer`) is legacy. `docs/design-renderer.md`, `docs/reference/` and
  `pkg/render/assets/examples/` are pointed out where relevant.
- **One command per shell call.** Agents kept chaining with `&&`, `;` or `| tail`
  and got denied.
- **Agents cannot delete files.** They must not create throwaway files, and must list
  stale files under a new "Files to delete" report section (this round left
  `zz_sample_test.go` and a stale golden behind). The orchestrator collects them for
  the user.
- **Images**: the Read tool shows PNG/WebP, so backend, tester and reviewer are told
  to look at changed goldens; the orchestrator shows visual changes to the user
  before tester/review (new workflow step 5).
- **Golden rules** for the backend: regenerate only when intended, report which
  goldens changed and why, stop on unexpected changes.
- **External services**: Scryfall added next to cardconjurer.app (fixtures for unit
  tests, live calls only when authorized, rate limits).
- **Denied commands**: tester retries an allowed-but-denied command once, then stops
  and reports `INCOMPLETE (commands denied)`; the orchestrator treats repeated denials
  as a configuration problem for the user.
- Reviewer checklist gains rendering, dependencies and Scryfall etiquette;
  `cardconjurer-ui` skill is marked legacy-only everywhere.

## Skills (`skills/`)

All skills checked against the code on 2026-12-31. `cp -R` overwrites the six
existing skills and adds one.

| Skill | Change |
|---|---|
| `render-7ed` | **New.** `pkg/render`: API and options, output geometry, frame selection, text engine, basic land glyph, assets and caches, oksvg quirks, golden workflow (half-size goldens, tolerance, `-update` rules, visual review), how to add a layout. |
| `go-conventions` | Current dependencies; pure packages do not log; per-key `sync.Once` caches; `go:embed` for assets; dependency rules (`go` directive, advisories); image vs XML goldens; Scryfall fixtures instead of network; no throwaway files; one command per call; `-race` timeout. |
| `scryfall-api` | Field table for mapping to `render.Card` (incl. `colors` vs `color_identity`, Wastes type line), `art_crop` and image sizes, `card_faces` read rules, result order of `/cards/collection`, phase 2 plan and fixture list. Removed the "before any Chrome starts" framing. |
| `decklist-formats` | Parser rules as implemented (BOM, first-row header only, trimming, validation errors, 3+ faces), naming functions, artwork lookup, known gap #34. |
| `mpc-autofill-xml` | "Implications" (to-do list) replaced by what `pkg/mpc` actually does (absolute ids, `Local File`, decklist-order slots, backs, cardback, brackets, atomic write); note that the renderer keeps file names. |
| `cardconjurer-ui` | Marked **legacy** in name and description; updated to the implemented state (search text, XHR hook, printing match, face/back rules, canvas fingerprint waits, per-worker downloads, lifecycle, CLI flags). |
| `angular-conventions` | Product context for the native renderer, render options and card previews (bleed, aspect ratio), bundle budget, one command per call. |

The agent prompts in `agents/` reference the new `render-7ed` skill.

## Not included (follow-ups)

- **AGENTS.md** still describes the chromedp pipeline as the main one. The
  orchestrator can update it directly; say the word.
- The cause of the tester's "Permission denied: shell" in the last two sessions is
  unknown (no log for today in `~/.local/share/opencode/log`); its V1 rules did allow
  `go test ./...`. If it happens again with the V2 rules, check
  `opencode service status` and the server log.

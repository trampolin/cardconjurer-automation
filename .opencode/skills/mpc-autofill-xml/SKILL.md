---
name: mpc-autofill-xml
description: MPC Autofill XML order format (root, details, fronts, backs, cardback, slots, ids, sourceType, stock, foil, brackets) as parsed by the MPC Autofill desktop tool, and how pkg/mpc builds the <project>.xml order. Use when reading or changing pkg/mpc, generating the order, handling double-faced cards and backs, or debugging why MPC Autofill rejects or mis-reads an order.
---

# MPC Autofill XML order format

Verified on 2026-12-01 against the `mpc-autofill` reference repository
(`chilli-axe/mpc-autofill`, desktop tool): `desktop-tool/src/order.py`,
`desktop-tool/src/constants.py`, `desktop-tool/src/formatting.py`, and the sample
`desktop-tool/tests/test_order.xml`. Re-check there if behavior seems different.

## Canonical shape

```xml
<order>
  <details>
    <quantity>10</quantity>
    <bracket>18</bracket>
    <stock>(S30) Standard Smooth</stock>
    <foil>false</foil>
  </details>
  <fronts>
    <card>
      <id>/abs/path/cards/deck_island_7ed_335.png</id>
      <slots>0,1,2</slots>
      <name>deck_island_7ed_335.png</name>
      <query>Island</query>
      <sourceType>Local File</sourceType>
    </card>
  </fronts>
  <backs>
    <card>...same shape, only slots whose back differs from the common cardback...</card>
  </backs>
  <cardback>/abs/path/back.png</cardback>
</order>
```

## How the desktop tool parses it

- **Root:** `xml.getroot()`; the root tag name is not checked (we write `<order>`).
- **Root children:** looked up by tag: `details`, `fronts`, `backs`, `cardback`
  (plus optional `filepath`). Missing ones are treated as empty.
- **`<details>`:** only `quantity`, `stock`, `foil` are read.
  - `quantity`: int, total number of slots (cards). Must cover every slot.
  - `stock`: one of `(S27) Smooth`, `(S30) Standard Smooth`, `(S33) Superior Smooth`,
    `(M31) Linen`, `(P10) Plastic`. Empty -> `(S30) Standard Smooth`.
  - `foil`: `true` only if the text is exactly `true`.
  - `bracket`: **ignored by the desktop tool**; it picks the smallest bracket the site
    offers for `quantity`. We still emit it.
  - Max project size is 612 (`PROJECT_MAX_SIZE`); larger orders are split by the tool.
- **`<card>`** children: `id`, `slots`, `name`, `query`, optional `sourceType`.
  - `slots`: comma-separated 0-based slot indices (`0,1,2`; `[0, 1, 2]` tolerated).
    Unique per face, within `0..quantity-1`.
  - **Cards are keyed by `id`.** Several `<card>` elements with the same `id` merge
    their slots, so `id` must be unique per distinct image.
  - `sourceType`: `Google Drive` (default), `Local File`, or `AWS S3`.
- **Image resolution** (`CardImage.generate_file_path`):
  1. If `id` is the path of an existing file (absolute, or relative to the tool's
     working directory), use it as a local file.
  2. Else, with `name` set, use `<working_dir>/cards/<sanitized name>` if it exists.
  3. Else, `<working_dir>/cards/<name stem> (<id>).<ext>`, downloading from Google
     Drive by `id` if missing.
- **`<cardback>`:** an id (same resolution) for all back slots not listed in
  `<backs>`. If absent the tool warns and back slots stay empty.

## What `pkg/mpc` does (implemented)

- `mpc.Run(results)` consumes `report.Result`s until the channel closes, then writes
  `<ProjectPath>/<project>.xml` once, atomically (temp file + rename). If no card is
  available nothing is written and an existing file is left alone.
- Only available cards (rendered or skipped-existing) are included; failed and not
  processed cards are left out and appear in the run summary instead.
- One `<card>` per distinct image with all its slots. Slots follow the decklist order
  (`Config.Cards`, matched by `CardInfo` identity), not the order results arrive in.
- Front: `<id>` = absolute PNG path (`Config.CardsFolder` made absolute, injectable
  `AbsPath` for tests), `<name>` = `common.CardFileName`
  (`<project>_<front name>_<set>_<collector>.png`), `<query>` = decklist front name,
  `<sourceType>Local File</sourceType>`.
- Double-faced cards (`Result.HasBack`, set by `pkg/pipeline` only for layouts where
  `common.IsDoubleFacedLayout` is true: `transform`, `modal_dfc`, and in the list also
  `double_faced_token`, `reversible_card`, `battle`, which the renderer does not
  support yet): the back image goes in `<backs>` with the front's slots. Its file name
  is `common.CardFileNameBackFace(project, card, r.BackName)`, where `Result.BackName`
  is Scryfall's back face name (`card_faces[1].name`; the single source of truth, a
  decklist row may name only the front); `<query>` = `BackName`, falling back to the
  decklist back name when empty. `_back` is appended to the stem if it would equal
  the front stem. All other slots get the common `<cardback>` from `--cardback`
  (absolute path; omitted if not given, with a warning in `main`).
- Split, adventure, flip and aftermath cards have ` // ` names but one printed side:
  `HasBack` is false, no `<backs>` entry, the common cardback applies. A split card
  (both halves on one image) is one front named after the decklist front name
  (`Fire // Ice` row -> `<project>_fire_apc_128.png`).
- Stock `(S30) Standard Smooth`, foil `false`. Brackets
  18, 36, 55, 72, 90, 108, 126, 144, 162, 180, 198, 216, 234, 396, 504, 612: the
  smallest that holds the quantity; above 612 the bracket stays 612, the real quantity
  is kept and a warning is logged.
- Web UI card edits (`pkg/api/edit.go`, `docs/api.md` "Card edits"): after a printing
  switch or an artwork change, `pkg/api` rewrites `<project>.xml` by calling `mpc.Run`
  with all available cards of the job (their current set and collector number, so a
  switched printing gets its new file name) and the job's cardback.

## With the native renderer

The renderer (`pkg/render`, see the `render-7ed` skill) writes the same file names
(`common.CardFileName`, `common.CardFileNameBackFace` for DFC backs) and the PNGs
already include MPC bleed (1644 x 2244, 0.12 in per side), so `pkg/mpc` only needed
`Result.BackName` for double-faced cards when the native renderer replaced the old
browser path.

## Testing

Golden-file tests in `pkg/mpc/testdata/*.golden.xml` (regenerate with `-update`).
They cover counts > 1 (slot lists), two printings of the same name, double-faced cards
with backs (incl. rows naming only the front, back name from `Result.BackName`),
quantity at bracket boundaries (18, 19, 612, 613), decklist-order slots with
out-of-order results, and XML escaping of names with apostrophes and ampersands.
Known gap (backlog #28): goldens contain `/abs/cards/...` built with `filepath.Join`,
so they fail on Windows.

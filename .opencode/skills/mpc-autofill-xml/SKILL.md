---
name: mpc-autofill-xml
description: MPC Autofill XML order format (root, details, fronts, backs, cardback, slots, ids, stock, foil, brackets) as parsed by the MPC Autofill desktop tool. Use when reading or changing pkg/mpc, generating the <project>.xml order, handling double-faced cards/backs, or debugging why MPC Autofill rejects or mis-reads an order.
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
            <id>IDENTIFIER</id>
            <slots>0,1,2</slots>
            <name>Island.png</name>
            <query>island</query>
        </card>
    </fronts>
    <backs>
        <card>...same shape, only slots whose back differs from the common cardback...</card>
    </backs>
    <cardback>IDENTIFIER_OF_COMMON_BACK</cardback>
</order>
```

## How the desktop tool parses it

- **Root:** `xml.getroot()`; the root tag name is not checked. The sample uses
  lowercase `<order>`. Our current `<Order>` works but use `<order>` to match.
- **Root children:** looked up by tag: `details`, `fronts`, `backs`, `cardback`
  (plus optional `filepath`). Missing ones are treated as empty.
- **`<details>`:** only `quantity`, `stock`, `foil` are read.
  - `quantity`: int, total number of slots (cards) in the order. Must cover every slot.
  - `stock`: one of `(S27) Smooth`, `(S30) Standard Smooth`, `(S33) Superior Smooth`,
    `(M31) Linen`, `(P10) Plastic`. Empty -> defaults to `(S30) Standard Smooth`.
  - `foil`: `true` only if the text is exactly `true`.
  - `bracket`: **ignored by the desktop tool**. It picks the smallest bracket the
    target site offers for `quantity`. Keep emitting it for compatibility, but it is
    not authoritative.
  - Max project size is 612 (`PROJECT_MAX_SIZE`). Larger orders are split by the tool
    when allowed; do not silently cap.
- **`<card>`** children: `id`, `slots`, `name`, `query`, optional `sourceType`.
  - `slots`: comma-separated 0-based slot indices, e.g. `0,1,2` (brackets and spaces
    are tolerated: `[0, 1, 2]`). Slots must be unique across a face and lie in
    `0..quantity-1`; missing front slots produce a warning.
  - **Cards are keyed by `id`.** Multiple `<card>` elements with the same `id` are
    merged and their slots combined. So `id` must be unique per distinct image.
  - `sourceType`: `Google Drive` (default), `Local File`, or `AWS S3`.
- **Image resolution for a card** (`CardImage.generate_file_path`):
  1. If `id` is the path of an existing file (absolute, or relative to the tool's
     working directory), use it as a local file.
  2. Else, with `name` set, use `<working_dir>/cards/<sanitized name>`; if that file
     exists, it is used without downloading.
  3. Else, try `<working_dir>/cards/<name stem> (<id>).<ext>`, downloading from Google
     Drive by `id` if missing.
- **`<cardback>`:** an id (same resolution as above) used to fill all back slots not
  listed in `<backs>`. If absent the tool logs a warning and back slots stay empty.

## Implications for this project

- We render local PNGs into `<project>/cards/`, which is exactly the directory the
  desktop tool looks in when run from the project directory. Rule 2 above is why the
  current output works at all, even though our `<id>` is not a Drive ID.
- Preferred: emit `<sourceType>Local File</sourceType>` and set `<id>` to the PNG path
  relative to the project directory (e.g. `cards/shark_sol_ring_c21_263.png`), or keep
  `<name>` matching the file in `cards/`. Either way, ids must be unique per printing.
  Current ids (sanitized front name) merge different printings: backlog #3.
- Emit one `<card>` per distinct image with all its slots, not one per copy.
- Assign slots deterministically (decklist order), not in worker completion order.
- Only include cards that were actually rendered; report the rest as failed instead
  of leaving slots empty without notice.
- Double-faced cards: the front image goes in `<fronts>`, the back image in `<backs>`
  with the same slots. Single-faced cards get the common `<cardback>`.
- Write `stock` explicitly (default `(S30) Standard Smooth`) and `foil` as `true`/`false`.

## Testing

Golden-file tests in `pkg/mpc/testdata/*.xml`: build an order from a fixed card list,
marshal it, compare. Cover: counts > 1 (slot lists), two printings of the same name,
double-faced card with back, quantity at bracket boundaries (18, 19, 612, 613), and
XML escaping of names with apostrophes and ampersands.

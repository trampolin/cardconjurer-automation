---
name: render-7ed
description: Native Go renderer for Magic cards in the 7th edition frame (pkg/render) - Card model, Render API and options, frame selection ported from CardConjurer's Seventh pack, layout values, rich text (mana symbols, reminder and flavor italics, shrink to fit), basic land glyph, planeswalkers (ability blocks, vintage vector loyalty shields, starting loyalty), embedded assets, MPC bleed, golden image tests and the visual review loop. Use when changing, testing or reviewing pkg/render, adding a card layout, mapping Scryfall data to render.Card, or judging rendered cards.
---

# 7th edition renderer (`pkg/render`)

Design, user decisions and phases: `docs/design-renderer.md`. Open issues:
`docs/backlog.md` ("Renderer"). Uncovered card layouts and symbols:
`docs/special-layouts.md`. Reference code (read-only, `docs/reference/cardconjurer/`):
`packSeventh.js` (frames, bounds, fonts, sizes), `creator-23.js`
(`cardFrameProperties` 577-755, `autoSeventhEditionFrame` ~1465,
`makeSeventhEditionFrameByLetter` ~2929, `writeText` 3368-~3943, Scryfall import
~4772-4930), `packPlaneswalkerSeventh.js` and `versionPlaneswalker.js` (planeswalker
text boxes and CardConjurer's shield geometry).

Priority set by the user: a good-looking 7th edition card, not pixel parity with
CardConjurer. Visual decisions are the user's; offer comparison goldens.

## API

```go
r := render.New()                       // safe for concurrent use, caches assets
img, err := r.Render(card, art, opts...) // *image.RGBA, 1644 x 2244
img, err := render.Render(card, art)     // shared default renderer
```

- `render.Card`: `Name`, `ManaCost` (`{3}{W}{W}`), `TypeLine` (`Creature — Angel`,
  em dash U+2014), `OracleText` (`\n` between abilities), `FlavorText`, `Power`,
  `Toughness`, `Loyalty` (planeswalkers; text, e.g. `3`, `X`), `Colors`,
  `ColorIdentity` (used for land frames), `Artist`, `BottomLine` (empty =
  `DefaultBottomLine` "Proxy - not for sale"). Values follow Scryfall's wording.
  `pkg/scryfall.ToRenderCard` maps `loyalty`; it accepts only layout `normal`.
- `art` may be nil (art box filled dark gray). Art is cover-fit and centered.
- Options: `WithoutBottomLine()`, `WithArtFill(color)` (nil ignored),
  `WithDarkTextOnWhite()` (black title/type/P/T/artist/bottom, no shadow, only frame
  letter `w`, not lands), `WithModernTapSymbol()` (default `{T}` is the old-style
  `symbols/oldtap.svg`). Nil options are skipped.
- Errors (wrapped, check with `errors.Is`): `ErrUnsupported` (unknown symbol or
  color, split cost with ` // `), `ErrInvalidCard` (no name or type line),
  `ErrTextOverflow` (field does not fit at the smallest size). Never panic.

## Output geometry

- Card 1500 x 2100 px (600 DPI, native size of the frame PNGs; `c.png` is
  2010 x 2814 and scaled down). `render.DPI(1500)` = 600.
- MPC bleed 0.12 in per side = 72 px, output 1644 x 2244 = 2.74 x 3.74 in. The
  7th edition border is black, so bleed and card corners are filled black.
- Layout boxes are fractions of the card (`geometry.go`), from `packSeventh.js`, except
  the artist line (moved to y=1888/2100, size 0.023, to clear the bottom line).
  New geometry is always written as fractions of the card size, never as absolute
  pixels; a comment may state the resulting pixels at 1500 x 2100.
- Outer frame edges at 1500 x 2100 (first non-black pixel): left x = 80, bottom
  y = 2017.

## Frames (`frame.go`)

Port of `cardFrameProperties` with `style == 'Seventh'`:
- Colors are validated (W/U/B/R/G only), deduplicated and sorted WUBRG, then
  CardConjurer's `pairsToSwap` table applies; the result equals CardConjurer for
  Scryfall-ordered input.
- Non-land: 1 color -> that letter, 2+ -> `m` (gold), else artifact `a`, else `c`.
- Land: frame `l`; rules box `<color>l` for 1 color; 2 colors -> left `<c1>l`, right
  `<c2>l` blended over a soft 40-60% ramp (no `maskRightHalf.png`), pinline `l`;
  0 or 3+ colors -> `l`.
- Layers bottom to top: border, trim, frame, rules, rules-right, pinline, each masked
  by an SVG from `assets/frames/*.svg` (even-odd rasterized per contour with XOR).

## Text (`richtext.go`, `layout.go`, `draw.go`)

- Fonts: title `goudy-medieval.ttf`; everything else `mplantin.ttf` /
  `mplantin-i.ttf`. Kerning from the font's `kern` table (via `font.Drawer`).
- Straight quotes become curly. `\r` dropped; tabs and other whitespace become
  spaces; one-line fields turn newlines into spaces.
- Mana symbols `{X}` map to `assets/symbols/<key>.svg` (hybrid/Phyrexian 1.2x, like
  CardConjurer); inline size 0.78 x font size. Unknown symbol -> `ErrUnsupported`.
  Known gaps (backlog #66): `{P}` (pawprint) maps to the Phyrexian glyph, `{PW}` and
  `{½}` are not mapped.
- Reminder text in parentheses and the flavor text are italic; an unclosed `(` is not
  italicized; `*` in flavor toggles italics. Ability-word prefixes before ` — ` are
  italic with a small exemption list.
- Rules box: paragraph gap 0.35 x size, flavor after a blank line pulled up 30/2814;
  greedy wrap, shrink 1 px at a time until it fits; vertically centered.
- One-line fields (title, mana cost, type, P/T, artist, bottom) never wrap, they
  shrink to their width. Title, type, P/T, artist and bottom line are white with a
  plain offset shadow, no blur (black without shadow under `WithDarkTextOnWhite`);
  the mana cost is symbols only, without shadow. P/T only when both values are set.
- MPlantin has a U+2212 (minus sign) glyph entry that draws nothing: draw the en dash
  instead (`pwCostText`, `substMinus`).

## Basic lands (`basic.go`)

- Detected from the type line: it must contain `Basic` and `Land` and, after an em
  dash, ` -- ` or ` - `, exactly one basic land subtype (Plains W, Island U, Swamp B,
  Mountain R, Forest G, Wastes C). Without a separator only `Basic`, `Snow`, `Land`
  are allowed, which gives Wastes (`c`): real Wastes is just `Basic Land`. Other
  words before the separator are not checked (backlog #38).
- No rules or flavor text. The mana glyph without its circle (circle stripped from
  the symbol SVG; `glyphMask` errors if the structure is unexpected), fit into
  0.28 x 0.20 of the card, centered in the rules box, filled with
  `basicGlyphColors` (G #2f7a45 matches the real 7ED Forest in
  `assets/examples/7ed-328-forest.webp`; the others are unverified picks), with a
  6 px white highlight up/left and black shadow down/right.

## Planeswalkers (`planeswalker.go`, `pwshield.go`)

Single-faced planeswalkers (Scryfall layout `normal`). Transform and modal DFC
planeswalkers still fail in `pkg/scryfall` with their layout. Decisions and history:
`docs/design-renderer.md`, section "Planeswalkers".

- Detection: `isPlaneswalker` - `Planeswalker` as an exact word among the type-line
  words before the em dash (subtype-only matches and `Planeswalkers` do not count).
- Frame, art, title, mana cost and type line are the normal 7th edition ones (frame
  by colors as for any card). No P/T is drawn for planeswalkers; `Loyalty` on a
  non-planeswalker is ignored.
- Parsing (`parsePWAbilities`): one ability per Oracle line. A line starting with
  `+N`, `−N`, `+X`, `−X` or `0` followed by `:` (spaces around the colon allowed) is a
  loyalty ability; the minus may be U+2212 (Scryfall), en dash or hyphen and is
  normalized to U+2212. An unsigned number (`3:`) or a colon later in the line is a
  static line. Blank lines are skipped. The cost prefix is not repeated in the text.
- Layout: one block per ability, text box x 0.18 (with cost) or 0.136 (static, no
  shield), right edge 0.872, between y 0.6067 and 0.8791. One shared font size starts
  at the rules size and shrinks 1 px at a time until every block fits; free space is
  spread evenly above, between and below the blocks (minimum gap 0.45 x size), else
  `ErrTextOverflow`. Flavor text (rare) is a last full-width italic block. Thin dark
  divider lines (about 3 px, inset 0.02 from the rules box edges) sit in the middle of
  each gap between blocks, none above the first or below the last.
- Cost shields (`drawShield`, vector, no image assets; CardConjurer's PNG shields and
  Beleren were dropped as too modern): convex polygons rasterized with 4 x 4
  supersampling. `+` points up, `−` points down, `0` is flat (chamfered corners).
  Ability shield 0.098 W x 0.048 H, center x `pwCostX` 0.1097 W (about 11 px gap to
  the left frame edge), vertically centered on its block. Fill: an opaque patch of the
  card's rules box texture (the frame image of the first `rules` layer), taken around
  (0.5 W, 1560/2100 H) and moved with each shield, multiplied by 0.92. Edges: 4.5 px
  black outline, 6 px raised bevel (white top/left alpha 0.70, black bottom/right
  alpha 0.65), drop shadow 4 px down/right at alpha 0.35. No colon, no gloss.
- Numbers on shields: MPlantin, black, no shadow, on every frame and also under
  `WithDarkTextOnWhite`; centered by ink bounds (`font.BoundString`) on the face
  center (shifted 0.06 x height towards the flat side of `+`/`−`); size 0.030 H for
  costs, 0.036 H for the loyalty; shrinks while the ink is wider than 62% of the
  shield, always measured at the drawn size.
- Starting loyalty: flat shield 0.1233 W x 0.058 H centered on the P/T box center,
  raised by 0.0017 H (about 11.6 px gap to the bottom frame edge). No shield when
  `Loyalty` is empty.
- Footer: with a loyalty shield the artist and bottom lines use a narrower centered
  box (`pwFooterBox`, x 0.1926, w 0.6148) ending 10 px left of the shield; long lines
  shrink, normal ones render as before.
- Open visual points (do not change without the user): two-digit costs nearly fill
  the shield; neighboring shields nearly touch on cards with short abilities; the
  first ability line sits close to the rules box top on some cards; a shield is
  centered on its whole block, not on the first line.
- Unused assets from the dropped design may still be on disk and embedded
  (`assets/frames/planeswalker/*.png`, `assets/fonts/beleren-bsc.ttf`, backlog #43);
  do not reference them.

## Assets (`assets.go`)

- `//go:embed assets/frames assets/fonts assets/symbols` (whole directories, incl.
  subdirectories). Assets are provided by the user and read-only for agents.
  `assets/examples/` holds reference scans; it is not embedded.
- Caches: generic `onceCache` with per-key `sync.Once` (errors cached on purpose,
  inputs are embedded). Fonts parsed once per Renderer; font faces are per render
  (not concurrency safe). Symbol and glyph caches keyed by (file, w, h).
- SVGs via `oksvg` + `rasterx` (pinned 2022 versions). Known oksvg quirks with
  workarounds: even-odd fill ignored (per-contour XOR), implicit repeated arc commands
  (`explicitArcs`), omitted fill-rule treated as even-odd; use `IgnoreErrorMode`.

## Tests

- Fixtures in `fixtures_test.go` (Scryfall data as Go literals): the spike cards,
  `planeswalkerFixtures` (Liliana of the Veil isd 105, Kaito Shizuki neo 226 with a
  static first line, Ugin frf 1 with `−X`/`−10`, Jace, the Mind Sculptor wwk 31 with
  four abilities incl. `0`/`−12`, Teferi, Hero of Dominaria dom 207, Elspeth, Sun's
  Champion ths 9 for the white frame) and `variantFixtures` for option comparisons
  (`serra-angel-dark`, `planeswalker-elspeth-dark`).
- Planeswalker tests: `planeswalker_test.go` (parsing, detection, shapes, centering,
  shield fill patch, gaps to the frame edges, footer box), `planeswalker_edge_test.go`
  and `pwshield_edge_test.go` / `pwshield_gaps_test.go` (tester edge cases: odd costs
  and loyalty values, overflow, all frame colors, ink stays inside its shield,
  concurrency).
- Goldens: `testdata/golden/<name>.png`, stored at half resolution (822 x 1122,
  exact 2x2 box average). Compare: per-channel tolerance 8, at most 0.05% differing
  pixels. Synthetic art (gradient, 100 px grid, red border, diagonal) shows cropping.
- Regenerate only when the output is meant to change:
  `go test ./pkg/render -run TestGolden -update`. Before that, run
  `go test ./pkg/render -run TestGolden` and confirm only the expected goldens fail;
  afterwards read every changed golden with the Read tool and report which changed and
  why. An unexpected change means stop.
- The tester never regenerates goldens. Stale goldens cannot be deleted by agents;
  report them under "Files to delete".
- Concurrency: `go test -race ./pkg/render` takes about 6-9 minutes; use
  `-timeout 15m`.
- Unit tests for pure logic (frame choice, tokenizing, wrap/shrink, geometry, basic
  land and planeswalker detection, ability parsing) beside the golden tests; no
  network.

## Adding a layout or feature

1. Record the user's decision in `docs/design-renderer.md` first; check
   `docs/special-layouts.md` for what the layout needs.
2. Find the CardConjurer frame pack (`js/frames/pack*.js` in the CardConjurer repo)
   and ask the user to copy needed assets into `pkg/render/assets/` and reference JS
   into `docs/reference/cardconjurer/`. Prefer 7th edition or retro-frame packs;
   modern assets and fonts (e.g. Beleren, glossy icons) were rejected as too modern
   for planeswalkers, so expect the user to want a vintage look.
3. Extend `render.Card` only as needed; unsupported layouts must keep failing with
   `ErrUnsupported` until implemented.
4. Add a fixture and golden per new visual case; show the goldens to the user.
5. For style choices, render comparison goldens through an unexported, test-only
   option (no exported API, no CLI flag) wired into `variantFixtures`, so the losing
   variants and their code can be removed cleanly after the user decides. List the
   stale goldens for deletion.

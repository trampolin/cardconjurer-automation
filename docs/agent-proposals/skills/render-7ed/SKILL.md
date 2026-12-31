---
name: render-7ed
description: Native Go renderer for Magic cards in the 7th edition frame (pkg/render) - Card model, Render API and options, frame selection ported from CardConjurer's Seventh pack, layout values, rich text (mana symbols, reminder and flavor italics, shrink to fit), basic land glyph, embedded assets, MPC bleed, golden image tests and the visual review loop. Use when changing, testing or reviewing pkg/render, adding a card layout, mapping Scryfall data to render.Card, or judging rendered cards.
---

# 7th edition renderer (`pkg/render`)

Design, user decisions and phases: `docs/design-renderer.md`. Open issues:
`docs/backlog.md` ("Renderer"). Reference code (read-only):
`docs/reference/cardconjurer/packSeventh.js` (frames, bounds, fonts, sizes) and
`creator-23.js` (`cardFrameProperties` 577-755, `autoSeventhEditionFrame` ~1465,
`makeSeventhEditionFrameByLetter` ~2929, `writeText` 3368-~3943, Scryfall import
~4772-4930).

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
  `Toughness`, `Colors`, `ColorIdentity` (used for land frames), `Artist`,
  `BottomLine` (empty = `DefaultBottomLine` "Proxy - not for sale"). Values follow
  Scryfall's wording.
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
- Reminder text in parentheses and the flavor text are italic; an unclosed `(` is not
  italicized; `*` in flavor toggles italics. Ability-word prefixes before ` — ` are
  italic with a small exemption list.
- Rules box: paragraph gap 0.35 x size, flavor after a blank line pulled up 30/2814;
  greedy wrap, shrink 1 px at a time until it fits; vertically centered.
- One-line fields (title, mana cost, type, P/T, artist, bottom) never wrap, they
  shrink to their width. Title, type, P/T, artist and bottom line are white with a
  plain offset shadow, no blur (black without shadow under `WithDarkTextOnWhite`);
  the mana cost is symbols only, without shadow. P/T only when both values are set.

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

## Assets (`assets.go`)

- `//go:embed assets/frames assets/fonts assets/symbols`. Assets are provided by
  the user and read-only for agents. `assets/examples/` holds reference scans; it is
  not embedded.
- Caches: generic `onceCache` with per-key `sync.Once` (errors cached on purpose,
  inputs are embedded). Fonts parsed once per Renderer; font faces are per render
  (not concurrency safe). Symbol and glyph caches keyed by (file, w, h).
- SVGs via `oksvg` + `rasterx` (pinned 2022 versions). Known oksvg quirks with
  workarounds: even-odd fill ignored (per-contour XOR), implicit repeated arc commands
  (`explicitArcs`), omitted fill-rule treated as even-odd; use `IgnoreErrorMode`.

## Tests

- Fixtures in `fixtures_test.go` (Scryfall data as Go literals) and
  `variantFixtures` for option comparisons (e.g. `serra-angel-dark`).
- Goldens: `testdata/golden/<name>.png`, stored at half resolution (822 x 1122,
  exact 2x2 box average). Compare: per-channel tolerance 8, at most 0.05% differing
  pixels. Synthetic art (gradient, 100 px grid, red border, diagonal) shows cropping.
- Regenerate only when the output is meant to change:
  `go test ./pkg/render -run TestGolden -update`. Then read every changed golden with
  the Read tool and report which changed and why. An unexpected change means stop.
- The tester never regenerates goldens. Stale goldens cannot be deleted by agents;
  report them under "Files to delete".
- Concurrency: `go test -race ./pkg/render` takes about 5 minutes; use `-timeout 15m`.
- Unit tests for pure logic (frame choice, tokenizing, wrap/shrink, geometry, basic
  land detection) beside the golden tests; no network.

## Adding a layout or feature

1. Record the user's decision in `docs/design-renderer.md` first.
2. Find the CardConjurer frame pack (`js/frames/pack*.js` in the CardConjurer repo)
   and ask the user to copy needed assets into `pkg/render/assets/` and reference JS
   into `docs/reference/cardconjurer/`.
3. Extend `render.Card` only as needed; unsupported layouts must keep failing with
   `ErrUnsupported` until implemented.
4. Add a fixture and golden per new visual case; show the goldens to the user.

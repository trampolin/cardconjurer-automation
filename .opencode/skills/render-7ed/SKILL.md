---
name: render-7ed
description: Native Go renderer for Magic cards in the 7th edition frame (pkg/render) - Card model, Render API and options, frame selection ported from CardConjurer's Seventh pack, layout values, rich text (mana symbols, reminder and flavor italics, shrink to fit), basic land glyph, planeswalkers (ability blocks, vintage vector loyalty shields, starting loyalty, spacing modes), double-faced cards (render.Face, INR retro markers, day/night, MDFC hint line), split cards (Card.Halves, WithSplitArt, rotated halves), embedded assets, MPC bleed, golden image tests and the visual review loop. Use when changing, testing or reviewing pkg/render, adding a card layout, mapping Scryfall data to render.Card, or judging rendered cards.
---

# 7th edition renderer (`pkg/render`)

Design, user decisions and phases: `docs/design-renderer.md`. Open issues:
`docs/backlog.md` ("Renderer"). Uncovered card layouts and symbols:
`docs/special-layouts.md`. Reference code (read-only, `docs/reference/cardconjurer/`):
`packSeventh.js` (frames, bounds, fonts, sizes), `creator-23.js`
(`cardFrameProperties` 577-755, `autoSeventhEditionFrame` ~1465,
`makeSeventhEditionFrameByLetter` ~2929, `writeText` 3368-~3943, Scryfall import
~4772-4930), `packPlaneswalkerSeventh.js` and `versionPlaneswalker.js` (planeswalker
text boxes and CardConjurer's shield geometry). Reference scans (not embedded):
`pkg/render/assets/examples/` (`7ed-328-forest.webp`, `inr-457-delver-of-secrets.webp`,
`inr-457-insectile-aberration.webp`, `apc-128-fire.webp`).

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
  `DefaultBottomLine` "Proxy - not for sale"), `Face` (double-faced cards, zero value
  = single-faced), `Halves` (split cards, see below). Values follow Scryfall's wording.
- Scryfall mapping: `pkg/scryfall.ToRenderFaces(card)` returns one `render.Card` for
  `normal` and `split` (split: one card carrying both halves) and two (front, back) for
  `transform` and `modal_dfc`; every other layout fails with `ErrUnsupported`.
  `ToRenderCard` is the `normal`-only mapping it uses. Loyalty is mapped.
- `art` may be nil (art box filled dark gray). Art is cover-fit and centered. For split
  cards `art` must be nil (`ErrInvalidCard` otherwise); their art comes from
  `WithSplitArt`.
- Options: `WithoutBottomLine()`, `WithArtFill(color)` (nil ignored),
  `WithDarkTextOnWhite()` (black title/type/P/T/artist/bottom, no shadow, only frame
  letter `w`, not lands), `WithModernTapSymbol()` (default `{T}` is the old-style
  `symbols/oldtap.svg`), `WithSplitArt(first, second)` (art per split half, nil = art
  fill; ignored for other cards). Nil options are skipped.
- Errors (wrapped, check with `errors.Is`): `ErrUnsupported` (unknown symbol or
  color, split cost with ` // ` on a single card, split card with 3+ halves),
  `ErrInvalidCard` (no name or type line, inconsistent `Face` data, split misuse),
  `ErrTextOverflow` (field does not fit at the smallest size; in practice only
  one-line fields such as the title, rules text shrinks down to 8 px, backlog #77).
  Never panic.
- `Render` adds the bleed; the unexported `renderCard` draws one normal card at
  1500 x 2100 without bleed (used for normal cards and for each split half).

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
  y = 2017 (83 px from the bottom). Top and right are assumed symmetric, not measured
  (backlog #76).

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
  italic with a small exemption list, also flavor words on modal bullet lines
  (`• Archery — ...`); bullet, em dash and mode text stay roman.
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

Single-faced planeswalkers (layout `normal`) and planeswalker faces of double-faced
cards (e.g. Jace, Vryn's Prodigy // Jace, Telepath Unbound). Decisions and history:
`docs/design-renderer.md`, sections "Planeswalkers" and "Double-faced cards".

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
  shield), right edge 0.872, between y 0.6067 and 0.8791 (above the MDFC hint divider
  on modal faces). Flavor text (rare) is a last full-width italic block. Thin dark
  divider lines (about 3 px, inset 0.02 from the rules box edges) sit in the middle of
  each gap between blocks, none above the first or below the last.
- Spacing modes (`pwSolve`, `pwSearch`): one shared font size, searched from the rules
  size downwards.
  1. Spacious: every costed block is at least a shield height tall. Kept whenever its
     size is at least `pwSpaciousMinShare` (0.85) of the rules default size or at
     least `pwSpaciousNearBest` (0.90) of the best tighter layout (user decision;
     Liliana, Jace, Kaito, Ugin use it).
  2. Tighter: shields may reach into the gaps between blocks and the free space above
     the first and below the last block (inside the rules box); neighboring shields
     never overlap (centers at least a shield height plus a small gap apart). Then
     shields shrink step by step down to `pwMinShieldScale` (0.75) before the text
     shrinks (Tibalt, Cosmic Impostor).
  3. `pwSolvePlain`: last resort, text-height blocks, shields may touch.
  No fit at all -> `ErrTextOverflow`.
- Cost shields (`drawShield`, vector, no image assets; CardConjurer's PNG shields and
  Beleren were dropped as too modern): convex polygons rasterized with 4 x 4
  supersampling. `+` points up, `−` points down, `0` is flat (chamfered corners).
  Ability shield 0.098 W x 0.048 H (times the shield scale), center x `pwCostX`
  0.1097 W (about 11 px gap to the left frame edge), vertically centered on its block.
  Fill: an opaque patch of the card's rules box texture (the frame image of the first
  `rules` layer), taken around (0.5 W, 1560/2100 H) and moved with each shield,
  multiplied by 0.92. Edges: 4.5 px black outline, 6 px raised bevel (white top/left
  alpha 0.70, black bottom/right alpha 0.65), drop shadow 4 px down/right at alpha
  0.35. No colon, no gloss.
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
  the shield; the first ability line sits close to the rules box top on some cards; a
  shield is centered on its whole block, not on the first line.
- Unused assets from the dropped design may still be on disk and embedded
  (`assets/frames/planeswalker/*.png`, `assets/fonts/beleren-bsc.ttf`, backlog #43);
  do not reference them.

## Double-faced cards (`card.go` `Face`, `dfcmarker.go`, `mdfchint.go`)

Scryfall layouts `transform` and `modal_dfc`. Each face is rendered as its own normal
card (own name, cost, type, text, flavor, P/T, loyalty, colors, artist; card-level
color identity for land faces); the pipeline writes two PNGs. Decisions:
`docs/design-renderer.md`, "Double-faced cards". No color indicator (user decision).

- `render.Face{Kind, Back, DayNight, OtherTypeLine, OtherManaCost}`. `Kind` is
  `FaceNone` (zero, single-faced), `FaceTransform` or `FaceModal`. `Face.validate`
  returns `ErrInvalidCard` for face data on `FaceNone`, `DayNight` on a modal face, a
  modal face without `OtherTypeLine`, or an unknown kind.
- Mapping (`pkg/scryfall.ToRenderFaces`): front = `card_faces[0]`, back =
  `card_faces[1]`; a face whose type line has `Battle`, `Saga`, `Class` or `Case` fails
  the whole card with `ErrUnsupported`. `DayNight` is set for werewolves only
  (`isDayNight`: a face with the `Werewolf` subtype or the `Daybound`/`Nightbound`
  keyword; older sun/moon cards get the triangle, backlog #73).
- Markers (always on, INR retro style: light grey fill `#c8c8cc`, thin dark outline
  `#2a2a2e`), reference `assets/examples/inr-457-*.webp`:
  - Transform front: small triangle (0.033 W x 0.021 H) pointing up, directly left of
    the title (title moves right). Transform back: pointing down at the right end of the
    title bar (left of the mana cost if any); the title keeps its normal start and is
    shortened so it never runs into the marker or the cost (`limitTitle`).
  - Day/night (werewolves): grey sun on the front, crescent moon on the back, both left
    of the title; the sun is slightly larger than the triangle, with eight short,
    thick rays.
  - Modal: equilateral triangle with the same visual weight, pointing right on the
    front and left on the back, left of the title.
- MDFC hint line (`FaceModal` only, always on): at the bottom of the rules box a thin
  divider, below it the other face's type line in italic MPlantin (0.028 H) and its
  mana cost right-aligned (symbols 0.78 x 0.034 H). The rules text area ends
  `hintZoneH + hintTextGap` above the rules box bottom.

## Split cards (`split.go`)

Scryfall layout `split` with two halves side by side: classic split (Fire // Ice),
fuse (Armed // Dangerous; the `Fuse (...)` line stays in each half's text, no fuse bar)
and Rooms. Aftermath (card keyword `Aftermath`) and 3+ halves fail with
`ErrUnsupported`. Decisions: `docs/design-renderer.md`, "Split cards"; reference scan
`assets/examples/apc-128-fire.webp`.

- `Card.Halves []Card` (exactly two; fewer -> `ErrInvalidCard`, more ->
  `ErrUnsupported`) makes a split card. Of the outer card only `Halves`, `BottomLine`
  and `Name` (error messages) are used; outer `Face` must be zero and `art` nil
  (`ErrInvalidCard`). Halves must not have `Halves` or a `Face`.
- Each half is drawn by `renderCard` as a complete normal card at 1500 x 2100, turned
  90 degrees counter-clockwise (`rotateCCW`: title bar on the left, text reads bottom
  to top) and scaled (CatmullRom, about 0.69) so its visible frame fills one half of the
  portrait card. First half (`card_faces[0]`) at the bottom, second at the top. Shared
  black outer border and gutter both equal the normal border (80/1500 W,
  `splitBorder`, `splitGutter`); each half paints only its side of the gutter's middle.
- Proportions are those of a scaled normal 7ED card (art about 1.24:1), not the scan's
  wider art and taller rules box (user decision after the golden review).
- Half colors (`splitHalfColors`): the colored symbols (W/U/B/R/G, incl. hybrid and
  Phyrexian) of the half's own mana cost, WUBRG order; Scryfall split faces have no
  `colors`. Without a colored symbol the half's `Colors` (the card colors, set by
  `pkg/scryfall`) are the fallback, so a colorless half of a two-color card gets gold
  (backlog #75).
- Footer: each half has its own `Illus.` line; the bottom text is the outer
  `BottomLine`, drawn once on the second (top) half; `WithoutBottomLine()` removes it.
  Other options (`WithDarkTextOnWhite`, `WithModernTapSymbol`, `WithArtFill`) apply to
  both halves.
- Art: `WithSplitArt(first, second)`. The pipeline uses custom artwork by half name,
  else `pkg/scryfall.SplitArtHalves` cuts the card's top-level `art_crop` (one wide
  upright image, first half's art left, second right; live-checked on Fire // Ice, no
  seam, `splitArtCenterTrim` = 0, backlog #78).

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
  (`serra-angel-dark`, `planeswalker-elspeth-dark`, `wrath-of-god-dark`).
- `dfcFixtures` (`dfc_fixtures_test.go`): Delver of Secrets, Jace, Vryn's Prodigy
  (planeswalker back), Huntmaster of the Fells (day/night), Shatterskull Smashing,
  Esika, Valki (modal) - goldens `dfc-*-front/back`, `mdfc-*-front/back`.
- `splitFixtures` (`split_test.go`): Fire // Ice, Armed // Dangerous, Bottomless Pool //
  Locker Room - goldens `split-*`; split goldens pass nil `art` and `WithSplitArt`.
- Topic tests: `planeswalker_test.go`, `planeswalker_edge_test.go`,
  `pwshield_edge_test.go`, `pwshield_gaps_test.go`, `pwminblock_test.go`;
  `dfcmarker_test.go`, `dfcmarker_edge_test.go`, `mdfchint_test.go`,
  `mdfchint_edge_test.go`; `split_test.go` (colors, layout, rotation, misuse, bottom
  line, option regions), `split_edge_test.go` (tester edge cases, concurrency).
- Goldens: `testdata/golden/<name>.png`, stored at half resolution (822 x 1122,
  exact 2x2 box average). Compare: per-channel tolerance 8, at most 0.05% differing
  pixels. Synthetic art (gradient, 100 px grid, red border, diagonal) shows cropping.
- Regenerate only when the output is meant to change:
  `go test ./pkg/render -run TestGolden -update` (narrow with
  `-run TestGolden/<prefix>` when only new goldens are added; the flag goes outside
  the `-run` string). Before that, run `go test ./pkg/render -run TestGolden` and
  confirm only the expected goldens fail; afterwards read every changed golden with
  the Read tool and report which changed and why. An unexpected change means stop.
- The tester never regenerates goldens. Stale goldens cannot be deleted by agents;
  report them under "Files to delete".
- Plain `go test ./pkg/render` takes about a minute. Concurrency:
  `go test -race ./pkg/render` takes about 15 minutes; use `-timeout 40m`
  (backlog #67).
- Unit tests for pure logic (frame choice, tokenizing, wrap/shrink, geometry, basic
  land and planeswalker detection, ability parsing, face validation, split colors)
  beside the golden tests; no network.

## Adding a layout or feature

1. Record the user's decision in `docs/design-renderer.md` first; check
   `docs/special-layouts.md` for what the layout needs.
2. Find the CardConjurer frame pack (`js/frames/pack*.js` in the CardConjurer repo)
   and ask the user to copy needed assets into `pkg/render/assets/` and reference JS
   into `docs/reference/cardconjurer/`. Prefer 7th edition or retro-frame packs;
   modern assets and fonts (e.g. Beleren, glossy icons) were rejected as too modern
   for planeswalkers, so expect the user to want a vintage look. A real old-frame
   scan in `assets/examples/` (provided by the user) is the best reference; split
   cards needed no new assets (normal frames, rotated).
3. Extend `render.Card` only as needed; unsupported layouts must keep failing with
   `ErrUnsupported` until implemented. Keep existing output pixel-identical.
4. Add a fixture and golden per new visual case; show the goldens to the user.
5. For style choices, render comparison goldens through an unexported, test-only
   option (no exported API, no CLI flag) wired into `variantFixtures`, so the losing
   variants and their code can be removed cleanly after the user decides. List the
   stale goldens for deletion.

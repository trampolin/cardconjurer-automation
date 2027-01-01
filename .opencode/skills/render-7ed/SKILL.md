---
name: render-7ed
description: Native Go renderer for Magic cards in the 7th edition frame (pkg/render) - Card model, Render API and options, frame selection ported from CardConjurer's Seventh pack, hybrid frames (two-color stone blend, split rules box, dark text over the white half), layout values, rich text (mana symbols, reminder and flavor italics, shrink to fit, title gap to the mana cost), basic land glyph, planeswalkers (ability blocks, vintage vector loyalty shields, starting loyalty, spacing modes), double-faced cards (render.Face, INR retro triangle marker, MDFC hint line), split cards (Card.Halves, WithSplitArt, rotated halves), sagas (retro saga frame, hexagon chapter markers, chapter parsing, reminder vs banner, dividers that start at the banner blade, generated artifact/colorless saga frames), embedded assets, MPC bleed, golden image tests and the visual review loop. Use when changing, testing or reviewing pkg/render, adding a card layout, mapping Scryfall data to render.Card, or judging rendered cards.
---

# 7th edition renderer (`pkg/render`)

Design, user decisions and phases: `docs/design-renderer.md`. Open issues:
`docs/backlog.md` ("Renderer"). Uncovered card layouts and symbols:
`docs/special-layouts.md`. Reference code (read-only, `docs/reference/cardconjurer/`):
`packSeventh.js` (frames, bounds, fonts, sizes), `creator-23.js`
(`cardFrameProperties` 577-755, `autoSeventhEditionFrame` ~1465,
`makeSeventhEditionFrameByLetter` ~2929, `writeText` 3368-~3943, Scryfall import
~4772-4930), `packPlaneswalkerSeventh.js` and `versionPlaneswalker.js` (planeswalker
text boxes and CardConjurer's shield geometry), `packOldSaga.js` and `versionSaga.js`
(retro saga bounds, chapter marker and divider geometry). Reference scans (not
embedded): `pkg/render/assets/examples/` (`7ed-328-forest.webp`,
`inr-457-delver-of-secrets.webp`, `inr-457-insectile-aberration.webp`,
`apc-128-fire.webp`, `dom-21-history-of-benalia.png`,
`rvr-363-deathrite-shaman.webp`). The DFC marker was measured on Scryfall's PNGs of
inr 454 (Aberrant Researcher // Perfected Form, 745 x 1040), which are not in the repo.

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
  Sagas need no extra field: they are detected from the type line (`IsSaga`).
- Scryfall mapping: `pkg/scryfall.ToRenderFaces(card)` returns one `render.Card` for
  `normal`, `saga` and `split` (split: one card carrying both halves) and two (front,
  back) for `transform` and `modal_dfc`; every other layout fails with
  `ErrUnsupported`. `ToRenderCard` is the single-face mapping (`normal` and `saga`) it
  uses. Loyalty is mapped.
- `art` may be nil (art box filled dark gray). Art is cover-fit and centered (sagas:
  into the tall saga art box). For split cards `art` must be nil (`ErrInvalidCard`
  otherwise); their art comes from `WithSplitArt`.
- Options: `WithoutBottomLine()`, `WithoutArtistLine()` (omits the `Illus. <artist>`
  line on every layout, both split halves included; nothing else moves, the bottom
  line stays at its position; without the option the line is drawn when `Card.Artist`
  is set. The CLI and the API pass it unless `--artist-line` / `artistLine` is set, so
  the line is off by default there), `WithArtFill(color)` (nil ignored),
  `WithDarkTextOnWhite()` (black title/type/P/T/artist/bottom, no shadow, only frame
  letter `w` and `c`, not artifacts or lands; also on the white and colorless saga frames;
  on a hybrid frame with a white half only the fields over the white half turn black,
  see "Hybrid frames"), `WithModernTapSymbol()`
  (default `{T}` is the old-style `symbols/oldtap.svg`), `WithSplitArt(first, second)`
  (art per split half, nil = art fill; ignored for other cards). Nil options are
  skipped.
- Errors (wrapped, check with `errors.Is`): `ErrUnsupported` (unknown symbol or
  color, split cost with ` // ` on a single card, split card with 3+ halves),
  `ErrInvalidCard` (no name or type line, inconsistent `Face` data, split misuse, saga
  Oracle text without a chapter line), `ErrTextOverflow` (field does not fit at the
  smallest size; in practice only one-line fields such as the title, rules text
  shrinks down to 8 px, backlog #77; sagas also when reminder plus chapters cannot
  fit). Never panic.
- `Render` adds the bleed; the unexported `renderCard` draws one card at 1500 x 2100
  without bleed (used for normal cards and for each split half) and hands saga type
  lines to `renderSaga`.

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
  (backlog #76). The saga frames' left edge at the title row is x = 75.

## Frames (`frame.go`)

Port of `cardFrameProperties` with `style == 'Seventh'`:
- Colors are validated (W/U/B/R/G only), deduplicated and sorted WUBRG, then
  CardConjurer's `pairsToSwap` table applies; the result equals CardConjurer for
  Scryfall-ordered input.
- Non-land: 1 color -> that letter; 2 colors with a two-color hybrid symbol of
  exactly those colors in the mana cost -> hybrid frame (see "Hybrid frames"); other
  2+ colors -> `m` (gold); else artifact `a`, else `c`.
- Land: frame `l`; rules box `<color>l` for 1 color; 2 colors -> left `<c1>l`, right
  `<c2>l` blended over a soft 40-60% ramp (no `maskRightHalf.png`), pinline `l`;
  0 or 3+ colors -> `l`.
- Layers bottom to top: border, (border right), trim, (trim right), frame, (frame
  right), rules, (rules right), pinline, (pinline right), each masked by an SVG from
  `assets/frames/*.svg` (even-odd rasterized per contour with XOR). The right-half
  layers exist only for two-color lands (rules) and hybrids (all five); each sits
  directly over its left layer with the same mask and the 40-60% ramp
  (`compositeLayer`, `rightHalfRamp`).
- Saga type lines are delegated to `selectSagaFrame` (see "Sagas"): one full-card PNG,
  no layers or masks.

## Hybrid frames (`frame.go`, `hybrid.go`)

No hybrid card was printed in the original 7th edition era; the look follows the
first retro-frame hybrid, Deathrite Shaman rvr 363 (`assets/examples/
rvr-363-deathrite-shaman.webp`). Decisions: `docs/design-renderer.md`, "Hybrid
cards". CardConjurer's Seventh pack would give these cards the gold frame.

- Detection (`hasHybridPair`): non-land, non-saga card, exactly two colors after
  normalization, and at least one `{A/B}` or Phyrexian hybrid `{A/B/P}` symbol in the
  (upper-cased) `ManaCost` whose two letters are exactly those colors. Plain colored
  symbols may also be present (Ajani, Sleeper Agent `{1}{G}{G/W/P}{W}`). A hybrid
  pair of other colors, 3+ colors (Reaper King), mono-hybrid `{2/W}` and `{W/P}` do
  not count. A face or half without a cost (e.g. a two-color DFC back) gets gold.
- Frame: `Frame`, `Pinline` and `Rules` = left color, `FrameRight`, `PinlineRight`
  and `RulesRight` = right color, in the `pairsToSwap` order (`{B/G}` black left,
  `{G/W}` green left, `{W/U}` white left, `{R/W}` red left). The rules box is split
  like a two-color land's (the colored boxes' torn edges then match their side); the
  7th edition gold `m` box (pink-grey, not parchment) was rejected.
- Applies to normal cards, planeswalkers (shields sample the first `rules` layer, i.e.
  the left color's box), DFC faces (own cost and colors) and split halves (colors from
  the half's cost via `splitHalfColors`). Sagas keep the saga frame (`m` for two
  colors); lands are unchanged.
- `WithDarkTextOnWhite` on a hybrid with a white half (`overWhiteHalf`): a field's
  anchor is its left edge if left-aligned, its middle if centered, its right edge if
  right-aligned; anchor < 0.5 W belongs to the left color, > 0.5 W to the right color,
  within 0.01 W of the center stays white. W/U: title and type line black, P/T white;
  G/W: P/T black; artist and bottom line (centered) stay white. Hybrids without a white
  half, and every hybrid without the option, keep white text. Planeswalker numbers
  are black anyway.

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
  (`• Archery — ...`) and saga chapter names (`V — Ultimate End — ...`); bullet, em
  dash and mode text stay roman.
- Rules box: paragraph gap 0.35 x size, flavor after a blank line pulled up 30/2814;
  greedy wrap, shrink 1 px at a time until it fits; vertically centered.
- Known wrap issue (backlog #79): the wrap may break between a word and an adjacent
  mana symbol (`“{T}: Add {C}.”` leaves `“` at a line end), in all rules text.
  Skipped regression test `TestWrapKeepsOpeningQuoteWithSymbol`.
- One-line fields (title, mana cost, type, P/T, artist, bottom) never wrap, they
  shrink to their width. Title, type, P/T, artist and bottom line are white with a
  plain offset shadow, no blur (black without shadow under `WithDarkTextOnWhite`);
  the mana cost is symbols only, without shadow. P/T only when both values are
  non-blank (`hasPT`, trimmed).
- Title gap (all cards, `limitTitle` in `dfcmarker.go`, returns only an error): the
  title box ends `titleCostGap` (0.012 W) left of the mana cost's left edge (cost width
  measured at full `manaSize` incl. symbol spacing, as drawn); a long title then
  shrinks. The limited title is never narrower than `titleMinW` (0.2 W). No cost: box
  unchanged. The DFC marker never limits the title (it sits left of the title box).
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
  `rules` layer; on hybrids the left color's box), taken around (0.5 W, 1560/2100 H)
  and moved with each shield,
  multiplied by 0.92. Edges: 4.5 px black outline, 6 px raised bevel (white top/left
  alpha 0.70, black bottom/right alpha 0.65), drop shadow 4 px down/right at alpha
  0.35. No colon, no gloss. The same code draws the saga chapter hexagons
  (`pwShapeHex`, `drawShieldScaled`).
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

Scryfall layouts `transform` and `modal_dfc`. Each face is rendered as its own card
(own name, cost, type, text, flavor, P/T, loyalty, colors, artist; card-level color
identity for land faces): a normal 7th edition card, a planeswalker, or a saga (a face
with the `Saga` subtype goes to `renderSaga`, e.g. Fable of the Mirror-Breaker front,
the praetors' backs). The pipeline writes two PNGs. Decisions:
`docs/design-renderer.md`, "Double-faced cards" (current marker rule: "DFC marker
simplified"). No color indicator (user decision).

- `render.Face{Kind, Back, OtherTypeLine, OtherManaCost}`. `Kind` is `FaceNone`
  (zero, single-faced), `FaceTransform` or `FaceModal`. `Face.validate` returns
  `ErrInvalidCard` for face data on `FaceNone`, a modal face without `OtherTypeLine`,
  or an unknown kind.
- Mapping (`pkg/scryfall.ToRenderFaces`): front = `card_faces[0]`, back =
  `card_faces[1]`; a face whose type line has `Battle`, `Class` or `Case`
  (`unsupportedFaceWords`) fails the whole card with `ErrUnsupported`. Werewolves and
  other sun/moon cards are plain transform faces (no day/night marker).
- Marker (always on, every face with `Kind != FaceNone`: transform and modal,
  werewolves included; INR retro style measured on inr 454 Aberrant Researcher //
  Perfected Form, in scan units `markerU` = 1/744 W): one triangle 0.0363 W wide and
  0.0269 W tall with a short flat tip and chamfered base corners, fill `#b8bec1`,
  1-scan-px outline `#262628`, a 3-step bevel band (`markerBand`, dark to light) along
  the flat side. **Front points up, back points down** (the back is the front flipped).
  Horizontally centered between the frame's outer left edge (`markerFrameX` =
  80/1500 W) and `titleBox.x`; vertical center `markerCenterY` = 0.0655 H (on the
  title's capitals). Fixed position, not per first letter (the ink of `A`/`P` starts
  2-5 px left of the box; about 13-16 px gap to the marker, 18 px to the frame). The
  title keeps the single-faced title box. Supersampled 4 x 4 (`paintShape`,
  `insetConvex`). Drawn by `drawFaceMarker(dst, f, dy)`; saga faces pass
  `dy = (sagaTitleY - titleBox.y) * H`. On the saga frames the edge at the title row
  is x = 75, so the marker sits about 2.5 px right of the exact midpoint (accepted).
  No sun/moon and no sideways triangles any more.
- MDFC hint line (`FaceModal` only, always on): at the bottom of the rules box a thin
  divider, below it the other face's type line in italic MPlantin (0.028 H) and its
  mana cost right-aligned (symbols 0.78 x 0.034 H). The rules text area ends
  `hintZoneH + hintTextGap` above the rules box bottom. Modal saga faces have no hint
  line (no rules box for it; backlog #81).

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
  (backlog #75). A half whose cost has a two-color hybrid symbol gets the hybrid frame
  (Assure `{G/W}{G/W}` blended, Assemble `{4}{G}{W}` gold).
- Footer: each half has its own `Illus.` line; the bottom text is the outer
  `BottomLine`, drawn once on the second (top) half; `WithoutBottomLine()` removes it.
  Other options (`WithoutArtistLine`, `WithDarkTextOnWhite`, `WithModernTapSymbol`,
  `WithArtFill`) apply to both halves.
- Art: `WithSplitArt(first, second)`. The pipeline uses custom artwork by half name,
  else `pkg/scryfall.SplitArtHalves` cuts the card's top-level `art_crop` (one wide
  upright image, first half's art left, second right; live-checked on Fire // Ice, no
  seam, `splitArtCenterTrim` = 0, backlog #78).

## Sagas (`saga.go`)

Scryfall layout `saga` (incl. `Read ahead` and lands such as Urza's Saga), Saga faces
of `transform`/`modal_dfc` cards, and creature sagas (Final Fantasy summons, with P/T).
No saga was printed in the 1993/1997 frame, so the look is a port of CardConjurer's
retro saga (`packOldSaga.js` + `versionSaga.js`). Decisions and history:
`docs/design-renderer.md`, "Sagas"; reference scan
`assets/examples/dom-21-history-of-benalia.png` (hexagon markers).

- Detection: `IsSaga(typeLine)` (exported, shared with `pkg/scryfall`) - the word
  `Saga` among the words after the em dash (`Enchantment — Saga`,
  `Enchantment Creature — Saga Knight`, `Enchantment Land — Urza's Saga`). Only the
  em dash separates, no ` - ` fallback (Scryfall always sends U+2014).
- Frame (`selectSagaFrame`): one full-card PNG `assets/frames/saga/<x>.png`, drawn over
  the art (transparent art window), no masks. Land type line -> `l` (from the color
  identity), 1 color -> that letter, 2+ -> `m` (no two-color split), colorless
  non-land -> `a` if `Artifact` is among the card types before the em dash
  (`isArtifact`), else `c`. `a.png` and `c.png` are generated (see below); the others
  are CardConjurer's `img/frames/old/saga/*.png`.
- Geometry (fractions, from `packOldSaga.js`): art `sagaArtBox` x 0.5334, y 0.1091,
  w 0.3734, h 0.722 (portrait; cover-fit); title y `sagaTitleY` 0.0505; mana cost y
  0.0562 (`sagaManaBox`); type line `sagaTypeBox` y 0.8391; reminder box
  `sagaReminderBox` x 0.1, y 0.1043, w 0.3667, h 0.1772, size 0.0281; chapter text
  `sagaChapterX` 0.1447, `sagaChapterW` 0.32, from `sagaChapterTop` 0.2896 to
  `sagaChapterBottom` 0.825, size `sagaSize` 0.0305; dividers end at
  `sagaDividerRight` 0.4841 (726 px), thickness 0.0029 H, color `#302a22` alpha 0x90.
  Artist and bottom lines are the normal ones.
- Divider left end (user decision): each divider starts exactly at the banner blade's
  outer right edge at its own height, with no overlap and no visible gap.
  `sagaBladeEdge(y)` is a piecewise-linear edge in card fractions, measured from the
  frames with `bannerRightEdges`. At 1500 x 2100 the first free pixel is 188 down to
  row ~607, runs linearly to 184 at row 643, stays 184 down to row 1649, then tapers
  to 137 at row 1734 (the tip). `sagaDividerX0` takes the largest edge over the rows a
  divider covers and rounds up. Real dividers never reach the taper (the last block is
  at least one marker tall). The saga frames all share this blade geometry; a new saga
  frame must match it or the breakpoints must be re-measured.
- Parsing (`parseSagaText`): a chapter line is roman numerals I-X separated by commas,
  an em dash, then text (`sagaChapterRe`); invalid numerals (`IIII`) make the line a
  plain line. Numerals come from the text, not from counting: `I, III —` and `II, IV —`
  (Blink) or `I, II, III, IV, V, VI —` (Long List of the Ents) work. Lines before the
  first chapter are the reminder (lore counter reminder, `Read ahead ...`, additional
  costs such as Greatest Show in the Multiverse). A `•` line directly after a chapter
  belongs to that chapter. Other lines after the first chapter are "extra" (keyword
  lines like `Flying`, `Indestructible`) and are drawn with the reminder, after it.
  Flavor text becomes a last block without markers. No chapter line ->
  `ErrInvalidCard`.
- Reminder placement (`sagaSolve`, user decision): the reminder block (reminder +
  extra lines) shrinks to at most `sagaReminderMinScale` (0.8) of its size. It stays
  in the wide column (x 0.1, w 0.3667) only when the whole block, centered in the box,
  ends above `sagaBannerFreeY` (0.2667 H, where the banner's curved top reaches the
  column; measured from the frames in `sagabanner_test.go`). Otherwise the whole block
  moves to the chapter column (x 0.1447, w 0.32), never a line-wise indent. If it still
  overflows the box it grows downward and the chapter area starts `sagaReminderGap`
  below it.
- Chapters: one shared font size shrinks 1 px at a time; at each size the markers are
  tried at scale 1.0 down to `sagaMinMarkerSc` (0.75) in 0.05 steps before the text
  shrinks. A block is its text height plus `sagaTextGap` (0.5 x size) clear space to
  the dividers above and below, or its marker stack (`n x sagaMarkerStep 0.0716 H x
  scale`) if taller. The free space of the chapter area is shared equally, so blocks
  fill the column down to 0.825 (cards with 2-3 blocks get air, as on the printed
  History of Benalia). A divider above every block, including the first.
- Chapter markers: pointy-top hexagons (`pwShapeHex`) in the planeswalker shield
  style, 0.0787 W x 0.0629 H from x 0.05, one per numeral, stacked 0.0716 H apart and
  centered on their block; numeral in MPlantin, black, 0.0324 H x scale, centered by
  ink bounds. Fill: a patch of the saga frame's own text box (`sagaShieldTex`, cached
  per frame stem in `assets.sagaTex`, moved to where `drawShield` samples).
- Creature sagas: P/T at the normal 7th edition P/T box (no P/T box in the saga
  frames); artist and bottom lines narrowed to end left of it (`sagaFooterBox`).
- DFC markers: as on normal faces, lowered by the title y difference
  (`drawFaceMarker` with `dy`). The title gap (`limitTitle`) applies as on every card.
- Generated artifact/colorless saga frames: `sagaframe_gen_test.go`
  (`TestGenerateSagaFrames`) composes `a.png`/`c.png` from the normal 7ED `a`/`c`
  frames (stone, rules box texture rotated 90 degrees and scaled) and the structure
  of the existing saga frames (outlines drawn last from the sources, bevel profiles,
  banner recolored from `saga/l` with soft coverage). It runs only with
  `-sagaframes` (default dir `os.TempDir()/sagaframes`) or `-sagaframes-out=<dir>`,
  and asserts: no ghost line in the bottom stone (row luma), solid outlines (0
  violations, no gaps), no tinted fringe or pink pixels, a smooth gold seam, outline
  weight like `saga/w`, and a match with the embedded frames (±1 per channel, at most
  0.01% of pixels differ; arm64 vs amd64 float rounding). Agents write the output only
  to a temp dir; the user copies approved frames into `assets/frames/saga/`.
- Scryfall art: creature saga `art_crop`s contain printed text strips; the pipeline
  trims them (`pkg/scryfall.CreatureSagaArt`, see the `scryfall-api` skill). The
  renderer itself never trims art.

## Assets (`assets.go`)

- `//go:embed assets/frames assets/fonts assets/symbols` (whole directories, incl.
  subdirectories such as `frames/saga/`). Assets are provided by the user and
  read-only for agents. `assets/examples/` holds reference scans; it is not embedded.
- Caches: generic `onceCache` with per-key `sync.Once` (errors cached on purpose,
  inputs are embedded). Fonts parsed once per Renderer; font faces are per render
  (not concurrency safe). Symbol and glyph caches keyed by (file, w, h). Saga marker
  textures (`sagaTex`) keyed by frame stem, shared read-only.
- SVGs via `oksvg` + `rasterx` (pinned 2022 versions). Known oksvg quirks with
  workarounds: even-odd fill ignored (per-contour XOR), implicit repeated arc commands
  (`explicitArcs`), omitted fill-rule treated as even-odd; use `IgnoreErrorMode`.
- The saga frames add about 10 MB to the binary.

## Tests

- Fixtures in `fixtures_test.go` (Scryfall data as Go literals): the spike cards,
  `planeswalkerFixtures` (Liliana of the Veil isd 105, Kaito Shizuki neo 226 with a
  static first line, Ugin frf 1 with `−X`/`−10`, Jace, the Mind Sculptor wwk 31 with
  four abilities incl. `0`/`−12`, Teferi, Hero of Dominaria dom 207, Elspeth, Sun's
  Champion ths 9 for the white frame) and `variantFixtures` for option comparisons
  (`serra-angel-dark`, `planeswalker-elspeth-dark`, `planeswalker-ugin-dark`,
  `wrath-of-god-dark`; saga variants `saga-history-of-benalia-dark`, `saga-bahamut-dark`;
  hybrid variants `hybrid-lavinia-dark`, `hybrid-kitchen-finks-dark`).
- `dfcFixtures` (`dfc_fixtures_test.go`): Delver of Secrets, Jace, Vryn's Prodigy
  (planeswalker back), Huntmaster of the Fells (werewolf, same triangle), Shatterskull
  Smashing, Esika, Valki (modal) - goldens `dfc-*-front/back`, `mdfc-*-front/back`.
- `splitFixtures` (`split_test.go`): Fire // Ice, Armed // Dangerous, Bottomless Pool //
  Locker Room, Assure // Assemble (hybrid half) - goldens `split-*`; split goldens pass
  nil `art` and `WithSplitArt`.
- `hybridFixtures` (`hybrid_test.go`, real Scryfall text): Deathrite Shaman rvr 363
  (B/G), Kitchen Finks shm 229 (G/W), Lavinia, Foil to Conspiracy clu 284 (W/U, white
  left), Ajani, Sleeper Agent dmu 192 (planeswalker, `{G/W/P}` mixed cost) - goldens
  `hybrid-*`.
- `sagaFixtures` (`saga_fixtures_test.go`, real Scryfall text): History of Benalia
  (plus `-dark`), The Flux (VI), Long List of the Ents (six markers), Blink (gold,
  non-contiguous), Urza's Saga (land), The Elder Dragon War (Read ahead), Summon:
  Knights of Round (creature saga, V), Greatest Show in the Multiverse (artifact
  frame, long additional-cost line), Summon: Bahamut (colorless frame, creature),
  Fable of the Mirror-Breaker front/back - goldens `saga-*`, `dfc-fable-*`. Saga
  goldens use the portrait synthetic art `portraitArt()` (320 x 760); the Fable back
  uses the landscape art.
- Topic tests: `planeswalker_test.go`, `planeswalker_edge_test.go`,
  `pwshield_edge_test.go`, `pwshield_gaps_test.go`, `pwminblock_test.go`;
  `dfcmarker_test.go`, `dfcmarker_edge_test.go`, `dfcmarker_pixels_test.go` (marker
  orientation, title area identical to the single-faced card, no marker on split and
  single cards, clear of wide first letters, back title gap with a big cost,
  concurrency), `mdfchint_test.go`,
  `mdfchint_edge_test.go`; `split_test.go` (colors, layout, rotation, misuse, bottom
  line, option regions), `split_edge_test.go` (tester edge cases, concurrency);
  `hybrid_test.go` (selection, layers, dark-text side rule, `overWhiteHalf`, pixels per
  side, split halves), `hybrid_edge_test.go` (tester edge cases: odd costs and colors,
  DFC faces, split pairs, planeswalker shields, dark text sides, concurrency);
  `saga_test.go`, `saga_edge_test.go`, `saga_fix_test.go`, `saga_round_edge_test.go`
  (parsing, frames, solver, markers, DFC faces, concurrency), `sagabanner_test.go`
  (banner boundary via `bannerRightEdges`, reminder column, blade edge function and
  divider start), `sagadivider_edge_test.go` (blade edge monotone and continuous,
  divider start never on the blade incl. grown reminders, other output sizes, rendered
  divider touches the blade), `titlegap_test.go`, `artistline_test.go`
  (`WithoutArtistLine` is pixel-identical to an empty artist on every layout); shared
  helpers in `testhelpers_test.go`; the opt-in frame generator `sagaframe_gen_test.go`.
- Goldens: `testdata/golden/<name>.png`, stored at half resolution (822 x 1122,
  exact 2x2 box average). Compare: per-channel tolerance 8, at most 0.05% differing
  pixels. Synthetic art (gradient, 100 px grid, red border, diagonal) shows cropping.
- Small visual fixes (a few px of a thin line) can stay under the golden tolerance:
  `go test ./pkg/render -run TestGolden` still passes although the output changed.
  Regenerate the affected goldens anyway so they show the fix, and check `git status`
  afterwards: `-update` rewrites every golden it runs, so the real list of changed
  goldens comes from git, not from the test output.
- Regenerate only when the output is meant to change:
  `go test ./pkg/render -run TestGolden -update` (narrow with
  `-run TestGolden/<prefix>` when only new goldens are added, e.g.
  `-run 'TestGolden/(saga|dfc-fable)'`; the flag goes outside the `-run` string).
  Before that, run `go test ./pkg/render -run TestGolden` and confirm only the
  expected goldens fail; afterwards read every changed golden with the Read tool and
  report which changed and why. An unexpected change means stop. The Read tool may
  show a cached image for a path it read before; read the file through an alternate
  path (e.g. `pkg/render/../render/testdata/golden/<file>.png`) after regenerating.
- The tester never regenerates goldens. Stale goldens cannot be deleted by agents;
  report them under "Files to delete".
- Plain `go test ./pkg/render` takes about a minute. Concurrency:
  `go test -race ./pkg/render` takes about 15 minutes; use `-timeout 40m`
  (backlog #67).
- Unit tests for pure logic (frame choice incl. hybrid detection, tokenizing,
  wrap/shrink, geometry, basic land, planeswalker and saga detection, ability and
  chapter parsing, face validation, split colors, title gap, saga blade edge, hybrid
  dark-text side rule) beside the golden tests; no network.

## Adding a layout or feature

1. Record the user's decision in `docs/design-renderer.md` first; check
   `docs/special-layouts.md` for what the layout needs.
2. Find the CardConjurer frame pack (`js/frames/pack*.js` in the CardConjurer repo)
   and ask the user to copy needed assets into `pkg/render/assets/` and reference JS
   into `docs/reference/cardconjurer/`. Prefer 7th edition or retro-frame packs;
   modern assets and fonts (e.g. Beleren, glossy icons) were rejected as too modern
   for planeswalkers, so expect the user to want a vintage look. A real old-frame
   scan in `assets/examples/` (provided by the user) is the best reference; split
   cards needed no new assets (normal frames, rotated). When a frame variant is
   missing (as the artifact/colorless saga frames were), it can be generated from
   existing frames by an opt-in test generator that writes to a temp dir; inspect
   4x zoom crops of outlines and edges (whole-card reads are downscaled and hide
   1 px defects), add measurable assertions, and let the user copy approved files.
   Before describing a scan's look to the user in frame terms, compare it with an
   existing golden of that frame: the 7th edition gold rules box is pink-grey, not
   the parchment a retro scan may show (hybrid cards were first specified wrongly
   because of this). To match a small element of a scan (a marker, a symbol), measure
   it with a throwaway test in `.tmp/<task>/` (`go test ./.tmp/<task>/<dir>` works;
   `./...` skips dot directories) and compare 8x nearest-neighbour crops of the scan
   and the render.
3. Extend `render.Card` only as needed; unsupported layouts must keep failing with
   `ErrUnsupported` until implemented. Keep existing output pixel-identical.
4. Add a fixture and golden per new visual case, with art of the right aspect
   (portrait for tall art boxes); show the goldens to the user.
5. For style choices, render comparison goldens through an unexported, test-only
   option (no exported API, no CLI flag) wired into `variantFixtures`, so the losing
   variants and their code can be removed cleanly after the user decides. List the
   stale goldens for deletion.
6. Frame-shaped geometry (lines or text that must meet a curved frame element such as
   the saga banner) is measured from the frame PNGs in a test helper (like
   `bannerRightEdges`) and written as a small function or constants in card
   fractions, with a test that compares it with the measurement.

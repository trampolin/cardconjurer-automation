# Design: native 7th edition renderer

Status: phase 1 (spike) done 2026-12-31 (`pkg/render`, reviewed, two fix rounds). Phase 2
done 2026-12-31: `pkg/scryfall` client (reviewed, two fix rounds), `pkg/artwork`,
`pkg/pipeline` and the native CLI wiring in `main.go`. Phase 3 done 2026-12-31: the
chromedp path (`pkg/cardconjurer`), its skill and dependencies are removed. Next is
phase 4 (fidelity iterations).

## Goal

Replace the chromedp automation of cardconjurer.app with our own Go renderer that
draws Magic cards in the 7th edition frame, fully offline and deterministic. The output
stays the same: one PNG per card face with MPC bleed, plus the MPC Autofill XML order.
A later step lays the PNGs out as print-ready PDF sheets (like proxxied.com).

Why: driving a public web page is fragile (see the old backlog items about canvas
fingerprints, XHR hooks and quiet periods). The 7th edition frame is a small,
data-driven target, so building it ourselves is less error prone and testable with
golden images.

## Decisions (user, 2026-12-31)

| Topic | Decision |
|---|---|
| Licence | Private, not published. Using CardConjurer code and assets (GPL-3.0, WotC frames, commercial fonts) as reference and embedded assets is fine. |
| Frame | 7th edition only (CardConjurer `packSeventh.js`). |
| Card data | Scryfall, current Oracle wording. Flavor text and artist from the printing in the decklist (set + collector). |
| Artwork | Custom artwork from the artworks folder first (current `findArtwork` rules), fallback to Scryfall `art_crop` of the printing. |
| Set symbol | None for now (maybe a custom set symbol later). |
| Layouts | Start with normal single-faced cards. Everything else (DFC, split, adventure, planeswalker, saga, battle, ...) fails clearly and comes later, one at a time. Planeswalkers (single-faced) are supported since 2026-12-31, see "Planeswalkers" below. Double-faced cards (`transform`, `modal_dfc`) are supported since 2027-01-01, see "Double-faced cards". Split cards (classic, fuse, Rooms) are supported since 2027-01-01, see "Split cards"; aftermath still fails. Sagas (`saga` layout, Saga faces of DFCs, creature sagas) are supported since 2027-01-01, see "Sagas". Two-color hybrid cards get the retro hybrid frame since 2027-01-01, see "Hybrid cards". |
| Quality bar | Priority 1 is a good-looking 7th edition card, not pixel parity with CardConjurer. Expect a few iterations. |
| Order | Renderer first, PDF sheets later. |

### Visual decisions after the first spike review (2026-12-31)

| Topic | Decision |
|---|---|
| Text color on white cards | Original 7th edition uses white text, which is hard to read in print. Option for black title/type/P/T/artist/bottom text on white frames; default off. User compares both via goldens. |
| Rules text size | Keep CardConjurer's starting size (shrinks only when needed). |
| Tap symbol | Old-style tap symbol (`symbols/oldtap.svg`) by default, option for the modern one. Colored mana symbols stay modern. |
| Two-color land rules box | Keep the soft 40-60% gradient. |
| Ability and flavor words | Italic before ` — `, as on real cards, including flavor words on modal bullet lines (`• Archery — ...`, user request 2026-12-31). Bullet, em dash and mode text stay roman. |
| Basic lands | No rules text; the mana glyph without its circle, centered in the rules box at about 0.28 x 0.20 of the card, filled with a per-color solid tint (Forest #2f7a45 matched to the real 7ED Forest, `pkg/render/assets/examples/7ed-328-forest.webp`; other colors derived from the land frames' rules-box border, not yet checked against real cards), with a subtle emboss (dark shadow bottom/right, light highlight top/left). The old-style symbol option was removed (2026-12-31): it rendered badly and real 7ED basics use the modern glyph shape. |

### Scryfall client (user, 2026-12-31)

| Topic | Decision |
|---|---|
| Scope of the first phase-2 change | `pkg/scryfall` only: rate-limited, cached client with batch lookup via `/cards/collection` (set + collector number), `art_crop` download, mapping of the card JSON to `render.Card`. Artwork resolution (custom file first) and CLI wiring follow in a separate change. |
| Rate limiting | Scryfall etiquette (docs checked 2026-12-31): `User-Agent` + `Accept` on every request; `/cards/collection` and the other search-class endpoints at most 2/s, all other API endpoints at most 10/s, shared across goroutines; HTTP 429 pauses all API requests for at least 30 s (or `Retry-After` if longer) with a small bounded retry count; image downloads from `*.scryfall.io` with bounded concurrency. Limiter: `golang.org/x/time/rate` v0.14.0 (last version that supports `go 1.24`). |
| Cache location | `os.UserCacheDir()/cardconjurer-automation/scryfall`, shared by all projects; configurable (tests use a temp dir). |
| Cache lifetime | Card JSON: 7 days, then refetched. Images: kept until deleted, keyed by URL without the `?timestamp` cache buster. |

### CLI wiring (user, 2026-12-31)

| Topic | Decision |
|---|---|
| Legacy path | `main.go` switches to the native pipeline only (no `--renderer` flag) and drops the now meaningless `--base-url` and `--headless` flags. `pkg/cardconjurer` stayed in the tree, unused, until phase 3 deleted it and the chromedp dependency (done 2026-12-31). |
| New CLI flags | `--dark-text-on-white` (default off), `--modern-tap` (default off = old-style tap), `--bottom-text` (default `Proxy - not for sale`), `--scryfall-cache` (default `os.UserCacheDir()/cardconjurer-automation/scryfall`). |
| Live check | After the change, the tester may run one CLI run against Scryfall with 1-3 cards into a temp dir. |
| Dark text scope (user, 2027-01-01) | `--dark-text-on-white` / `WithDarkTextOnWhite` applies to the white frame `w` and to the colorless non-artifact frame `c` (normal cards, planeswalkers, DFC faces, split halves, the colorless saga frame). Artifacts (`a`) and lands (`l`, incl. colorless lands) keep white text. Flag and option names stay unchanged. |
| Artist line (user, 2027-01-01) | The `Illus. <artist>` line is optional and **off by default** in the CLI (`--artist-line` turns it on) and the web UI (checkbox "Artist line", API field `artistLine`, saved in `settings.json`; a missing key means off, so older projects re-render without it). When off, the bottom line stays at its position (1933/2100); the artist line's spot stays empty. Applies to every layout (normal, planeswalker, DFC faces, both split halves, sagas). In `pkg/render` the line stays drawn by default and `WithoutArtistLine()` omits it, so existing goldens are unchanged. |

### Name-list decklists (user, 2027-01-01)

Full rules in `docs/api.md`, "Decklist formats" (shared by CLI and web UI).

| Topic | Decision |
|---|---|
| Input | Besides the 4-column CSV, a plain list of card names, one per line, optional count (`sol ring`, `4 forest`). Accepted by the CLI (any file, e.g. `deck.txt`) and the web UI (text box and upload); the format is detected from the first non-blank line. |
| CSV header wording (2027-01-01) | A CSV header may use any wording (`Quantity,Name,Edition code,Collector number`): a first line with exactly 4 fields followed by a row with an integer first field is CSV. Fixes the regression from the name-list change, which only recognised a `count` header. |
| Printing | Rows without set and number get the **oldest printing**: paper only, no oversized, no gold-bordered reprints (World Championship decks, Collectors' Edition), no memorabilia sets; promos count. |
| Several arts in the oldest set | One printing for all copies: the lowest collector number (`4 forest` -> 4 x lea 294). Other arts via the card modal. |
| Stamped printings (2027-01-01) | Printings whose art carries a date stamp (`promo_types` `datestamped`) or a promo-pack planeswalker stamp (`stamped`) are replaced by the oldest unstamped printing with the same artwork, if one exists. Applies to every printing: oldest picks, pinned name-list rows, 4-column CSV rows and versions chosen in the card modal (user chose "swap to same art" over respecting an explicit pin). Reported example: Arcane Adaptation (pxln 46s / 46p -> xln 46). Web runs rewrite the replaced rows in `<project>.csv`; the CLI never rewrites a CSV input (orchestrator assumption, consistent with "never the input file itself") and only logs the replacement. Contract in `docs/api.md`, "Stamped printings". |
| Extra syntax | `4x Forest` counts; `(SET) 123` at the end pins that printing (Moxfield/Arena exports); comments (`#`, `//`) and section headers (`Deck`, `Sideboard`, `Commander`, ...) are ignored. Orchestrator additions (not asked): cards of all sections are included; a trailing `*F*` / `*E*` is ignored. |
| Web timing | The lookup runs inside the job (RUN returns at once, placeholder tiles while looking up, Stop works); an unknown name fails only its card. |
| Resolved CSV | The found printings are written as a normal CSV: web `<project>/<project>.csv`, CLI `<input stem>.csv` next to the input, so later runs and card edits use them. CLI overwrites an existing file with a warning (orchestrator assumption, not asked) but never the input file itself. |
| Scryfall check (2027-01-01) | `/cards/collection` with `name` identifiers does not match full split names (`Fire // Ice` is not_found), but the exact-name search `!"fire"` finds Fire // Ice; lowercase and missing diacritics match. Hence one `/cards/search` per distinct front name (2/s, about 50 s for a new 100-card deck, cached afterwards). |

### Planeswalkers (user, 2026-12-31)

First layout of phase 6. Inventory of the other layouts: `docs/special-layouts.md`.

| Topic | Decision |
|---|---|
| Base | Port CardConjurer's `packPlaneswalkerSeventh.js` + `versionPlaneswalker.js`: the normal 7th edition frames, masks and art box stay; title, mana cost and type line as on other cards. No real 7ED planeswalker exists, so this is the reference. |
| Scope | Scryfall layout `normal` with `Planeswalker` in the type line. Transform and modal DFC planeswalkers stay unsupported (their layouts still fail). |
| Loyalty cost icons | A shield per ability at the left edge of the rules box, about 11 px inside the left frame edge (see "Shield position"), drawn by us as a vector shape (`pkg/render/pwshield.go`): plus points up, minus points down, 0 flat. Filled with an opaque patch of this card's rules box texture (lightly darkened), black outline, raised bevel (light top/left, dark bottom/right), small drop shadow, no colon. Cost in MPlantin, black, no shadow, on every frame (also under `WithDarkTextOnWhite`), centered by ink bounds; U+2212 is drawn as en dash. Abilities without a cost (static lines) get no shield and use the wider text box. |
| Starting loyalty | The same flat (neutral) shield style, about the size of the ability shields, centered on the P/T box and raised slightly so its bottom (incl. drop shadow) keeps about 11 px (at 1500 x 2100) to the bottom frame edge; number in MPlantin, black, centered by ink bounds. No P/T on planeswalkers. |
| Shield position (user, 2026-12-31) | Ability shields keep a small gap (about 11 px at 1500 x 2100) to the left frame edge instead of touching it (`pwCostX` 0.1097 W instead of CardConjurer's 0.1027 W). On planeswalkers with a loyalty shield the artist and bottom lines use a narrower centered box (x 0.1926, w 0.6148) so long lines shrink before they reach the shield (10 px gap); normal-length lines are unchanged. |
| Ability separation | Ability heights are computed from the text (CardConjurer needs manual heights), one shared font size shrinks until all blocks fit. Thin divider lines between blocks (chosen in the golden review over spacing only and over CardConjurer's modern stripes). |
| Open fine-tuning | Two-digit costs (`−10`, `−12`) fill the cost shield nearly edge to edge; the first ability line sits close to the rules box top on Teferi/Liliana. Not changed yet; revisit on real decklists (phase 4). |
| How we got there (2026-12-31) | 1) Ported CardConjurer's glossy shield PNGs + Beleren; compared on Jace against inline SVG icons, text-only costs, a loyalty shield, dividers and stripes; user kept shields + dividers + loyalty shield. 2) User found the PNG shields and Beleren too modern for 7ED: replaced by vector shields with MPlantin numbers. 3) Fill from the frame texture right under the shield looked transparent; an offset frame-stone patch looked "much better". 4) Compared stone fill against rules box fill (`-textbox` goldens); user picked the rules box fill with black numbers. 5) Shields nudged in: small gap to the left and bottom frame edges. All variant code was removed; the CardConjurer shield PNGs and `beleren-bsc.ttf` are no longer used. |

### Double-faced cards (user, 2026-12-31)

Second layout of phase 6. Status: done 2027-01-01 (reviewed twice, three fix rounds).

| Topic | Decision |
|---|---|
| Scope | Scryfall layouts `transform` and `modal_dfc`, including planeswalker faces (e.g. Jace, Vryn's Prodigy // Jace, Telepath Unbound). A face the renderer cannot draw yet (type line with `Battle`, `Class` or `Case`; e.g. Invasion of Ravnica, which Scryfall reports as `transform`) fails the whole card with `ErrUnsupported`. Saga faces (e.g. Fable of the Mirror-Breaker) render in the saga layout since 2027-01-01 ("Sagas"). `double_faced_token`, `reversible_card`, `meld`, `battle` stay unsupported. |
| Faces | Front = `card_faces[0]`, back = `card_faces[1]`. Each face is rendered as a normal 7th edition card from its own name, cost, type, text, flavor, P/T, loyalty, colors and artist; the card-level `color_identity` is used for land faces (Shatterskull, the Hammer Pass is a red land). Back faces without a mana cost simply have no cost. |
| Color indicator | None. The frame color (from the face's colors) is enough, true to 7th edition. |
| Marker for "has another side" | Always on for DFC faces (no option), drawn in the Innistrad Remastered retro style; current rule in "DFC marker simplified" below. History: first a white glyph with the title's shadow was chosen over a round shield-style badge and over no marker (sun/moon for all transform cards); after the user's INR 457 reference it was replaced by the grey INR style. |
| MDFC hint line | Yes, `modal_dfc` only (chosen 2026-12-31): a small italic MPlantin line at the bottom of the rules box with the other face's type line, its mana cost right-aligned, separated from the rules text by a thin divider. Always on for MDFC faces. Tweaks requested: larger mana symbols in the hint, more room between the rules/flavor text and the divider. |
| Art | Per face: custom artwork by face name first (`pkg/artwork`), else `card_faces[i].image_uris.art_crop`. |
| Rows naming only the front | The back is rendered anyway; its name (file name and MPC `<query>`) comes from Scryfall. |
| Output | Two PNGs per card (front `common.CardFileName`, back `common.CardFileNameBackFace` from the Scryfall back face name, which `report.Result.BackName` carries to `pkg/mpc` and `pkg/api`); the back goes into the MPC `<backs>` with the front's slots. Both faces are rendered in memory before anything is written. |
| Skip existing | Every row goes through the (cached, batched) Scryfall lookup; the layout decides. A DFC is skipped only when front and back files exist, else both faces are rendered. If the lookup fails (network, 429, stop or cancel during the lookup) for a row whose front exists, the old trust-the-disk skip applies. A printing Scryfall reports as not found fails, even when a front file exists. Known limit: in that offline fallback a row naming only the front cannot find its back file (the back name comes from Scryfall), so it is reported without a back (backlog #71). |
| Ability shields on short abilities (user, 2026-12-31) | Neighboring ability shields must not overlap: their centers keep at least a shield height plus a small gap apart. Shields may extend into the gaps between blocks and into the free space above the first and below the last block (inside the rules box, above an MDFC hint divider). On tight cards the shields shrink (down to about 75% of their normal size) before the shared text size shrinks. Applies to all planeswalkers (found on Tibalt, Cosmic Impostor, whose static first line and MDFC hint leave one line per ability). A first attempt (every block at least shield height) made Liliana, Jace, Kaito and Ugin look better but shrank Tibalt's text to about a third; the user kept the spacious look and chose this rule. |
| Transform marker, revised (user, 2026-12-31; superseded 2027-01-01 by "DFC marker simplified") | Day/night (sun front, crescent moon back, both left of the title, drawn in the same INR style as the triangles: light grey fill, thin dark outline; user, 2026-12-31) only for werewolves: a face with the `Werewolf` subtype or a card with the `Daybound`/`Nightbound` keyword. Every other transform card (Delver, Jace, ...) gets the Innistrad Remastered retro DFC marker as on the reference scans `pkg/render/assets/examples/inr-457-delver-of-secrets.webp` and `inr-457-insectile-aberration.webp`: a small light grey triangle with a thin dark outline, slightly smaller than the title's capital letters; front: pointing up, directly left of the name; back: pointing down, at the right end of the title bar (where the mana cost would be), title at its normal position. The scans also show a color indicator dot on the back; the user kept "no color indicator". |
| MDFC marker style (user, 2026-12-31; superseded 2027-01-01 by "DFC marker simplified") | Placement and direction unchanged (front pointing right, back pointing left, both left of the title), drawn in the INR style (light grey fill, thin dark outline) as an equal-sided triangle with the same visual weight as the INR up-triangle (the rotated INR triangle looked like a thin sliver). Werewolf sun: slightly larger than the triangle, fewer and thicker rays, so it reads as a sun at print size. |
| DFC marker simplified (user, 2027-01-01) | Supersedes "Transform marker, revised" and "MDFC marker style" above. Every DFC face (transform and modal, werewolves included) gets the same INR retro triangle: **front pointing up, back pointing down**. No sun/moon, no sideways modal triangles, no marker at the right end of the title bar. The title stays at the position of a single-faced card (it is not moved right); the triangle sits left of it, horizontally centered between the frame's outer left edge and the start of the title. Shape and shading follow the Innistrad Remastered scans, measured on Aberrant Researcher // Perfected Form (inr 454, https://scryfall.com/card/inr/454): 0.0363 W wide and 0.0269 W tall, a short flat tip, chamfered base corners, a thin dark outline, a flat light grey fill and a three-step darker bevel band along the flat side (the back is the front flipped). Vertically centered on the title's capital letters (0.0655 H; saga faces moved down with the saga title). The position uses the title box start, not the ink of each first letter, so the marker does not move from card to card. The MDFC hint line is unchanged. `render.Face.DayNight` and the werewolf detection in `pkg/scryfall` are removed (closes backlog #73 and #74). |
| Planeswalker spacing priority (user, 2026-12-31) | The spacious layout (every costed block at least shield height) is kept whenever it gives readable text: its text size is at least 85% of the rules default size (`pwSpaciousMinShare`) or at least 90% of the best tighter layout (`pwSpaciousNearBest`). Liliana, Jace, Kaito and Ugin keep the look the user approved. The tighter layouts (shields reaching into gaps, then shields shrunk to 75%) are only for tight cards like Tibalt. |
| Web UI | The job page shows backs too (closes backlog #57); contract in `docs/api.md`. |

### Split cards (user, 2027-01-01)

Third layout of phase 6. Status: done 2027-01-01 (reviewed, one fix round, live-checked
with Fire // Ice apc 128). Reference scan: `pkg/render/assets/examples/apc-128-fire.webp`.
Implementation: `render.Card.Halves` (exactly two) plus `render.WithSplitArt(first,
second)`; `Render`'s `art` argument must be nil for split cards (`ErrInvalidCard`
otherwise). `pkg/scryfall.ToRenderFaces` returns one card with both halves;
`scryfall.SplitArtHalves` cuts the top-level `art_crop` (live check: one upright wide
image, Fire left, Ice right, no seam, so `splitArtCenterTrim` stays 0).

| Topic | Decision |
|---|---|
| Look | Like the Invasion/Apocalypse split cards: each half is a small 7th edition card (own frame by its colors, title, mana cost, art, type line, rules box), turned 90 degrees so the card reads in landscape. The first half (`card_faces[0]`, e.g. Fire) is on the left when the card is turned sideways. No new assets; CardConjurer's `packSplit.js` is modern-frame only and not used. Half a card turned sideways has nearly the proportions of a whole card (0.70 vs 0.71). |
| Scope | Scryfall layout `split` with exactly two halves set side by side: classic split (Fire // Ice), fuse (Armed // Dangerous) and Rooms (Duskmourn, `Enchantment — Room`). Aftermath (keyword `Aftermath`, e.g. Dusk // Dawn) and cards with more than two halves (Who // What // When // Where // Why) keep failing with `ErrUnsupported`. |
| Fuse | No fuse bar. The `Fuse (...)` line stays in each half's rules text as Scryfall gives it. |
| Footer | Each half has its own `Illus.` line; the bottom text (`Proxy - not for sale` or `--bottom-text`) appears once, on the second (right) half. Fine-tuning after the golden review. |
| Half colors | Scryfall split halves have no `colors`; each half's frame color comes from the colored symbols of its own mana cost (same frame rules as a normal card). The card-level `colors` only as a fallback if that is ambiguous. |
| Art | Per half: custom artwork by half name (`pkg/artwork`, e.g. `Fire`, `Ice`), else the matching half of the card's top-level `art_crop` (a wide image with both arts side by side, e.g. 754 x 254 for Fire // Ice): left half for the first half, right half for the second, each cover-fit into its art box. |
| Output | One PNG (front only, normal cardback), file name from the decklist row as today; no `<backs>` entry in the MPC order. A row naming only one half (`Fire`) is fine, the layout from Scryfall decides. |
| Proportions (user, after golden review) | Keep each half as a scaled normal 7th edition card (art about 1.24:1, normal rules box), not the scan's wider art and taller rules box; matching the scan would need per-half geometry and masks. |

### Sagas (user, 2027-01-01)

Fourth layout of phase 6. Status: done 2027-01-01 (reviewed three times, goldens and
generated frames approved by the user). Live check: the user's first saga CSV run found
the creature-saga art problem (fixed by the trim); the trim and the `a`/`c` frames were
not yet checked with real art. Implementation: `pkg/render/saga.go` (detection by
the word `Saga` after the em dash of the type line, `parseSagaText`, block solver,
hexagon markers `pwShapeHex` in `pwshield.go`), `pkg/scryfall/card.go` (layout `saga`).
Assets: `pkg/render/assets/frames/saga/`, reference `docs/reference/cardconjurer/packOldSaga.js`,
`versionSaga.js`, scan `pkg/render/assets/examples/dom-21-history-of-benalia.png`. No saga was ever printed in the 1993 or 1997 frame (Scryfall
`t:saga (frame:1993 or frame:1997)` is empty, checked 2027-01-01), so there is no real
card to copy. Saga art is portrait (History of Benalia dom 21 `art_crop`: 312 x 752),
which rules out the normal 7th edition art box.

| Topic | Decision |
|---|---|
| Look | Port CardConjurer's retro saga (`packOldSaga.js` + `versionSaga.js`): full-card frames `img/frames/old/saga/{w,u,b,r,g,m,l}.png`, tall art box on the right (x 0.5334, y 0.1091, w 0.3734, h 0.722), reminder text at the top left (x 0.1, y 0.1043, w 0.3667), chapter blocks below it in the left column (text x 0.1447, w 0.32, from y 0.2896), type line at the bottom (y 0.8391). Title and mana cost as in `packOldSaga.js` (title y 0.0505, mana y 0.0562). Chosen over the normal 7th edition frame with chapters in the rules box, which would crop the tall art to a strip. |
| Chapter markers | Drawn by us as vector shapes in the planeswalker shield style (rules-box texture fill, black outline, raised bevel, small drop shadow, roman numeral in MPlantin, black), **hexagon-shaped like the markers on printed sagas**. Not CardConjurer's `sagaChapter.png`. A shared chapter (`I, II —`) gets one marker per numeral, stacked, centered on its block (as in `versionSaga.js`). Thin divider lines between chapter blocks (like planeswalker dividers), not `sagaDivider.png`. |
| Chapter heights | Computed from the text (CardConjurer needs manual heights); one shared font size shrinks until all blocks fit, as for planeswalkers. Must handle III to VI chapters. |
| Scope | All three in the first change: Scryfall layout `saga` (incl. `Read ahead` and `Urza's Saga`-style lands), Saga faces of `transform` cards (Fable of the Mirror-Breaker, the Kamigawa sagas, the praetors, the Avatar legends; lifts the `Saga` block in `pkg/scryfall/card.go`), and creature sagas with P/T and keyword lines (Final Fantasy summons). |
| Frame color | From the colors like a normal card: one color `w/u/b/r/g`, two or more `m` (no two-color split, the old saga frames have no masks), lands `l`. Colorless non-land sagas use generated frames (user, 2027-01-01): `a` if the type line has `Artifact` (Greatest Show in the Multiverse), else `c` (Summon: Bahamut), same rule as normal cards. |
| Artifact and colorless saga frames (user, 2027-01-01) | CardConjurer has none, so `pkg/render/assets/frames/saga/a.png` and `c.png` were generated from the normal 7th edition `a.png`/`c.png` (stone, rotated rules-box texture) and the structure of the existing saga frames (outlines, bevels, banner recolored from `saga/l`), approved by the user after three rounds (ghost line in the bottom stone, broken outlines, edge fringes) and copied by the user. Generator: `pkg/render/sagaframe_gen_test.go`, runs only with `-sagaframes`, writes to the opencode temp dir, asserts no ghost line, solid outlines, no tinted fringes, smooth gold seam, and byte-exact match with the embedded frames. |
| Reminder area and banner (user, 2027-01-01) | The reminder block (reminder, Read ahead, extra lines such as the additional cost of Greatest Show) keeps x 0.1 / w 0.3667 when it ends above the banner's curved top (`sagaBannerFreeY` 0.2667, measured from the frames); otherwise the whole block moves to the chapter text column (x 0.1447, w 0.32). Chosen over a line-wise indent around the banner (uneven) and over shrinking the text further. |
| Divider left end (user, 2027-01-01) | The chapter dividers start exactly at the banner blade's outer right edge at their own height, with no overlap into the blade and no visible gap. The right end is unchanged at x 0.4841. The blade edge is not vertical: about 188 px (first free pixel at 1500 x 2100) at the first divider, then 184 px from row 643 to 1649, then the tip tapers. So `sagaBladeEdge(y)` is a piecewise-linear function measured from the frames (`bannerRightEdges`). This replaced the fixed start at x 0.1114, which reached about 17-21 px into the blade. Chosen over one fixed start, which would either overlap the first divider by 3 px or leave a 4-5 px gap on the others. |
| Title gap (2027-01-01) | All cards: the title keeps 0.012 W to the mana cost's left edge (and to the DFC back marker) and shrinks if needed (closes backlog #80). |
| Open for the golden review | Where keyword lines of creature sagas go (implemented: upright, below the reminder text above chapter I; Scryfall's Oracle text lists them after the last chapter, e.g. `Indestructible` on Summon: Knights of Round); P/T position on creature sagas (implemented: normal 7th edition P/T position, footer narrowed; no P/T box on the old saga frames); DFC markers on saga faces (implemented: as on normal faces, lowered to the saga title); whether the old frame texture sits well next to the 7th edition cards; blocks stretch to fill the chapter column (gaps on 2-3 block cards, like the printed History of Benalia). |
| Creature saga art (user, 2027-01-01) | Scryfall's `art_crop` of creature sagas (all are FIN/FIC Summon frames: 22 `saga` cards, 8 DFC back faces) contains the printed reminder strip at the top and the type line bar at the bottom (seen on Summon: Knights of Round fin 36). The Scryfall fallback art of a creature-saga face is trimmed: top 14% unless `border_color` is `borderless` (borderless crops have no top strip, fin 359), and everything below 87.5% of the height (`pkg/scryfall/sagaart.go`, measured on five real crops in `pkg/scryfall/testdata/artcrop/`). Custom artwork is never trimmed; on DFCs only the creature-saga face. The card JSON cache is versioned since then (`cc_cache_version: 2`): old unversioned entries lack `border_color`, count as expired and are refetched, but are still served as stale when Scryfall is unreachable (offline, a borderless creature saga may then get the top trim). Other versions and corrupt entries are plain misses. |
| Implementation details (2027-01-01) | A `•` line directly after a chapter belongs to that chapter (modal chapters, e.g. Life of Toshiro Umezawa); other non-chapter lines go with the reminder. Flavor text follows the last chapter as a block without a marker. Markers may shrink to 75% before the shared chapter text size shrinks. A block is at least as tall as its marker stack plus a small gap to the dividers. Oracle text without a chapter line fails with `ErrInvalidCard`. Modal DFC saga faces render without the MDFC hint line (no rules box for it). |
| Chapter numerals (data check, 2027-01-01) | Numerals come from the Oracle text, not from counting blocks: blocks can be non-contiguous (Blink: `I, III` and `II, IV`) or hold up to six numerals (Long List of the Ents: one block `I, II, III, IV, V, VI`). A block is at least as tall as its marker stack. |
| Assets (copied by the user 2027-01-01) | From `Investigamer/cardconjurer`: `img/frames/old/saga/{w,u,b,r,g,m,l}.png` to `pkg/render/assets/frames/saga/` (1500 x 2100, embedded via `assets/frames`, adds about 10 MB to the binary); `js/frames/packOldSaga.js` and `js/frames/versionSaga.js` to `docs/reference/cardconjurer/`; Scryfall scan of History of Benalia in `pkg/render/assets/examples/`. |

### Hybrid cards (user, 2027-01-01)

Fifth item of phase 6. No hybrid card was printed in the original 7th edition era; the
first retro-frame (1997) hybrid card is Deathrite Shaman, Ravnica Remastered (rvr 363),
scan `pkg/render/assets/examples/rvr-363-deathrite-shaman.webp`. CardConjurer's
Seventh pack gives two-color hybrids the gold frame (`creator-23.js:597-614`), which
is what we rendered before.

| Topic | Decision |
|---|---|
| Look | As on the Deathrite Shaman scan: the stone frame (border, title and type bars) blends from the first color on the left to the second color on the right. |
| Rules box (user, after the comparison goldens) | Split like two-color lands: the left color's rules box blends into the right color's box (same ramp). Deathrite then gets a tan parchment with burnt edges, as on the scan; the colored boxes' torn edges match their side. Rejected: the pink-grey 7th edition gold box (`m`), which needed a patch to hide the colored frames' torn box edges. Planeswalker shields sample the left color's box (tan on Ajani, green/white). |
| Pinline (user, after the first goldens) | The pinline and textbox trim follow the stone blend (left color to right color, same ramp), not gold: the gold pinline drew a yellow outline that the scan does not have. |
| Dark text on hybrids (user, after the comparison goldens) | With `WithDarkTextOnWhite` (`--dark-text-on-white`) only the fields over the white half turn black: a field's anchor (left edge if left-aligned, middle if centered, right edge if right-aligned) left of 0.5 W belongs to the left color, right of it to the right color; fields centered on the card (artist, bottom line) stay white. W/U: title and type line black, P/T white; G/W: P/T black. Without the flag all text stays white. Rejected: black everywhere (P/T black on blue marble) and always white. |
| Transition | Soft ramp over the middle of the card, the same 40-60% ramp the two-color land rules box uses. |
| Color order | The pair order the frames already use (`pairsToSwap`, guild order, matches the symbol): `{B/G}` black left, green right; `{G/W}` green left, white right; `{W/U}` white left, blue right; `{R/W}` red left, white right. |
| Which cards | Exactly two colors and at least one two-color hybrid symbol in the mana cost (`{G/W}`, also Phyrexian hybrid `{G/W/P}`), even when the cost also has plain colored symbols (Ajani, Sleeper Agent `{1}{G}{G/W/P}{W}`). Three or more colors (Reaper King, Sphinx of the Guildpact) stay gold; mono-hybrid `{2/W}` and Phyrexian `{W/P}` cards stay mono-colored. |
| Layouts | Normal cards, planeswalkers, DFC faces (each face by its own mana cost) and split halves (each half by its own cost, e.g. Assure // Assemble: Assure hybrid, Assemble gold). Sagas stay gold (the retro saga frames are full-card PNGs without masks). Lands have no mana cost and are unchanged. |

## Reference material

- CardConjurer source (GPL-3.0, fork `Investigamer/cardconjurer`). The relevant files are
  copied to `docs/reference/cardconjurer/`:
  - `packSeventh.js`: frame list, art/text bounds, fonts, sizes, colors, shadows.
  - `creator-23.js`: `cardFrameProperties` (around line 590-760, frame choice from colors,
    mana cost, type line; `style == 'Seventh'`), `autoSeventhEditionFrame` (line ~1465),
    `makeSeventhEditionFrameByLetter` (line ~2929, frame letter + mask), the text engine
    `writeText` (line ~3370-3900: `{i}`, `{flavor}`, mana symbols, line wrapping, shrink
    to fit), Scryfall import (line ~4800-4930: reminder text in parentheses becomes
    italic, flavor appended after `{flavor}`).
- Assets are embedded with `go:embed` from `pkg/render/assets/`:
  - `frames/`: `img/frames/seventh/regular/*.png` (frame per letter: w, u, b, r, g, m, a,
    c, cAlt, l, wl, ul, bl, rl, gl, ...) and the SVG masks (`pinline`, `rules`, `frame`,
    `trim`, `dual`, `border`).
  - `fonts/`: `goudy-medieval.ttf` (title), `mplantin.ttf`, `mplantin-i.ttf` (type line,
    rules, flavor, P/T, bottom info).
  - `symbols/`: `img/manaSymbols/*.svg` (the old-style W/U/B/R/G glyphs in `old/` were
    removed in phase 3, unused since the basic-land old-style option was dropped).

## Layout values (from `packSeventh.js`, relative to the card without bleed)

| Element | x | y | w | h | Font / size | Notes |
|---|---|---|---|---|---|---|
| Art | 0.12 | 0.0991 | 0.7667 | 0.4429 | | cover-fit, centered |
| Mana cost | 0.1067 | 0.0539 | 0.8174 | 72/2100 | symbols, 72/1638 | right-aligned, one line |
| Title | 0.1134 | 0.0481 | 0.7734 | 0.041 | goudymedieval 0.041 | white, shadow (0.002, 0.0015) |
| Type line | 0.1074 | 0.5486 | 0.7852 | 0.0543 | mplantin 0.032 | white, shadow (0.002, 0.0015) |
| Rules + flavor | 0.128 | 0.6067 | 0.744 | 0.2724 | mplantin 0.0358 | black, shrink to fit, no flavor bar |
| P/T | 0.8074 | 0.9043 | 0.1367 | 0.0429 | 0.0429 | centered, white, shadow |
| Artist | 0.1 | 1888/2100 | 0.8 | 0.0230 | 0.0230 | `Illus. <artist>`, centered, white, shadow; moved up from CardConjurer's 1908/2100, size 0.0267, so it clears the bottom line |
| Bottom line | 0.1 | 1933/2100 | 0.8 | 0.0172 | 0.0172 | default text `Proxy - not for sale` (replaces the WotC copyright line) |

Sizes are fractions of the card height; x/width of the card width, y/height of the card
height.

## Output

- PNG, card plus MPC bleed: 0.12 in per side, i.e. a 2.74 x 3.74 in image. At the
  frame's native 600 DPI (1500 x 2100 card, to be confirmed from the frame PNGs) that is
  1644 x 2244 px. The 7th edition border is black, so the bleed is black.
- File names and the MPC XML stay as today (`common.CardFileName`, `pkg/mpc`).

## Architecture

```
decklist_parser
  -> pkg/scryfall: batch lookup via /cards/collection (set + collector), polite
     rate limit + User-Agent, on-disk cache; maps the JSON to render.Card; art_crop fetch
  -> pkg/artwork: custom file first, else art_crop
  -> pkg/render: Render(card, art) -> image; pure, no network, assets embedded
  -> pkg/pipeline: worker pool, atomic PNG writes, one report.Result per card
  -> pkg/mpc -> <project>.xml
later:
  -> pkg/sheet (new): PDF sheets (page size, 3x3 63x88 mm grid, margins, gap, bleed,
     cut marks, duplex backs)
```

## Phases

1. **Spike** `pkg/render`: frame choice (mono, gold, artifact, colorless, land incl.
   dual-land masks), art, title, mana cost, type line, rules text with inline symbols,
   italic reminder text, flavor, shrink to fit, P/T, artist and bottom line, black bleed.
   Golden-image tests with Scryfall fixtures (see below) and synthetic art. Review the
   images, iterate. (done)
2. **Pipeline**: `pkg/scryfall` client with cache and fixtures, art fallback, CLI wiring
   (render worker pool instead of Chrome workers), unsupported layouts fail with a clear
   message and appear in the summary. (done)
3. **Cleanup**: remove `pkg/cardconjurer`, chromedp, `--base-url`, `--headless`, obsolete
   backlog items and skills. (done)
4. **Fidelity iterations** on real decklists.
5. **PDF sheets** (`pkg/sheet`, separate command).
6. **More layouts**: DFC (transform/modal), split, adventure, hybrid/Phyrexian mana,
   planeswalker (CardConjurer has `packPlaneswalkerSeventh.js`), custom set symbol.
   Full inventory of uncovered layouts, silently mis-rendered `normal` cards and
   unmapped symbols: `docs/special-layouts.md`.

## Spike fixtures (Scryfall, fetched 2026-12-31)

| Card | Set / # | Covers |
|---|---|---|
| Llanowar Elves | 7ed 253 | green creature, inline `{T}` and `{G}`, flavor, P/T |
| Serra Angel | 7ed 42 | white, multi-symbol cost, keyword lines, italic reminder text |
| Wrath of God | 7ed 57 | sorcery, no flavor, no P/T |
| Prodigal Sorcerer | 7ed 94 | blue, long type line |
| Lightning Helix | rav 213 | gold (R/W) frame, long flavor (shrink to fit) |
| Adarkar Wastes | 7ed 325 | nonbasic land, two colors (dual-land frame), `{C}` |
| Forest | 7ed 328 | basic land, green land frame, reminder-only rules |

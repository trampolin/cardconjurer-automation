# Special card layouts: not yet covered

Status: 2026-12-31. Inventory of the card kinds the native 7th edition renderer does
not handle yet, as input for phase 6 ("More layouts", `docs/design-renderer.md`).
This is a list, not a plan: which layouts to build, in which order and how they look
in a 7th edition frame are user decisions and are not made here.

Supported since 2027-01-01: `transform` and `modal_dfc`, including planeswalker faces;
decisions in `docs/design-renderer.md`, "Double-faced cards". Faces with a Battle,
Class or Case type line still fail (Saga faces are supported since 2027-01-01). Supported since 2027-01-01 as well: `split`
with two halves side by side (classic, fuse, Rooms; "Split cards" in
`docs/design-renderer.md`); aftermath and cards with 3+ halves still fail. Sections A
and C below still describe the state before that work where they mention these layouts.
Sagas (`saga` layout, Saga faces of DFCs, creature sagas) are supported since
2027-01-01 in a retro saga frame (artifact and colorless saga frames generated from
the 7th edition frames). See "Sagas" in
`docs/design-renderer.md`.

## What is supported today

- `pkg/scryfall.ToRenderCard` accepts only Scryfall `layout: "normal"`. Every other
  layout fails with `render.ErrUnsupported` and shows up as failed in the run summary.
- `render.Card` is single-faced: name, mana cost, type line, Oracle text, flavor, P/T,
  loyalty (planeswalkers), colors, color identity, artist. There is no field for
  defense, faces, level bands, chapters or a color indicator.
- The art fallback uses the top-level `image_uris.art_crop`. Transform, modal DFC,
  battle and other two-sided cards have no top-level image, only per-face images
  (`card_faces[].image_uris`), so the art lookup would fail for them too.
- Decklist and MPC side: names with ` // ` are parsed into front and back
  (`pkg/decklist_parser`), file names for both faces exist (`pkg/common`), and
  `pkg/mpc` writes a `<backs>` entry when `report.Result.HasBack` is set. Today only
  `--skip-existing` sets `HasBack` (backlog #27, #29); the renderer never produces a
  back face.

Layout names below are Scryfall's (`https://scryfall.com/docs/api/layouts`, checked
2026-12-31). "Sides" is what goes to MPC: 1 = front only with the normal cardback,
2 = a rendered back face as well.

## A. Layouts that fail today (`layout != "normal"`)

### Common in constructed and Commander decks

| Layout | What it is | Examples | Sides | What rendering needs | CardConjurer reference |
|---|---|---|---|---|---|
| `transform` | Two-sided card that transforms (also werewolves, flip-walkers, and battles: Scryfall gives `Invasion of Ravnica // Guildpact Paragon`, mom 1, layout `transform`, not `battle`) | Delver of Secrets // Insectile Aberration, Invasion of Ravnica // Guildpact Paragon | 2 | Both faces from `card_faces`, per-face art, back face has no mana cost, color indicator on the back, P/T of the back face shown on the front on modern cards (optional), transform icons (no 7ED precedent) | `groupDFC.js`, `packM15TransformFront.js` / `Back`, `packClassicshiftedTransform.js` |
| `modal_dfc` | Two-sided card, either side can be cast or played | Shatterskull Smashing // Shatterskull, the Hammer Pass, Valakut Awakening // Valakut Stoneforge | 2 | Same as transform, plus the hint line with the other face's type and cost (modern only, optional) | `groupDFC.js`, `packPlaneswalkerMDFC.js` |
| `adventure` | Creature or permanent with an Adventure instant/sorcery on the same face | Flaxen Intruder // Welcome Home (eld 155), Bonecrusher Giant // Stomp | 1 | Second name, cost and type line plus text inside the rules box (left half), top-level art is shared; frame from the whole card's colors | `packAdventure.js` |
| `split` | Two (rarely more) half cards side by side, rotated; includes fuse and aftermath (aftermath: bottom half rotated) | Fire // Ice, Armed // Dangerous (dgm 122, fuse), Dusk // Dawn (akh 210, aftermath) | 1 | Rotated landscape halves, each with its own frame color, art, cost, type and text; fuse bar; aftermath layout. Split cards existed in the 7th edition era (Invasion block), so there is a real old-frame look to copy. The renderer already rejects a ` // ` mana cost | `packSplit.js` |
| `saga` | Enchantment — Saga with chapter abilities | History of Benalia, The Eldest Reborn | 1 | Vertical art on the right, chapter markers (I, II, III), no P/T; a retro look exists in CardConjurer | `packOldSaga.js`, `groupSaga-1.js`, `packClassicshiftedSaga.js` |
| `class` | Enchantment — Class with level sections | Wizard Class, Druid Class | 1 | Level bars with level costs between text sections | `packClass.js`, `versionClass.js` |
| `case` | Enchantment — Case with "To solve" / "Solved" sections | Case of the Locked Hothouse | 1 | Sectioned rules box similar to class | none found in the CardConjurer frame list |
| `prepare` | Creature with a prepared spell part, new in 2026 (Secrets of Strixhaven, set `sos`); Scryfall structure like adventure (`card_faces`, second face is the spell) | Abigale, Poet Laureate // Heroic Stanza (sos 170), Adventurous Eater // Have a Bite (sos 72) | 1 | Probably like adventure; check the real card's layout before deciding | none yet |
| `mutate` | Creature with mutate | Gemrazer, Illuna, Apex of Wishes | 1 | Mutate cost box above the rules text; otherwise normal | `packM15Mutate.js` |
| `prototype` | Artifact creature with a smaller prototype cost and P/T | Phyrexian Fleshgorger, Arcane Proxy | 1 | Second cost, P/T and colored band in the rules box | none found |
| `leveler` | Level up creatures | Student of Warfare, Kargan Dragonlord | 1 | Level bands with level ranges and P/T per band | `packLevelers.js` |
| `flip` | Kamigawa flip cards, second half printed upside down | Akki Lavarunner // Tok-Tok, Volcano Born (chk 153), Bushi Tenderfoot | 1 | Two name/type/P/T bands, one rotated 180 degrees, shared art | `packFlip.js` |
| `meld` | Two cards whose backs form one large card | Bruna, the Fading Light + Gisela + Brisela, Voice of Nightmares | 2 | Front like transform; back is half of the melded card (art and text split across two cards); Scryfall links the parts via `all_parts` | none found |
| `battle` | Battle type; Scryfall lists the layout, but current battles come back as `transform` (see above) | Invasion of Ravnica | 2 | Landscape front with defense box, back as a normal card | `packBattle.js` |

### Tokens and game objects

| Layout | What it is | Sides | Notes |
|---|---|---|---|
| `token` | Token cards | 1 | Often wanted for proxies; needs a token frame (no mana cost, often full art). CardConjurer has `packTokenOld.js` |
| `double_faced_token` | Token with another token on the back | 2 | Two token faces |
| `emblem` | Planeswalker emblems | 1 | Text-only card, no P/T |
| `reversible_card` | Two unrelated cards on one sheet (e.g. Secret Lair reversibles); most fields live in `card_faces`, each face has its own `layout` | 2 | Render each face with its own layout |
| `art_series` | Art series cards | 2 | Not a playable card; probably out of scope |
| `front_card` | Extra card that marks a deck type | 1 | Probably out of scope |

### Casual and Un-set formats

| Layout | What it is | Notes |
|---|---|---|
| `planar` | Plane and Phenomenon cards (Planechase) | Oversized, landscape, chaos symbol (`chaos.svg` exists) |
| `scheme` | Archenemy schemes | Oversized |
| `vanguard` | Vanguard avatars | Oversized, hand and life modifiers |
| `augment` | Unstable augment cards (e.g. Half-Orc, Half-, ust 84) | Half-frame card with a "bottom" side |
| `host` | Unstable host cards | Normal frame with a host marker |

Oversized cards do not fit MPC's standard card size; they need a product decision
before any work.

## B. `normal` layout, but rendered wrong or incompletely

These cards pass the layout check, so they render without an error. Some of them are
silently wrong.

| Card kind | Example | What happens today | What is missing |
|---|---|---|---|
| Planeswalker | Kaito Shizuki (neo 226, layout `normal`, `loyalty: "3"`) | **Supported since 2026-12-31** (single-faced, layout `normal`; see `docs/design-renderer.md`, "Planeswalkers"). Transform and modal DFC planeswalkers still fail with their layout | Planeswalker faces of DFCs |
| Dungeon | Lost Mine of Phandelver (tafr 21) | Renders room text as rules text on a normal frame | Dungeon map layout with rooms and arrows; probably out of scope |
| Attraction | Balloon Stand (unf 200a) | Renders as an artifact | Attraction lights (numbers 1-6) on the right edge |
| Stickers | Carnival Elephant Meteor (sunf 7) | `{TK}` symbols render, but the sticker sheet becomes a normal card | Sticker sheet layout; probably out of scope |
| Hybrid mana cards | Deathrite Shaman, Kitchen Finks | **Supported since 2027-01-01**: two-color cards with a two-color hybrid symbol get the retro hybrid frame: the stone frame blends from the first color to the second and the rules box is split like on two-color lands. This also applies to planeswalkers, DFC faces and split halves; see `docs/design-renderer.md`, "Hybrid cards". Sagas stay gold | - |
| Phyrexian and mono-hybrid costs | Gitaxian Probe `{U/P}`, Spectral Procession `{2/W}` | Symbols render; not visually reviewed | Review only |
| Color indicator, no mana cost | Ancestral Vision, Dryad Arbor | Frame follows `colors`, so the color is right; Scryfall's `color_indicator` is not mapped, no indicator dot | 7th edition never had an indicator; decide if one is wanted |
| Devoid | Bane of Bala Ged (bfz 1, `colors: []`) | Colorless frame (`c`) | Modern devoid frames are color-tinted; decide if wanted |
| Snow permanents | Snow-Covered Forest, Icehops | Normal frame; `{S}` renders | CardConjurer has `packSeventhSnowLands.js` for snow basics |
| Vehicles, Equipment, Auras | Smuggler's Copter | Vehicles render as artifact with P/T; fine as far as known | Review only |
| Non-English printings | any `lang != "en"` | English Oracle text is used (by decision: current Oracle wording); `printed_name` / `printed_text` are ignored | Only if localized proxies are wanted |

### Mana and card symbols that are not mapped

`render.symbolKey` maps `{X}` to `assets/symbols/<x>.svg` after removing `/` and
lowercasing (also tried reversed); unknown symbols fail with `ErrUnsupported`.
Compared with Scryfall's `/symbology` list (2026-12-31), these have no file or no
mapping today ("funny" = Scryfall marks it as Un-set/joke only):

| Symbol | Meaning (Scryfall) | State |
|---|---|---|
| `{PW}` | planeswalker | `planeswalker.svg` exists, `{PW}` is not mapped to it |
| `{H}` | one colored mana or two life | No file |
| `{C/P}` | colorless Phyrexian (funny) | No file |
| `{½}`, `{HW}`, `{HR}` | half mana (funny) | `half.svg` exists, but `{½}` is not mapped; no files for `{HW}`, `{HR}` |
| `{100}`, `{1000000}` | big generic costs (funny) | No file (numbers go up to `{20}`) |
| `{L}`, `{D}` | legendary mana, land drop (funny) | No file |

Also check: `{P}` is Scryfall's "modal budget pawprint" (Bloomburrow), but it maps to
`p.svg`, which is the generic Phyrexian glyph. A pawprint card would render the
wrong symbol without an error.

## C. Cross-cutting work for multi-face layouts

Needed by several layouts above, independent of the frame design:

1. **Scryfall mapping**: read `card_faces` (name, cost, type, text, flavor, P/T,
   loyalty, defense, colors, artist per face) and `color_indicator`, `loyalty`,
   `defense`; extend `render.Card` only as needed (one face, or a face list).
2. **Art per face**: use `card_faces[i].image_uris.art_crop` when there is no top-level
   image; custom artwork lookup per face already exists by file name (`pkg/artwork`).
3. **Two output files**: the pipeline renders front and back for two-sided layouts and
   sets `HasBack`, so `pkg/mpc` writes the back. Also revisit backlog #27 and #29
   (`--skip-existing` with ` // ` names).
4. **Decklist names**: Scryfall names split and adventure cards with ` // ` too, but
   they are one-sided. The decklist parser cannot tell this from the name alone; the
   decision has to come from the Scryfall layout (as `process` already does).
5. **Rotated and landscape faces**: split, aftermath, flip, battle and planar cards need
   rotated text and art boxes.
6. **Assets**: every new frame needs PNGs/SVGs copied by the user into
   `pkg/render/assets/` and the reference JS into `docs/reference/cardconjurer/`
   (agents never touch either). Only `packSeventh.js` and `creator-23.js` are there
   today.

## D. CardConjurer packs that may help

From `js/frames/` of `Investigamer/cardconjurer` (listed 2026-12-31). Packs built on
the 7th edition or the retro frame are the closest match:

- 7th edition based: `packPlaneswalkerSeventh.js`, `packSeventhSnowLands.js`,
  `packSeventhTextless.js`, `packSeventhButFifth.js`
- Old/retro frame: `packOldSaga.js`, `packTokenOld.js`, `packOldFloating.js`,
  `manaSymbolsOld.js`, and the `packClassicshifted*.js` family (DFC, transform,
  planeswalker, planeswalker transform, saga, lands)
- Modern frame only (layout reference, not style): `packSplit.js`, `packFlip.js`,
  `packAdventure.js`, `packClass.js`, `packLevelers.js`, `packBattle.js`,
  `packM15Mutate.js`, `groupDFC.js`, `groupSaga-1.js`, `groupPlaneswalker.js`

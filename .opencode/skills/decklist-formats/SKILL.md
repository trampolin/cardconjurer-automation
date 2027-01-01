---
name: decklist-formats
description: Decklist input formats for cardconjurer-automation - the implemented 4-column CSV (count,name,set,collector number) with header, BOM, trimming and validation rules, multi-face names with " // ", project and file naming (incl. back faces from Scryfall), plus Moxfield and Archidekt text/CSV exports and their unofficial URL APIs. Use when parsing, validating or importing decklists, changing pkg/decklist_parser or pkg/common naming, or building the web UI decklist step.
---

# Decklist formats

## Current format: 4-column CSV (implemented)

Parser: `pkg/decklist_parser/decklist_parser.go`, model `common.CardInfo`
(`pkg/common/card_info.go`), naming `pkg/common/naming.go`.

```csv
count,name,set,collector
1,Adarkar Wastes,drc,144
1,"Alexi, Zephyr Mage",pcy,28
1,An Offer You Can't Refuse,plst,SNC-51
1,Artist's Talent,pblb,124p
1,"Brass's Tunnel-Grinder // Tecutlan, the Searing Rift",lci,135
1,Fire // Ice,apc,128
5,Mountain,mh3,307
```

| Column | Meaning | Notes |
|---|---|---|
| 1 count | copies | integer >= 1 |
| 2 name | card name | quote if it contains commas; multi-face cards use `Front // Back` (naming only the front is fine) |
| 3 set | set code | case-insensitive (`BRC` and `brc` both occur) |
| 4 collector number | string | may contain letters, dashes, `★` (`124p`, `SNC-51`); sent to Scryfall with its original casing |

Rules as implemented:
- Exactly 4 fields per row (`FieldsPerRecord = 4`); any other count fails the file.
- A UTF-8 BOM at the start is stripped.
- Optional header: only the **first** row is skipped, and only if its count is not an
  integer (any header text works, e.g. `count,name,set,collector` or
  `count,name,set,number`). A non-integer count later, or a count < 1, fails with file
  name and line. The rule lives in one helper, `decklist_parser.IsHeaderRow`, shared by
  `ParseReader` and `UpdateRow`.
- Each face, the set and the collector are trimmed. An empty name, face, set or
  collector fails; so does a set or collector that `common.SanitizeToken` reduces to
  empty (e.g. `-`), because it would produce colliding file names.
- Faces split on `" // "`: `NameFront` = first face, `NameBack` = the remaining faces
  joined with `" // "` (3+ faces such as `Who // What // When // Where // Why` keep the
  full rest). `Name` keeps the raw column.
- The printing is looked up on Scryfall by set + collector number, so the name is for
  display, file names and artwork; Scryfall's data decides what is rendered.
- Whether a card has a printed back is decided by the Scryfall `layout`
  (`common.IsDoubleFacedLayout`: `transform`, `modal_dfc`, ...), not by `//`. Split,
  adventure and flip cards have `//` but one physical face; a split row renders one
  PNG with both halves.

Rewriting a row (web UI printing switch, `pkg/decklist_parser/update_row.go`):
- `UpdateRow(data, dataRow, oldSet, oldCollector, newSet, newCollector)` replaces the
  set and collector number of one data row (0-based, the header does not count). It
  refuses when the row no longer holds `oldSet` / `oldCollector` (trimmed,
  case-insensitive), so a file edited by hand is not corrupted. The file is parsed and
  written back with `encoding/csv`: other rows keep their values, quoting and line
  endings are normalized, a UTF-8 BOM is kept.
- `RowIndexes(all, filtered)` maps the cards of a filtered list (cards filter) to
  their data-row index in the full parse, matched by identity (works for identical
  rows); cards not in `all` get -1.

Naming (single source of truth `pkg/common/naming.go`):
- Project name = `common.SanitizeProjectName(<csv file stem>)`; fallback `project`.
- `SanitizeName`: lowercase ASCII, diacritics transliterated (`ö` -> `o`, `æ` ->
  `ae`), spaces -> `_`, other punctuation dropped; non-Latin scripts sanitize to empty.
- `CardStem` = `<front name>_<set>_<collector>` (MPC `<id>` stem), `CardFileName` =
  `<project>_<stem>.png`; used for normal cards, DFC fronts and split cards
  (`Fire // Ice` -> `<project>_fire_apc_128.png`).
- Back faces of double-faced cards: `CardStemBackFace(card, backName)` /
  `CardFileNameBackFace(project, card, backName)` with Scryfall's back face name
  (`card_faces[1].name`, carried as `report.Result.BackName` to `pkg/mpc` and
  `pkg/api`), so a row naming only the front still gets its back. `_back` is appended
  if the back stem would equal the front stem. Empty `backName` falls back to the
  decklist back name. If the decklist back name differs from Scryfall's, Scryfall wins
  (a warning is logged; an old back file under the CSV name stays orphaned, backlog
  #72).
- `CardStemBack` / `CardFileNameBack` (decklist back name) are no longer used in
  production code (backlog #69).
- Known gap (backlog #34): `SanitizeToken` drops punctuation, so `12` and `1-2` give
  the same stem.

Artwork lookup (`artwork.Find` in `pkg/artwork`), per face: the decklist front name
for single-faced cards, each face name for double-faced cards (from Scryfall), each
half name for split cards (`Fire.png`, `Ice.png`). `<artworks>/<face name>.png` wins;
otherwise the single `.png` (any case) whose sanitized stem equals the sanitized face
name (`sol_ring.png`, `Urza’s Tower.png`); several matches are an error that fails the
card; non-Latin names need the exact file. Without artwork `pkg/pipeline` falls back to
Scryfall `art_crop` (per face for DFCs; for split cards the left/right half of the
card's wide `art_crop`). `artwork.FindAll` lists every file `Find` could pick (exact
plus all sanitized matches); the web UI's "clear custom artwork" removes those, and
its upload writes `<artworks>/<face name>.png` (face names from
`pipeline.ArtworkFaceNames`).

Edge cases to keep covered by tests: header row, BOM, blank lines, quoted names with
commas, straight vs typographic apostrophes (`'` vs `’`), non-ASCII names
(`Mjölnir`, `Lim-Dûl`), missing trailing newline, `//` and 3+ face names, count > 1,
the same name in two printings, punctuated collectors.

## Text decklists (not implemented)

The common plain-text form used by Moxfield, Archidekt and MTG Arena:

```
1 Sol Ring (C21) 263
1 Brass's Tunnel-Grinder // Tecutlan, the Searing Rift (LCI) 135
4 Lightning Bolt
```

Pattern: `<count>[x] <name> [(<SET>) <collector>] [*F*] [#tags / [category]]`.
Archidekt text adds `1x` counts and `[Category]` suffixes; Arena adds section headers
(`Deck`, `Sideboard`, `Commander`). Lines without set/number need resolving via
Scryfall (see the `scryfall-api` skill); ask the user which printing policy to use.
Before implementing, get a real export from the user and turn it into `testdata/`.

## URL import (not implemented, needs a product decision)

The web UI placeholder asks for a "link to decklist (Moxfield or Archidekt)".

- **Moxfield:** no official public API. The site's own JSON endpoint has been
  Cloudflare-protected and rate limited, and the format has changed without notice.
  Treat it as unreliable; prefer asking the user to paste the text export.
- **Archidekt:** has an undocumented JSON endpoint for public decks, also unofficial.
- Either way: backend-side fetch only (no CORS from the browser), a timeout,
  identifying User-Agent, caching, and graceful failure falling back to "paste your
  export".

Do not build URL import without the orchestrator confirming the user's decision.
Paste and upload of text/CSV exports is the safe default.

## Model

Everything is parsed into `common.CardInfo` (count, raw name, front and back names,
set, collector number). New formats add a parser that produces the same model; the
rest of the pipeline must not care about the source format.

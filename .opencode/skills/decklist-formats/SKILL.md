---
name: decklist-formats
description: Decklist input formats for cardconjurer-automation - the implemented 4-column CSV (count,name,set,collector number) with header, BOM, trimming and validation rules, the implemented name list (one card per line, optional count, optional pinned printing, oldest printing otherwise) with format detection and the resolved CSV, replacement of stamped printings (date stamp, promo-pack stamp) by the unstamped same-art printing, multi-face names with " // ", project and file naming (incl. back faces from Scryfall), plus Moxfield and Archidekt exports and their unofficial URL APIs. Use when parsing, validating or importing decklists, changing pkg/decklist_parser, pkg/resolver or pkg/common naming, or building the web UI decklist step.
---

# Decklist formats

Two formats are implemented: the 4-column CSV and the name list. The format is
detected from the input (see "Detection"); full contract in `docs/api.md`, "Decklist
formats", user decisions in `docs/design-renderer.md`, "Name-list decklists".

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
  display, file names and artwork; Scryfall's data decides what is rendered. A
  stamped printing is replaced first (see "Stamped printings").
- Whether a card has a printed back is decided by the Scryfall `layout`
  (`common.IsDoubleFacedLayout`: `transform`, `modal_dfc`, ...), not by `//`. Split,
  adventure and flip cards have `//` but one physical face; a split row renders one
  PNG with both halves.
- `ParseReader` and `DecklistParser.Parse()` are CSV only; `ParseAuto` and
  `DecklistParser.ParseWithFormat()` detect the format (CLI and API use those).

Rewriting a row (web UI printing switch and the stamp step of web CSV jobs,
`pkg/decklist_parser/update_row.go`):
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
- Project name = `common.SanitizeProjectName(<decklist file stem>)`; fallback `project`.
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

## Detection (implemented)

`decklist_parser.DetectFormat(data)` / `ParseAuto(source, data)` in
`pkg/decklist_parser/names.go`. After stripping a BOM, the first non-blank line
decides: CSV if it parses as a CSV record with at least 2 fields whose trimmed first
field is an integer or `count` (case-insensitive); otherwise a name list. So
`1,Island,lea` (3 fields) goes to the CSV parser and fails with its line-1 error, while
`1 Urza, Lord High Artificer`, `Alexi, Zephyr Mage` and `a,b,c,d` are name lists. File
names and extensions play no role; mixing formats is not supported.

## Name list (implemented)

Parser `ParseNames` in `pkg/decklist_parser/names.go` (the card's input line is kept in
`Card.Line`). One card per line, trimmed:

```
# comment
// also a comment
Deck
sol ring
4 forest
4x Wild Mongrel
1 Sol Ring (C21) 263 *F*
Sideboard:
Fire // Ice
```

- Blank lines, `#` and `//` comments and section headers (`Deck`, `Main`,
  `Mainboard`, `Sideboard`, `Commander`, `Companion`, `Maybeboard`, case-insensitive,
  optional `:`) are ignored; the cards of every section are included.
- Card line: `[<count>[x|X]] <name> [(<SET>) <collector>] [*F*|*E*]`. The count is
  optional (default 1), must be >= 1 and must be followed by whitespace (`4xForest`
  and `x Forest` are names). A name starting with a number needs an explicit count
  (`1 7 Dwarves`). `(SET) 123` pins that printing (row behaves like a CSV row). A
  trailing `*F*` / `*E*` is ignored. Faces split on ` // ` like the CSV.
- Errors carry the 1-based input line (bad count, empty name or face, no card rows).
- Not supported: Archidekt `[Category]` suffixes and Moxfield `#tags`; they would end
  up in the name and fail the lookup.

Oldest printing for rows without a pin (`pkg/resolver.Resolve`, shared by CLI and API;
Scryfall side in the `scryfall-api` skill, `Client.OldestPrinting`):
- One search per distinct front name (`scryfall.NormalizeName`: lowercase, trimmed,
  inner whitespace collapsed; `resolver.NameKey` uses it), sequential, stoppable by a
  stop channel (graceful) and ctx (hard); either returns an error and no partial
  result.
- Paper only, no oversized, no gold border, no memorabilia sets; promos count.
  Earliest `released_at`, then lowest collector number (numeric prefix first), then set
  code (`scryfall.PickOldest`; a stamped pick gives way to the oldest unstamped
  printing with the same front illustration on the same page). All copies of a row
  use that one printing (`4 forest` -> lea 294).
- After the lookup the row's name is Scryfall's `name`; a name Scryfall does not know
  fails only that row (`*scryfall.NoPrintingError`, matches `ErrNotFound`).
- `Resolve` ends with the stamp step (`Unstamp`) on all rows, pinned and looked up.

Resolved CSV (`WriteResolvedCSV(cards)` returns the bytes and the data-row index per
card, -1 for left-out rows): header `count,name,set,collector`, rows in list order,
looked-up rows with Scryfall's name, pinned rows as written, not-found rows left out;
stamped printings already replaced.
- CLI: `<input dir>/<input stem>.csv`, written atomically after the lookup and before
  rendering; an existing file is overwritten with a warning; never the input file
  itself (a name list saved as `.csv` gets a warning to rename it to `.txt`).
- API: the list as received is saved as `<project>/<project>.txt`; the resolved
  `<project>/<project>.csv` is written after the lookup (not on a stop during it).
- The cards filter matches the front name as written (before the lookup); every row
  is still looked up so the CSV holds the whole deck.

## Stamped printings (implemented)

User decision (`docs/design-renderer.md`, contract `docs/api.md` "Stamped
printings"): a printing whose Scryfall `promo_types` has `datestamped` or `stamped`
is replaced by the oldest unstamped paper printing of the same card with the same
front illustration (`scryfall.Client.UnstampedPrinting`), if one exists, for every
row with a printing: CSV rows, pinned name-list rows, looked-up rows, and the version
chosen in the card modal. `pkg/resolver.Unstamp(ctx, f, logger, cards, stop)` does
one batch lookup, one search per distinct stamped printing, and returns the replaced
cards (same count, name as written and `Line`; only set and collector change).
Failures keep the row. Where it runs and what is written:
- CLI, name list: inside `Resolve`; the resolved CSV holds the replacements.
- CLI, 4-column CSV: on the filtered rows, in memory only; the input is never
  rewritten; each replacement is logged at info level.
- Web, every job: in the lookup phase (`Job.resolving`, SSE `resolved`). CSV jobs
  (new job and open project) check all rows and rewrite only the replaced rows of
  `<project>.csv` with `UpdateRow`, once, atomically; a row that cannot be rewritten
  keeps its stamped printing so job and CSV agree. A stop during the phase changes
  nothing.
- An older PNG of the stamped printing stays orphaned in `cards/`.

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
rest of the pipeline must not care about the source format. Name-list rows without a
pin have an empty set and collector number until `pkg/resolver` fills them in, and
stamped printings are replaced by `pkg/resolver.Unstamp`; only resolved rows reach
`pkg/pipeline`.

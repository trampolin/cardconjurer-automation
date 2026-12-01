---
name: decklist-formats
description: Decklist input formats for cardconjurer-automation - the current 4-column CSV (count,name,set,collector number), double-faced names with " // ", plus Moxfield and Archidekt text/CSV exports and their unofficial URL APIs. Use when parsing, validating or importing decklists, changing pkg/decklist_parser, or building the web UI decklist step.
---

# Decklist formats

## Current format: 4-column CSV (implemented)

Parser: `pkg/decklist_parser/decklist_parser.go`. No header expected; rows whose first
column is not an integer are skipped (that is how a header row gets ignored today,
silently). Exactly 4 fields per row (`reader.FieldsPerRecord = 4`); any other count
fails the whole file.

```csv
1,Adarkar Wastes,drc,144
1,"Alexi, Zephyr Mage",pcy,28
1,An Offer You Can't Refuse,plst,SNC-51
1,Artist's Talent,pblb,124p
1,"Brass's Tunnel-Grinder // Tecutlan, the Searing Rift",lci,135
5,Mountain,mh3,307
```

| Column | Meaning | Notes |
|---|---|---|
| 1 count | copies | positive integer |
| 2 name | card name | quote if it contains commas; double-faced and split cards use `Front // Back`; front name is what CardConjurer searches |
| 3 set | set code | case-insensitive (`BRC` and `brc` both occur in real files); `GetFullName` uppercases it |
| 4 collector number | string | may contain letters and dashes (`124p`, `SNC-51`) |

Edge cases to keep covered by tests: header row, blank lines, quoted names with
commas, straight vs typographic apostrophes (`'` vs `’`), non-ASCII names
(`Mjölnir`), trailing newline missing, `//` names, count > 1, the same name in two
printings.

This CSV is what Moxfield-style exports reduce to. Document it in the README and
validate it explicitly (clear error with line number) rather than skipping silently.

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

Everything is parsed into `common.CardInfo` (count, full name, front and back names,
sanitized names, set, collector number). New formats add a parser that produces the
same model; the rest of the pipeline must not care about the source format.

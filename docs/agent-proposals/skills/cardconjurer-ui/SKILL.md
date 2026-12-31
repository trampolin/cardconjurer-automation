---
name: cardconjurer-ui
description: LEGACY. How pkg/cardconjurer drives the CardConjurer web app (cardconjurer.app) with chromedp - selectors, render step order (import, margin, art, set symbol, download), import search and printing match, canvas-change waits, per-worker downloads, browser lifecycle, and debugging broken selectors with Playwright. Use only when changing or debugging the legacy chromedp path in pkg/cardconjurer; new rendering work goes to pkg/render (render-7ed skill).
---

# Driving CardConjurer (legacy)

**Status:** legacy. The project is replacing this path with the native renderer
`pkg/render` (see `docs/design-renderer.md` and the `render-7ed` skill). Phase 3
removes `pkg/cardconjurer`, chromedp, `--base-url` and `--headless`. Fix this code only
when the task explicitly asks; backlog items about it are not worth fixing any more.

Target: `https://cardconjurer.app/` (public site, not ours, can change without notice).
CardConjurer's JS is copied to `docs/reference/cardconjurer/` (`creator-23.js`,
`packSeventh.js`) for reading. Code: `pkg/cardconjurer/` - `browser.go` (Chrome
lifecycle, `openTab`), `load_card.go` (import), `page_helpers.go` (search text,
printing match, canvas fingerprint JS), `visuals.go` (margin, art, set symbol),
`download.go` / `download_wait.go` (download and move), `faces.go` (front/back plan,
skip-existing), `worker.go` (per-card pipeline), `workspace.go` (temp dirs),
`cardconjurer.go` (worker pool, graceful stop).

## Etiquette (mandatory)

- Never more than 2 workers in tests or experiments; 1-3 cards.
- No tight polling loops or retries without backoff against the site.
- Live runs only when the task explicitly asks for them.

## CLI

`go run . [--base-url https://cardconjurer.app/] [--headless] [--workers 2]
[--skip-existing] [--cards-filter "A,B"] [--cardback back.png] deck.csv`.
`--base-url` must be an absolute http(s) URL. `--headless` (default off) sets
`Config.Headless`, which overrides chromedp's default headless flag and adds
`WindowSize(1920, 1080)` in headless mode only.

## Page model

Tabs open by clicking
`h3.selectable.readable-background[onclick*="toggleCreatorTabs"][onclick*="<tab>"]`
(`worker.openTab`). Tabs used: `import`, `frame`, `art`, `setSymbol`. The card is drawn
on `#previewCanvas`.

## Render pipeline per card face

1. **Import** (`loadCard`)
   - Open the `import` tab once (`#import-name`, `#autoFrame`), set `#autoFrame` to
     `Seventh`, ensure `#importAllPrints` is checked.
   - CardConjurer (`importChanged` -> `fetchScryfallData`) puts the `#import-name` value
     into `https://api.scryfall.com/cards/search?order=released&include_extras=true&unique=prints&q=name%3D<value>%20lang%3Den`
     unencoded (only spaces -> `_`) and uses only the first result page (175 cards).
     A 404 changes nothing (no options, no alert).
   - Search text: first `<name>%20set:<set>%20cn:<collector>` (literal `%20` becomes a
     space; `%`, `&`, `#`, `+` are percent-escaped by `escapeSearchPart`), then the
     plain name (`findPrinting`). Cards with `NameBack` search `"<front> // <back>"`.
   - Completion: an XHR hook counts `window.__ccSearchStarted/__ccSearchDone`
     (`searchHookJS`, re-injected before each search), not the option count.
   - `importCard` fills `#import-index` with one option per face,
     `<name> (<SET> #<collector>)`, value = index into the response. The printing is
     chosen by parsing the trailing `(SET #num)`: exact collector match
     (case-insensitive) first, then a unique leading-zero-stripped match (`07` = `7`,
     Warn log). The List prints show as `(PLST #SNC-51)`. No match ->
     `ErrPrintingNotFound`. The face is picked by name (`selectFaceOption`).
   - The code sets `.value` and dispatches a `change` event, because the inline
     `onchange="changeCardIndex();"` does not fire on a plain value set.
   - `scryfallCard[index].layout` is the Scryfall layout. Backs are rendered only for
     `transform`, `modal_dfc`, `double_faced_token`, `reversible_card`, `battle`
     (`checkBackLayout`; other layouts with a back name -> `errNotDoubleFaced`).
2. **Margin** (`addMargin`): `frame` tab, `#selectFrameGroup` = `Margin`, wait for the
   `blackBorderExtensionThumb.png` thumbnail, click `#addToFull`.
3. **Artwork** (`replaceArtwork`): resolved by `findArtwork` before the tab opens
   (`<artworks>/<face name>.png`, else the single `.png` whose sanitized stem equals
   the sanitized face name; several matches fail). Upload with `chromedp.SetUploadFiles`
   on `input[type="file"][accept*=".png"][data-dropfunction="uploadArt"]`. Faces
   without artwork skip the tab and keep the official art.
4. **Set symbol** (`removeSetSymbol`): `#creator-menu-setSymbol > div:nth-child(3) > button`
   (positional and fragile; old selector `button.input.margin-bottom[onclick*="removeSetSymbol()"]`).
5. **Download** (`saveCard`): click `h3.download[onclick*="downloadCard"]`.

Import, margin and artwork are each wrapped in `waitForCanvasChange`: an in-page
64x90 FNV-1a fingerprint of `#previewCanvas` must change, then stay stable for 750 ms
while `art.complete` is true (`art` read with a `typeof art !== 'undefined'` guard).

## Downloads and browser lifecycle

- One Chrome per worker in its own `os.MkdirTemp` dir
  (`<tmp>/cardconjurer-workerN-*`). Downloads use
  `browser.SetDownloadBehavior(AllowAndName).WithDownloadPath(<tmp>/downloads).WithEventsEnabled(true)`;
  `saveCard` waits for `EventDownloadProgress` `completed` for the GUID from
  `EventDownloadWillBegin` (30 s timeout) and moves the file atomically to
  `<OutputCardsFolder>/<project>_<name>_<set>_<collector>.png` (`common.CardFileName`;
  back faces `common.CardFileNameBack`).
- `browserSession.close()`: `chromedp.Cancel` -> ctx cancel -> allocator cancel ->
  `os.RemoveAll` of the temp dir.
- `--skip-existing` works per face; split/adventure/flip `//` cards are re-imported
  each run to learn they have no back (backlog #29).

## When selectors break

1. Use the Playwright MCP to open `https://cardconjurer.app/`, take a snapshot, open
   the tab and find the new selector. Keep it to a few page loads.
2. Prefer stable attributes (`id`, `onclick*=` function names, `data-*`) over
   positional `nth-child` selectors.
3. Update this skill in the same change (skill edits need user approval).

## Testing

- Pure logic (search text, option parsing, printing match, file naming, JS helper
  strings) has unit tests without a browser.
- Browser flows: `//go:build integration`, skip unless `CC_BASE_URL` is set, at most
  2 workers, 1-3 cards, `t.TempDir()` for all output. Existing live tests:
  `integration*_test.go` (rendering, downloads, naming, artwork upload, DFC + split,
  narrowed search, headless).

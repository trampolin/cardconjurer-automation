---
name: cardconjurer-ui
description: How the Go code drives the CardConjurer web app (cardconjurer.app) with chromedp - DOM selectors, tab names, the render step order (import, margin, art, set symbol, download), timing quirks, downloads, and how to debug broken selectors with Playwright. Use when changing pkg/cardconjurer, fixing rendering or download bugs, or when CardConjurer's page changed.
---

# Driving CardConjurer

Target: `https://cardconjurer.app/` (public site, not ours, can change without notice).
Code: `pkg/cardconjurer/` - `browser.go` (Chrome lifecycle, tab helper), `load_card.go`
(import), `visuals.go` (margin, art, set symbol), `download.go` (download and move),
`worker.go` (per-card pipeline), `cardconjurer.go` (worker pool).

## Etiquette (mandatory)

- Never more than 2 workers in tests or experiments; use 1-3 cards.
- Do not add tight polling loops or retries without backoff against the site.
- Live runs only when the task explicitly asks for them.

## Page model

The creator page has tabs, each opened by clicking a header:

```
h3.selectable.readable-background[onclick*="toggleCreatorTabs"][onclick*="<tab>"]
```

Tabs used: `import`, `frame`, `art`, `setSymbol`. Helper: `worker.openTab(ctx, tab, waitSelectors...)`.
The rendered card is drawn on the canvas `#previewCanvas`.

## Render pipeline per card (current order)

1. **Import** (`importCard`, `loadCard`)
   - Open `import` tab, wait for `#import-name` and `#autoFrame`.
   - Set `#autoFrame` to `Seventh` (frame style chosen for all cards).
   - Ensure checkbox `#importAllPrints` is checked (clicking its parent element).
   - Clear `#import-index` options, set `#import-name` to the card's front name, send
     Tab to trigger the search, poll until `#import-index` has more than 1 option.
   - Option texts look like `Name (SET #collector)`, matched against
     `CardInfo.GetFullName()` = `"<Name> (<SET upper> #<collector>)"`. Select the
     matching option value.
   - Known gap: if no option matches, it currently only warns and renders the default
     print (backlog #4). The full name includes `//` for double-faced cards; check
     what CardConjurer shows for those before relying on the match.
2. **Margin** (`addMargin`)
   - Open `frame` tab, wait `#selectFrameGroup`, set it to `Margin`.
   - Wait for thumbnail `img[src="/img/frames/margins/blackBorderExtensionThumb.png"]`,
     click `#addToFull`.
   - Then waits for the canvas to change. The current implementation snapshots after
     the click and embeds the data URL in JS (backlog #6). A better pattern: hash the
     canvas in the page (e.g. length plus a sampled pixel checksum) before the
     click, then poll for a different hash with a timeout.
3. **Artwork** (`replaceArtwork`)
   - Open `art` tab, wait for `input[type="file"][accept*=".png"][data-dropfunction="uploadArt"]`.
   - If `<InputArtworkFolder>/<front name>.png` exists, `chromedp.SetUploadFiles` on
     that input. Missing artwork is not an error (keeps the official art).
   - No wait for the canvas redraw yet (backlog #6).
4. **Set symbol** (`removeSetSymbol`)
   - Open `setSymbol` tab, click `#creator-menu-setSymbol > div:nth-child(3) > button`
     (positional and fragile; the old selector was
     `button.input.margin-bottom[onclick*="removeSetSymbol()"]`).
5. **Download** (`saveCard`)
   - Click `h3.download[onclick*="downloadCard"]`. CardConjurer names the file
     `<card name>.png`, sometimes with a typographic apostrophe (`’`).
   - Current code waits for the file in `~/Downloads` and moves it to
     `<OutputCardsFolder>/<project>_<sanitized front>.png`. This must change
     (backlog #2): set the download dir per worker via CDP (cdproto `browser` package):
     ```go
     browser.SetDownloadBehavior(browser.SetDownloadBehaviorBehaviorAllow).
         WithDownloadPath(workerDownloadDir).
         WithEventsEnabled(true)
     ```
     and wait for `browser.EventDownloadProgress` with
     `State == browser.DownloadProgressStateCompleted` (`EventDownloadWillBegin`
     carries the suggested filename) instead of polling the filesystem.
     `download.default_directory` passed as a Chrome flag does nothing.

## Browser lifecycle

- One Chrome per worker: `chromedp.NewExecAllocator` + `chromedp.NewContext`, temp
  user-data dir from `os.MkdirTemp`. Keep the returned path and remove it on close
  (backlog #1). Keep both cancel funcs and call them on close.
- Headless is currently forced off (`headless=false`). New code should make it
  configurable; headless needs the download behavior set via CDP to work.
- Page load: navigate to base URL, `WaitReady("body")`, short sleep.

## When selectors break

1. Use the Playwright MCP (backend and tester agents) to open `https://cardconjurer.app/`,
   take a snapshot, open the relevant tab, and find the new selector. Keep it to a
   few page loads.
2. Prefer stable attributes (`id`, `onclick*=` function names, `data-*`) over
   positional `nth-child` selectors.
3. Update this skill with the new selectors in the same change.

## Testing

- Pure logic (option matching, file naming, canvas-hash comparison) gets unit tests
  without a browser. Extract it from chromedp code to make that possible.
- Browser flows: `//go:build integration`, skip unless `CC_BASE_URL` is set, 1 worker,
  1-3 well-known cards (e.g. `Lightning Bolt`, a double-faced card), `t.TempDir()` for
  all output.

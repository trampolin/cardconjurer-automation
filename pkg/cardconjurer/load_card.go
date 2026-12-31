package cardconjurer

import (
	"cardconjurer-automation/pkg/common"
	"context"
	"fmt"
	"github.com/chromedp/chromedp"
	"go.uber.org/zap"
	"strings"
	"time"
)

// importCard imports one face of a card. For cards with a back face name it
// returns the Scryfall layout of the imported entry (empty otherwise).
func (w *worker) importCard(log *zap.SugaredLogger, cardData common.CardInfo, f face, browserCtx context.Context) (string, error) {
	log.Infow("Starting import", "face", f.label())

	err := w.openTab(log, browserCtx, "import", "#import-name", "#autoFrame")
	if err != nil {
		return "", fmt.Errorf("open import tab: %w", err)
	}

	log.Info("Import tab opened, selecting option 'Seventh' in dropdown.")
	// Select option 'Seventh' in dropdown with id 'autoFrame' and wait for checkbox to be ready
	if err := chromedp.Run(browserCtx,
		chromedp.SetValue(`#autoFrame`, "Seventh"),
		chromedp.WaitReady(`#importAllPrints`, chromedp.ByID),
	); err != nil {
		return "", fmt.Errorf("select frame style 'Seventh': %w", err)
	}

	// Further actions: check_import_all_prints and load_card
	log.Info("Checking 'Import All Prints' checkbox and loading card")
	if err := w.checkImportAllPrints(log, browserCtx); err != nil {
		return "", fmt.Errorf("check 'Import All Prints': %w", err)
	}
	log.Info("Loading card")
	return w.loadCard(log, cardData, f, browserCtx)
}

func (w *worker) checkImportAllPrints(log *zap.SugaredLogger, browserCtx context.Context) error {
	var checked bool
	// Check if checkbox is checked
	err := chromedp.Run(browserCtx,
		chromedp.EvaluateAsDevTools(`document.querySelector('#importAllPrints')?.checked`, &checked),
	)
	if err != nil {
		return fmt.Errorf("read checkbox state: %w", err)
	}
	if !checked {
		log.Info("Checkbox 'Import All Prints' is not checked, clicking it.")
		// Click parent element of checkbox and wait until checkbox is visible again
		err = chromedp.Run(browserCtx,
			chromedp.EvaluateAsDevTools(`document.querySelector('#importAllPrints').parentElement.click()`, nil),
		)
		if err != nil {
			return fmt.Errorf("click checkbox: %w", err)
		}
	}
	return nil
}

// errLayoutUnreadable is the failure for a back-face card whose layout could
// not be read from the page.
func errLayoutUnreadable(front, back, value string) error {
	return fmt.Errorf("card %q has a back face %q but its layout could not be read from the page (scryfallCard[%s].layout)",
		front, back, value)
}

// checkBackLayout decides, from the layout pre of the first matching printing,
// whether a back face may be imported. It returns nil for a double-faced
// layout, an errNotDoubleFaced-wrapped error for any other layout (an outcome),
// and a plain error when the layout is empty (unreadable; a failure).
func checkBackLayout(pre, front, back, value string) error {
	switch {
	case pre == "":
		return errLayoutUnreadable(front, back, value)
	case !common.IsDoubleFacedLayout(pre):
		return fmt.Errorf("printing has layout %q: %w", pre, errNotDoubleFaced)
	}
	return nil
}

// searchResultTimeout bounds each wait of one import search: for the search to
// complete, and (if it is still in flight) for it to settle.
const searchResultTimeout = 10 * time.Second

// searchHookJS makes completion of CardConjurer's Scryfall search observable.
// It wraps XMLHttpRequest open/send for URLs containing
// api.scryfall.com/cards/search and counts sends (window.__ccSearchStarted) and
// loadend events (window.__ccSearchDone). The page's onreadystatechange (which
// runs importCard synchronously) fires before loadend, so when done == started
// the options are populated (or left empty on a 404). Idempotent; injected
// before every search because a page reload drops it.
const searchHookJS = `(() => {
	if (window.__ccSearchHook) { return true; }
	window.__ccSearchHook = true;
	window.__ccSearchStarted = 0;
	window.__ccSearchDone = 0;
	const isSearch = (u) => String(u).includes('api.scryfall.com/cards/search');
	const open = XMLHttpRequest.prototype.open;
	const send = XMLHttpRequest.prototype.send;
	XMLHttpRequest.prototype.open = function(method, url) {
		this.__ccSearch = isSearch(url);
		return open.apply(this, arguments);
	};
	XMLHttpRequest.prototype.send = function() {
		if (this.__ccSearch) {
			window.__ccSearchStarted++;
			this.addEventListener('loadend', () => { window.__ccSearchDone++; });
		}
		return send.apply(this, arguments);
	};
	return true;
})()`

const (
	searchCountersJS = `[window.__ccSearchStarted | 0, window.__ccSearchDone | 0]`
	searchSettledJS  = `(window.__ccSearchDone | 0) >= (window.__ccSearchStarted | 0)`
)

// searchCompletedJS is true once a search started after the `started` counter
// was read has finished.
func searchCompletedJS(started int) string {
	return fmt.Sprintf(`(window.__ccSearchStarted | 0) > %d && (window.__ccSearchDone | 0) >= (window.__ccSearchStarted | 0)`, started)
}

// pollBounded polls expr until true or searchResultTimeout. ok is false on
// timeout; err is set only if the parent context ended.
func pollBounded(browserCtx context.Context, expr string) (ok bool, err error) {
	pollCtx, cancel := context.WithTimeout(browserCtx, searchResultTimeout)
	defer cancel()
	runErr := chromedp.Run(pollCtx, chromedp.Poll(expr, nil, chromedp.WithPollingInterval(100*time.Millisecond)))
	if runErr == nil {
		return true, nil
	}
	if browserCtx.Err() != nil {
		return false, browserCtx.Err()
	}
	return false, nil
}

// readSearchCounters returns the started and done counters of searchHookJS.
func readSearchCounters(browserCtx context.Context) (started, done int, err error) {
	var c []int
	if err := chromedp.Run(browserCtx, chromedp.Evaluate(searchCountersJS, &c)); err != nil {
		return 0, 0, fmt.Errorf("read search counters: %w", err)
	}
	if len(c) != 2 {
		return 0, 0, fmt.Errorf("read search counters: unexpected value %v", c)
	}
	return c[0], c[1], nil
}

// searchImportOptions types text into #import-name, triggers the search (Tab)
// and returns the resulting #import-index options once the page's Scryfall
// request has completed (see searchHookJS). An empty slice with a nil error
// means the search completed without results (a 404 returns immediately).
// It never starts a search while an earlier one is still in flight, so a late
// response cannot be mistaken for this search's result or alter the page later.
func searchImportOptions(log *zap.SugaredLogger, browserCtx context.Context, text string) ([]importOption, error) {
	log.Infow("Searching import", "text", text)
	if err := chromedp.Run(browserCtx,
		chromedp.WaitVisible(`#import-name`, chromedp.ByID),
		chromedp.WaitReady(`#import-name`, chromedp.ByID),
		chromedp.Evaluate(searchHookJS, nil),
	); err != nil {
		return nil, fmt.Errorf("prepare import search: %w", err)
	}
	// Never overlap with an earlier search.
	if ok, err := pollBounded(browserCtx, searchSettledJS); err != nil {
		return nil, err
	} else if !ok {
		return nil, fmt.Errorf("previous import search did not finish within %s", searchResultTimeout)
	}
	startedBefore, _, err := readSearchCounters(browserCtx)
	if err != nil {
		return nil, err
	}

	if err := chromedp.Run(browserCtx,
		chromedp.Evaluate(`document.querySelectorAll('#import-index option').forEach(o => o.remove())`, nil),
		chromedp.SetValue(`#import-name`, text, chromedp.ByID),
		chromedp.Focus(`#import-name`, chromedp.ByID),
		chromedp.ActionFunc(func(ctx context.Context) error {
			return chromedp.SendKeys(`#import-name`, "\t", chromedp.ByID).Do(ctx)
		}),
	); err != nil {
		return nil, fmt.Errorf("prepare import fields: %w", err)
	}

	done, err := pollBounded(browserCtx, searchCompletedJS(startedBefore))
	if err != nil {
		return nil, err
	}
	if !done {
		started, _, err := readSearchCounters(browserCtx)
		if err != nil {
			return nil, err
		}
		if started <= startedBefore {
			return nil, fmt.Errorf("import search for %q was not triggered within %s", text, searchResultTimeout)
		}
		// Slow response: give this search one more bounded wait to settle.
		if ok, err := pollBounded(browserCtx, searchCompletedJS(startedBefore)); err != nil {
			return nil, err
		} else if !ok {
			return nil, fmt.Errorf("import search for %q still in flight after %s", text, 2*searchResultTimeout)
		}
	}

	var optionTexts, optionValues []string
	if err := chromedp.Run(browserCtx,
		chromedp.Evaluate(`Array.from(document.querySelectorAll('#import-index option')).map(o => o.textContent.trim())`, &optionTexts),
		chromedp.Evaluate(`Array.from(document.querySelectorAll('#import-index option')).map(o => o.value)`, &optionValues),
	); err != nil {
		return nil, fmt.Errorf("query dropdown options: %w", err)
	}
	if len(optionTexts) != len(optionValues) {
		return nil, fmt.Errorf("import dropdown changed while reading: %d texts, %d values", len(optionTexts), len(optionValues))
	}
	options := make([]importOption, len(optionTexts))
	for i := range optionTexts {
		options[i] = importOption{Text: optionTexts[i], Value: optionValues[i]}
	}
	return options, nil
}

func (w *worker) loadCard(log *zap.SugaredLogger, cardData common.CardInfo, f face, browserCtx context.Context) (string, error) {
	set, collector := cardData.GetSet(), cardData.GetCollectorNumber()
	front, back := cardData.GetNameFront(), cardData.GetNameBack()

	options, resolved, source, err := findPrinting(log,
		func(text string) ([]importOption, error) { return searchImportOptions(log, browserCtx, text) },
		front, back, set, collector)
	if err != nil {
		return "", fmt.Errorf("card %q (%s face): %w", front, f.label(), err)
	}
	log.Infow("Printing found", "search", source, "options", len(options))
	if resolved.Fallback {
		log.Warnw("Collector number matched without leading zeros",
			"requested", collector, "matched", resolved.Collector, "set", set)
	}

	if f.Back {
		// Check the layout before choosing a back option: a split or adventure
		// card may list a single option, which would make the choice fail even
		// though the card simply has no back.
		if first, ok := firstPrintingOption(options, set, collector); ok {
			var pre string
			if err := chromedp.Run(browserCtx, chromedp.Evaluate(importLayoutJS(first.Value), &pre)); err != nil {
				return "", fmt.Errorf("read layout of card %q: %w", cardData.GetNameFront(), err)
			}
			if err := checkBackLayout(pre, cardData.GetNameFront(), f.Name, first.Value); err != nil {
				return pre, err
			}
		}
	}
	value, err := selectFaceOption(options, set, collector, f.Name, f.Back)
	if err != nil {
		return "", fmt.Errorf("card %q (%s face): %w", cardData.GetNameFront(), f.label(), err)
	}

	// Select the option and dispatch "change" so the page's inline
	// onchange="changeCardIndex();" handler imports the chosen printing.
	// The import is asynchronous (art and frame images, then a redraw), so wait for
	// the canvas to redraw and settle before returning; otherwise the margin step
	// could race it. If the requested option is already selected the canvas may not
	// change, so the redraw is then not required (stability is still awaited).
	setUpper := strings.ToUpper(set)
	var current string
	if err := chromedp.Run(browserCtx,
		chromedp.Evaluate(`document.querySelector('#import-index')?.value ?? ''`, &current),
	); err != nil {
		return "", fmt.Errorf("read selected printing %s #%s: %w", setUpper, collector, err)
	}
	var selected bool
	selectAction := chromedp.ActionFunc(func(ctx context.Context) error {
		if err := chromedp.Evaluate(selectImportOptionJS(value), &selected).Do(ctx); err != nil {
			return err
		}
		if !selected {
			return fmt.Errorf("option value %q could not be selected", value)
		}
		return nil
	})
	if err := waitForCanvasChange(browserCtx, selectAction, requireImportChange(current, value), importCanvasTimeout); err != nil {
		return "", fmt.Errorf("select printing %s #%s (%s face): %w", setUpper, collector, f.label(), err)
	}

	// Cards with a back face name need the layout to know whether the back is a
	// physical side. Single-faced cards never need it.
	if cardData.GetNameBack() == "" {
		return "", nil
	}
	var layout string
	if err := chromedp.Run(browserCtx, chromedp.Evaluate(importLayoutJS(value), &layout)); err != nil {
		return "", fmt.Errorf("read layout of card %q: %w", cardData.GetNameFront(), err)
	}
	if layout == "" {
		return "", errLayoutUnreadable(cardData.GetNameFront(), cardData.GetNameBack(), value)
	}
	return layout, nil
}

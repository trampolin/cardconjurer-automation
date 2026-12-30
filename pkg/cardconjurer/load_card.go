package cardconjurer

import (
	"cardconjurer-automation/pkg/common"
	"context"
	"fmt"
	"github.com/chromedp/chromedp"
	"strings"
	"time"
)

func (w *worker) importCard(cardData common.CardInfo, browserCtx context.Context) error {
	w.logger.Info("Starting import")

	err := w.openTab(browserCtx, "import", "#import-name")
	if err != nil {
		w.logger.Errorw("Error opening import tab", "error", err)
		return err
	}

	// Click import tab and wait for dropdown to be visible
	if err := chromedp.Run(browserCtx,
		chromedp.Click(`h3.selectable.readable-background[onclick*="toggleCreatorTabs"][onclick*="import"]`),
		chromedp.WaitVisible(`#autoFrame`, chromedp.ByID),
	); err != nil {
		w.logger.Errorw("Error opening import tab", "error", err)
		return err
	}

	w.logger.Info("Import tab opened, selecting option 'Seventh' in dropdown.")
	// Select option 'Seventh' in dropdown with id 'autoFrame' and wait for checkbox to be ready
	if err := chromedp.Run(browserCtx,
		chromedp.SetValue(`#autoFrame`, "Seventh"),
		chromedp.WaitReady(`#importAllPrints`, chromedp.ByID),
	); err != nil {
		w.logger.Errorw("Error selecting 'Seventh' in dropdown", "error", err)
		return err
	}

	// Further actions: check_import_all_prints and load_card
	w.logger.Info("Checking 'Import All Prints' checkbox and loading card")
	if err := w.checkImportAllPrints(browserCtx); err != nil {
		w.logger.Errorw("Error checking 'Import All Prints' checkbox", "error", err)
		return err
	}
	w.logger.Info("Loading card")
	if err := w.loadCard(cardData, browserCtx); err != nil {
		w.logger.Errorw("Error loading card", "error", err)
		return err
	}

	return nil
}

func (w *worker) checkImportAllPrints(browserCtx context.Context) error {
	var checked bool
	// Check if checkbox is checked
	err := chromedp.Run(browserCtx,
		chromedp.EvaluateAsDevTools(`document.querySelector('#importAllPrints')?.checked`, &checked),
	)
	if err != nil {
		w.logger.Errorw("Error checking checkbox state", "error", err)
		return err
	}
	if !checked {
		w.logger.Info("Checkbox 'Import All Prints' is not checked, clicking it.")
		// Click parent element of checkbox and wait until checkbox is visible again
		err = chromedp.Run(browserCtx,
			chromedp.EvaluateAsDevTools(`document.querySelector('#importAllPrints').parentElement.click()`, nil),
		)
		if err != nil {
			w.logger.Errorw("Error clicking checkbox", "error", err)
			return err
		}
	}
	return nil
}

func (w *worker) loadCard(cardData common.CardInfo, browserCtx context.Context) error {
	// Before entering name: remove all options from dropdown
	w.logger.Info("Removing all options from #import-index before new search")
	if err := chromedp.Run(browserCtx,
		chromedp.Evaluate(`document.querySelectorAll('#import-index option').forEach(o => o.remove())`, nil),
	); err != nil {
		w.logger.Warnw("Could not remove options in dropdown", "error", err)
		// not a fatal error, continue
	}

	// Press tab: set focus, then send tab key as raw event, then wait for dropdown to be ready
	if err := chromedp.Run(browserCtx,
		chromedp.WaitVisible(`#import-name`, chromedp.ByID),
		chromedp.WaitReady(`#import-name`, chromedp.ByID),
		chromedp.SetValue(`#import-name`, cardData.GetNameFront(), chromedp.ByID),
		chromedp.Focus(`#import-name`, chromedp.ByID),
		chromedp.ActionFunc(func(ctx context.Context) error {
			return chromedp.SendKeys(`#import-name`, "\t", chromedp.ByID).Do(ctx)
		}),
		// Wait until at least one option in dropdown is loaded
		chromedp.Poll(`document.querySelectorAll('#import-index option').length > 1`, nil, chromedp.WithPollingInterval(100*time.Millisecond)),
		chromedp.WaitReady(`#import-index`, chromedp.ByID),
	); err != nil {
		w.logger.Errorw("Error preparing import fields", "error", err)
		return err
	}

	// Query all options in dropdown
	var optionTexts []string
	var optionValues []string
	if err := chromedp.Run(browserCtx,
		chromedp.Evaluate(`Array.from(document.querySelectorAll('#import-index option')).map(o => o.textContent.trim())`, &optionTexts),
		chromedp.Evaluate(`Array.from(document.querySelectorAll('#import-index option')).map(o => o.value)`, &optionValues),
	); err != nil {
		w.logger.Errorw("Error querying dropdown options", "error", err)
		return err
	}

	if len(optionTexts) != len(optionValues) {
		return fmt.Errorf("import dropdown changed while reading: %d texts, %d values", len(optionTexts), len(optionValues))
	}
	options := make([]importOption, len(optionTexts))
	for i := range optionTexts {
		options[i] = importOption{Text: optionTexts[i], Value: optionValues[i]}
	}

	set, collector := cardData.GetSet(), cardData.GetCollectorNumber()
	value, ok := findPrintingOption(options, set, collector)
	if !ok {
		return fmt.Errorf("card %q: %w: %s #%s (available: %s)", cardData.GetNameFront(),
			ErrPrintingNotFound, strings.ToUpper(set), collector, describePrintings(options, 5))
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
		return fmt.Errorf("read selected printing %s #%s: %w", setUpper, collector, err)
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
		w.logger.Errorw("Error importing selected printing", "error", err)
		return fmt.Errorf("select printing %s #%s: %w", setUpper, collector, err)
	}

	return nil
}

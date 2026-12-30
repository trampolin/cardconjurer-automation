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

func (w *worker) loadCard(log *zap.SugaredLogger, cardData common.CardInfo, f face, browserCtx context.Context) (string, error) {
	// Before entering name: remove all options from dropdown
	log.Info("Removing all options from #import-index before new search")
	if err := chromedp.Run(browserCtx,
		chromedp.Evaluate(`document.querySelectorAll('#import-index option').forEach(o => o.remove())`, nil),
	); err != nil {
		log.Warnw("Could not remove options in dropdown", "error", err)
		// not a fatal error, continue
	}

	// Press tab: set focus, then send tab key as raw event, then wait for dropdown to be ready
	if err := chromedp.Run(browserCtx,
		chromedp.WaitVisible(`#import-name`, chromedp.ByID),
		chromedp.WaitReady(`#import-name`, chromedp.ByID),
		chromedp.SetValue(`#import-name`, importSearchName(cardData.GetNameFront(), cardData.GetNameBack()), chromedp.ByID),
		chromedp.Focus(`#import-name`, chromedp.ByID),
		chromedp.ActionFunc(func(ctx context.Context) error {
			return chromedp.SendKeys(`#import-name`, "\t", chromedp.ByID).Do(ctx)
		}),
		// Wait until at least one option in dropdown is loaded
		chromedp.Poll(`document.querySelectorAll('#import-index option').length > 1`, nil, chromedp.WithPollingInterval(100*time.Millisecond)),
		chromedp.WaitReady(`#import-index`, chromedp.ByID),
	); err != nil {
		return "", fmt.Errorf("prepare import fields: %w", err)
	}

	// Query all options in dropdown
	var optionTexts []string
	var optionValues []string
	if err := chromedp.Run(browserCtx,
		chromedp.Evaluate(`Array.from(document.querySelectorAll('#import-index option')).map(o => o.textContent.trim())`, &optionTexts),
		chromedp.Evaluate(`Array.from(document.querySelectorAll('#import-index option')).map(o => o.value)`, &optionValues),
	); err != nil {
		return "", fmt.Errorf("query dropdown options: %w", err)
	}

	if len(optionTexts) != len(optionValues) {
		return "", fmt.Errorf("import dropdown changed while reading: %d texts, %d values", len(optionTexts), len(optionValues))
	}
	options := make([]importOption, len(optionTexts))
	for i := range optionTexts {
		options[i] = importOption{Text: optionTexts[i], Value: optionValues[i]}
	}

	set, collector := cardData.GetSet(), cardData.GetCollectorNumber()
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

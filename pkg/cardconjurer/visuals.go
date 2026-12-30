package cardconjurer

import (
	"context"
	"fmt"
	"github.com/chromedp/chromedp"
	"os"
	"path/filepath"
	"time"
)

const (
	marginCanvasTimeout  = 10 * time.Second
	importCanvasTimeout  = 20 * time.Second
	artworkCanvasTimeout = 20 * time.Second
)

func (w *worker) addMargin(browserCtx context.Context) error {
	// Click on the frame tab and wait for the dropdown to be visible
	w.logger.Info("Starting margin import")
	if err := chromedp.Run(browserCtx,
		chromedp.Click(`h3.selectable.readable-background[onclick*="toggleCreatorTabs"][onclick*="frame"]`),
		chromedp.WaitVisible(`#selectFrameGroup`, chromedp.ByID),
	); err != nil {
		return err
	}

	// Select "Margin" in the dropdown and wait for the button to be ready
	w.logger.Info("Selecting 'Margin' in frame dropdown")
	if err := chromedp.Run(browserCtx,
		chromedp.SetValue(`#selectFrameGroup`, "Margin"),
		chromedp.WaitReady(`#addToFull`, chromedp.ByID),
	); err != nil {
		return err
	}

	// Wait for the desired image element to load
	w.logger.Info("Waiting for margin image element")
	if err := chromedp.Run(browserCtx,
		chromedp.WaitReady(`img[src="/img/frames/margins/blackBorderExtensionThumb.png"]`),
	); err != nil {
		return err
	}

	// The snapshot is taken before the click; a timeout fails the card (see
	// waitForCanvasChange). Each card is freshly imported first, so the canvas has
	// no margin yet and the click must change it.
	w.logger.Info("Clicking 'addToFull' and waiting for canvas update")
	if err := waitForCanvasChange(browserCtx, chromedp.Click(`#addToFull`), true, marginCanvasTimeout); err != nil {
		return fmt.Errorf("add margin: %w", err)
	}

	w.logger.Info("Margin import finished")
	return nil
}

// artworkPath is the artwork file of a face in the input folder. An empty
// folder yields "" (no artwork).
func artworkPath(folder, faceName string) string {
	if folder == "" {
		return ""
	}
	return filepath.Join(folder, faceName+".png")
}

func (w *worker) replaceArtwork(f face, browserCtx context.Context) error {
	// Click on the artwork tab and wait for the file input to be visible
	w.logger.Info("Starting artwork import")
	inputSelector := `input[type="file"][accept*=".png"][data-dropfunction="uploadArt"]`
	err := w.openTab(
		browserCtx,
		"art",
		inputSelector,
	)
	if err != nil {
		return err
	}

	// Check if a matching PNG file exists in the artwork folder
	path := artworkPath(w.config.InputArtworkFolder, f.Name)
	if path == "" {
		w.logger.Info("No artwork folder configured, keeping the official art")
		return nil
	}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			w.logger.Infof("Artwork file not found: %s", path)
			return nil
		}

		return err
	}

	w.logger.Infof("Artwork file found: %s", path)
	// Set the file path as value for the file input
	if err := waitForCanvasChange(browserCtx, chromedp.SetUploadFiles(inputSelector, []string{path}), true, artworkCanvasTimeout); err != nil {
		return fmt.Errorf("upload artwork %s: %w", path, err)
	}
	w.logger.Infof("Artwork file %s set successfully.", path)

	return nil
}

func (w *worker) removeSetSymbol(browserCtx context.Context) error {
	//buttonSelector := `button.input.margin-bottom[onclick*="removeSetSymbol()"]`
	buttonSelector := `#creator-menu-setSymbol > div:nth-child(3) > button`

	err := w.openTab(browserCtx, "setSymbol", buttonSelector)
	if err != nil {
		return err
	}

	// Click the button to remove the set symbol
	if err := chromedp.Run(browserCtx,
		chromedp.Click(buttonSelector),
		chromedp.Sleep(250*time.Millisecond),
	); err != nil {
		return err
	}

	return nil
}

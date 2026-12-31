package cardconjurer

import (
	"cardconjurer-automation/pkg/artwork"
	"context"
	"fmt"
	"github.com/chromedp/chromedp"
	"go.uber.org/zap"
	"path/filepath"
	"time"
)

const (
	marginCanvasTimeout  = 10 * time.Second
	importCanvasTimeout  = 20 * time.Second
	artworkCanvasTimeout = 20 * time.Second
)

func (w *worker) addMargin(log *zap.SugaredLogger, browserCtx context.Context) error {
	// Click on the frame tab and wait for the dropdown to be visible
	log.Info("Starting margin import")
	if err := chromedp.Run(browserCtx,
		chromedp.Click(`h3.selectable.readable-background[onclick*="toggleCreatorTabs"][onclick*="frame"]`),
		chromedp.WaitVisible(`#selectFrameGroup`, chromedp.ByID),
	); err != nil {
		return err
	}

	// Select "Margin" in the dropdown and wait for the button to be ready
	log.Info("Selecting 'Margin' in frame dropdown")
	if err := chromedp.Run(browserCtx,
		chromedp.SetValue(`#selectFrameGroup`, "Margin"),
		chromedp.WaitReady(`#addToFull`, chromedp.ByID),
	); err != nil {
		return err
	}

	// Wait for the desired image element to load
	log.Info("Waiting for margin image element")
	if err := chromedp.Run(browserCtx,
		chromedp.WaitReady(`img[src="/img/frames/margins/blackBorderExtensionThumb.png"]`),
	); err != nil {
		return err
	}

	// The snapshot is taken before the click; a timeout fails the card (see
	// waitForCanvasChange). Each card is freshly imported first, so the canvas has
	// no margin yet and the click must change it.
	log.Info("Clicking 'addToFull' and waiting for canvas update")
	if err := waitForCanvasChange(browserCtx, chromedp.Click(`#addToFull`), true, marginCanvasTimeout); err != nil {
		return fmt.Errorf("add margin: %w", err)
	}

	log.Info("Margin import finished")
	return nil
}

// findArtwork locates the artwork file of a face in the input folder.
// "<faceName>.png" wins; otherwise the single .png file whose sanitized stem
// equals the sanitized face name is used. It returns "" (and no error) when
// there is no artwork, and an error when the sanitized match is ambiguous.
// matchedSanitized reports whether the path came from the sanitized match.
func findArtwork(folder, faceName string) (path string, matchedSanitized bool, err error) {
	return artwork.Find(folder, faceName)
}

func (w *worker) replaceArtwork(log *zap.SugaredLogger, f face, browserCtx context.Context) error {
	log.Info("Starting artwork import")
	path, sanitized, err := findArtwork(w.config.InputArtworkFolder, f.Name)
	if err != nil {
		return fmt.Errorf("find artwork: %w", err)
	}
	if path == "" {
		if w.config.InputArtworkFolder == "" {
			log.Info("No artwork folder configured, keeping the official art")
		} else {
			log.Infow("No artwork found, keeping the official art",
				"face", f.Name,
				"tried", filepath.Join(w.config.InputArtworkFolder, f.Name+".png"),
				"sanitizedMatch", "none")
		}
		return nil
	}
	if sanitized {
		log.Infow("Artwork matched by sanitized name", "face", f.Name, "file", path)
	}

	// Click on the artwork tab and wait for the file input to be visible
	inputSelector := `input[type="file"][accept*=".png"][data-dropfunction="uploadArt"]`
	if err := w.openTab(log, browserCtx, "art", inputSelector); err != nil {
		return err
	}

	log.Infof("Artwork file found: %s", path)
	// Set the file path as value for the file input
	if err := waitForCanvasChange(browserCtx, chromedp.SetUploadFiles(inputSelector, []string{path}), true, artworkCanvasTimeout); err != nil {
		return fmt.Errorf("upload artwork %s: %w", path, err)
	}
	log.Infof("Artwork file %s set successfully.", path)

	return nil
}

func (w *worker) removeSetSymbol(log *zap.SugaredLogger, browserCtx context.Context) error {
	//buttonSelector := `button.input.margin-bottom[onclick*="removeSetSymbol()"]`
	buttonSelector := `#creator-menu-setSymbol > div:nth-child(3) > button`

	err := w.openTab(log, browserCtx, "setSymbol", buttonSelector)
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

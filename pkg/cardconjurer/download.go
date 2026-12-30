package cardconjurer

import (
	"context"
	"fmt"
	"os"

	"github.com/chromedp/chromedp"

	"cardconjurer-automation/pkg/common"
)

// cardTargetPath is the path of the front face of a card.
func cardTargetPath(config *Config, card common.CardInfo) string {
	return faceTargetPath(config, card, frontFace(card))
}

func (w *worker) checkIfCardAlreadyExistsInTargetFolder(card common.CardInfo) (bool, error) {
	return w.faceFileExists(cardTargetPath(w.config, card))
}

// faceFileExists reports whether a rendered face file is already there.
func (w *worker) faceFileExists(targetPath string) (bool, error) {
	_, err := os.Stat(targetPath)
	switch {
	case err == nil:
		w.logger.Infof("Card file already exists: %s", targetPath)
		return true, nil
	case os.IsNotExist(err):
		return false, nil
	default:
		return false, fmt.Errorf("check file existence %s: %w", targetPath, err)
	}
}

func (w *worker) saveCard(f face, targetPath string, browserCtx context.Context) error {
	w.logger.Infow("Saving card", "face", f.label())
	if w.session == nil {
		return fmt.Errorf("save card: no browser session")
	}

	tracker := newDownloadTracker()
	listenCtx, stopListening := context.WithCancel(browserCtx)
	defer stopListening()
	chromedp.ListenTarget(listenCtx, tracker.Handle)

	if err := chromedp.Run(browserCtx,
		chromedp.Click(`h3.download[onclick*="downloadCard"]`),
	); err != nil {
		return fmt.Errorf("click download: %w", err)
	}

	guid, err := tracker.Wait(browserCtx, downloadTimeout)
	if err != nil {
		return fmt.Errorf("download %s face %q: %w", f.label(), f.Name, err)
	}

	w.logger.Infof("Moving file to: %s", targetPath)
	if err := finishDownload(w.session.ws.downloadDir, guid, targetPath); err != nil {
		return err
	}
	w.logger.Infof("File successfully moved: %s", targetPath)
	return nil
}

package cardconjurer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/chromedp/chromedp"

	"cardconjurer-automation/pkg/common"
)

// cardTargetPath is the single place that decides where a rendered card lives.
func cardTargetPath(config *Config, card common.CardInfo) string {
	return filepath.Join(config.OutputCardsFolder, common.CardFileName(config.ProjectName, card))
}

func (w *worker) checkIfCardAlreadyExistsInTargetFolder(card common.CardInfo) (bool, error) {
	targetPath := cardTargetPath(w.config, card)
	_, err := os.Stat(targetPath)
	switch {
	case err == nil:
		w.logger.Infof("Card already exists: %s", targetPath)
		return true, nil
	case os.IsNotExist(err):
		return false, nil
	default:
		return false, fmt.Errorf("check file existence %s: %w", targetPath, err)
	}
}

func (w *worker) saveCard(card common.CardInfo, browserCtx context.Context) error {
	w.logger.Info("Saving card")
	if w.session == nil {
		return fmt.Errorf("save card: no browser session")
	}
	targetPath := cardTargetPath(w.config, card)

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
		return fmt.Errorf("download card %q: %w", card.GetNameFront(), err)
	}

	w.logger.Infof("Moving file to: %s", targetPath)
	if err := finishDownload(w.session.ws.downloadDir, guid, targetPath); err != nil {
		return err
	}
	w.logger.Infof("File successfully moved: %s", targetPath)
	return nil
}

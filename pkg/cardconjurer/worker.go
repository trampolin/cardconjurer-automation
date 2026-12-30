package cardconjurer

import (
	"context"
	"time"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/report"
)

type worker struct {
	workerID int
	config   *Config
	session  *browserSession
	logger   *zap.SugaredLogger
}

func newWorker(workerID int, logger *zap.SugaredLogger, config *Config) *worker {
	return &worker{
		workerID: workerID,
		config:   config,
		logger:   logger.With("worker_id", workerID),
	}
}

// browserProcessor is the production cardProcessor: one worker with its own
// Chrome instance.
type browserProcessor struct {
	w          *worker
	browserCtx context.Context
}

// newBrowserProcessor opens a browser for the worker. Used as the default
// processorFactory.
func newBrowserProcessor(ctx context.Context, id int, cfg *Config, logger *zap.SugaredLogger) (cardProcessor, error) {
	w := newWorker(id, logger, cfg)
	browserCtx, err := w.openBrowser(ctx)
	if err != nil {
		return nil, err
	}
	return &browserProcessor{w: w, browserCtx: browserCtx}, nil
}

func (p *browserProcessor) Process(ctx context.Context, card common.CardInfo) (report.Status, error) {
	status, err := p.w.handleCard(card, p.browserCtx)
	if err != nil {
		return report.StatusFailed, err
	}
	if status == report.StatusRendered {
		select {
		case <-ctx.Done():
		case <-time.After(250 * time.Millisecond):
		}
	}
	return status, nil
}

func (p *browserProcessor) Close() {
	p.w.closeBrowser()
	p.w.logger.Info("Browser closed")
}

// handleCard returns StatusSkipped when the card file already exists and
// skipping is enabled, StatusRendered after a successful render.
func (w *worker) handleCard(card common.CardInfo, browserCtx context.Context) (report.Status, error) {
	oldLogger := w.logger
	w.logger = w.logger.With("card", card.GetFullName())
	defer func() {
		w.logger = oldLogger
	}()

	w.logger.Info("Processing card")

	if w.config.SkipExistingCards {
		exists, err := w.checkIfCardAlreadyExistsInTargetFolder(card)
		if err != nil {
			w.logger.Errorw("Error checking if card exists", "error", err)
			return report.StatusFailed, err
		}

		if exists {
			w.logger.Info("Card already exists, skipping generation")
			return report.StatusSkipped, nil
		}
	}

	err := w.importCard(card, browserCtx)
	if err != nil {
		w.logger.Errorw("Error importing card", "error", err)
		return report.StatusFailed, err
	}

	w.logger.Info("Card imported, adding margin")
	err = w.addMargin(browserCtx)
	if err != nil {
		w.logger.Errorw("Error adding margin", "error", err)
		return report.StatusFailed, err
	}

	err = w.replaceArtwork(card, browserCtx)
	if err != nil {
		w.logger.Errorw("Error replacing artwork", "error", err)
		return report.StatusFailed, err
	}

	err = w.removeSetSymbol(browserCtx)
	if err != nil {
		w.logger.Errorw("Error removing set symbol", "error", err)
		return report.StatusFailed, err
	}

	err = w.saveCard(card, browserCtx)
	if err != nil {
		w.logger.Errorw("Error saving card", "error", err)
		return report.StatusFailed, err
	}

	return report.StatusRendered, nil
}

package cardconjurer

import (
	"context"
	"errors"
	"fmt"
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
	// render renders one face and returns its layout. Nil means the real
	// browser pipeline; unit tests inject a fake here.
	render func(card common.CardInfo, f face, browserCtx context.Context) (string, error)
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

func (p *browserProcessor) Process(ctx context.Context, card common.CardInfo) (Outcome, error) {
	out, err := p.w.handleCard(card, p.browserCtx)
	if err != nil {
		return Outcome{Status: report.StatusFailed}, err
	}
	if out.Status == report.StatusRendered {
		select {
		case <-ctx.Done():
		case <-time.After(250 * time.Millisecond):
		}
	}
	return out, nil
}

func (p *browserProcessor) Close() {
	p.w.closeBrowser()
	p.w.logger.Info("Browser closed")
}

// handleCard renders the faces of a card that are needed. It returns
// StatusSkipped when no face had to be rendered, StatusRendered when at least
// one was. A back face is only handled for physically double-faced layouts; both
// faces must succeed (a front file already written stays on disk on failure).
func (w *worker) handleCard(card common.CardInfo, browserCtx context.Context) (Outcome, error) {
	oldLogger := w.logger
	w.logger = w.logger.With("card", card.GetFullName())
	defer func() {
		w.logger = oldLogger
	}()

	w.logger.Info("Processing card")

	hasNameBack := card.GetNameBack() != ""
	var frontExists, backExists bool
	if w.config.SkipExistingCards {
		var err error
		frontExists, err = w.faceFileExists(faceTargetPath(w.config, card, frontFace(card)))
		if err != nil {
			w.logger.Errorw("Error checking if card exists", "error", err)
			return Outcome{}, err
		}
		if hasNameBack {
			backExists, err = w.faceFileExists(faceTargetPath(w.config, card, backFace(card)))
			if err != nil {
				w.logger.Errorw("Error checking if card exists", "error", err)
				return Outcome{}, err
			}
		}
	}
	plan := planCard(w.config.SkipExistingCards, hasNameBack, frontExists, backExists)
	if plan.Done {
		w.logger.Info("Card already exists, skipping generation")
		if plan.HasBack {
			w.logger.Info("Back image taken from the existing file, not verified against the card layout")
		}
		return Outcome{Status: report.StatusSkipped, HasBack: plan.HasBack}, nil
	}

	if !plan.RenderFront {
		// Back-only: the front file exists and only the back is missing. The
		// back import reads the layout itself, so the front is not imported.
		_, err := w.renderFace(card, backFace(card), browserCtx)
		switch {
		case errors.Is(err, errNotDoubleFaced):
			w.logger.Infow("Card has a second name but is not physically double-faced, no back rendered",
				"back", card.GetNameBack(), "reason", err.Error())
			return Outcome{Status: report.StatusSkipped}, nil
		case err != nil:
			return Outcome{}, err
		}
		return Outcome{Status: report.StatusRendered, HasBack: true}, nil
	}

	layout, err := w.renderFace(card, frontFace(card), browserCtx)
	if err != nil {
		return Outcome{}, err
	}
	if !plan.NeedLayout {
		return Outcome{Status: report.StatusRendered}, nil
	}
	if !common.IsDoubleFacedLayout(layout) {
		w.logger.Infow("Card has a second name but is not physically double-faced, rendering the front only",
			"layout", layout, "back", card.GetNameBack())
		return Outcome{Status: report.StatusRendered}, nil
	}
	if !plan.RenderBack {
		w.logger.Info("Back image taken from the existing file")
		return Outcome{Status: report.StatusRendered, HasBack: true}, nil
	}
	if _, err := w.renderFace(card, backFace(card), browserCtx); err != nil {
		if errors.Is(err, errNotDoubleFaced) {
			err = fmt.Errorf("card %q: front import has layout %q (double-faced) but the back import disagrees: %w",
				card.GetNameFront(), layout, err)
		}
		return Outcome{}, err
	}
	return Outcome{Status: report.StatusRendered, HasBack: true}, nil
}

// errNotDoubleFaced is returned by renderFace for a back face whose imported
// layout is not physically double-faced. Nothing is rendered in that case.
var errNotDoubleFaced = errors.New("layout is not physically double-faced")

// renderFace renders one face. Tests replace it through worker.render.
func (w *worker) renderFace(card common.CardInfo, f face, browserCtx context.Context) (string, error) {
	if w.render != nil {
		return w.render(card, f, browserCtx)
	}
	return w.renderFaceInBrowser(card, f, browserCtx)
}

// renderFaceInBrowser runs the whole pipeline for one face: import, margin, artwork,
// set symbol, download. It returns the layout (see importCard) and logs the
// failing step once. For a back face it checks the layout right after the
// import and stops with errNotDoubleFaced before touching the page further.
func (w *worker) renderFaceInBrowser(card common.CardInfo, f face, browserCtx context.Context) (string, error) {
	w.logger.Infow("Rendering face", "face", f.label(), "name", f.Name)

	layout, err := w.importCard(card, f, browserCtx)
	if errors.Is(err, errNotDoubleFaced) {
		return "", err // an outcome, not a failure; the caller decides and logs
	}
	if err != nil {
		w.logger.Errorw("Error importing card", "error", err, "face", f.label())
		return "", err
	}
	if f.Back && !common.IsDoubleFacedLayout(layout) {
		return layout, fmt.Errorf("back import reports layout %q: %w", layout, errNotDoubleFaced)
	}

	w.logger.Info("Card imported, adding margin")
	if err := w.addMargin(browserCtx); err != nil {
		w.logger.Errorw("Error adding margin", "error", err, "face", f.label())
		return "", err
	}

	if err := w.replaceArtwork(f, browserCtx); err != nil {
		w.logger.Errorw("Error replacing artwork", "error", err, "face", f.label())
		return "", err
	}

	if err := w.removeSetSymbol(browserCtx); err != nil {
		w.logger.Errorw("Error removing set symbol", "error", err, "face", f.label())
		return "", err
	}

	if err := w.saveCard(f, faceTargetPath(w.config, card, f), browserCtx); err != nil {
		w.logger.Errorw("Error saving card", "error", err, "face", f.label())
		return "", err
	}
	return layout, nil
}

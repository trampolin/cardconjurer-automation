// Package pipeline renders decklist rows natively: Scryfall lookup, artwork
// resolution (custom PNG first, else the Scryfall art_crop), pkg/render and an
// atomic PNG write. It reports exactly one report.Result per input card with
// the same semantics as the legacy pkg/cardconjurer worker pool.
package pipeline

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sync"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/artwork"
	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/render"
	"cardconjurer-automation/pkg/report"
	"cardconjurer-automation/pkg/scryfall"
)

// Result is the per-card outcome sent on the output channel.
type Result = report.Result

// RenderFunc renders one card. *render.Renderer's Render method fits.
type RenderFunc func(card render.Card, art image.Image, opts ...render.Option) (*image.RGBA, error)

// Config configures a Pipeline.
type Config struct {
	// Workers is the number of parallel renderers (minimum 1).
	Workers int
	// ArtworkFolder holds the custom artwork PNGs (may be empty).
	ArtworkFolder string
	// OutputFolder receives the rendered PNGs.
	OutputFolder string
	// ProjectName prefixes the PNG file names (common.CardFileName).
	ProjectName string
	// SkipExisting leaves cards whose PNG already exists untouched.
	SkipExisting bool
	// RenderOptions are passed to every render.
	RenderOptions []render.Option
	// BottomLine is render.Card.BottomLine; empty means render.DefaultBottomLine.
	BottomLine string
	// NoBottomLine omits the bottom line entirely (render.WithoutBottomLine).
	NoBottomLine bool
	// Scryfall provides card data and art_crop images. Required.
	Scryfall scryfall.Source
	// Render defaults to a shared render.New().Render.
	Render RenderFunc
}

// Pipeline renders a list of cards. Create it with New and call Run once.
type Pipeline struct {
	config     Config
	cards      []common.CardInfo
	outputChan chan Result
	logger     *zap.SugaredLogger
	render     RenderFunc
	renderOpts []render.Option
	stopCh     chan struct{}
	stopOnce   sync.Once
}

// New validates the configuration and creates a Pipeline.
func New(cfg Config, logger *zap.SugaredLogger, cards []common.CardInfo) (*Pipeline, error) {
	if cfg.Scryfall == nil {
		return nil, errors.New("pipeline: scryfall source is nil")
	}
	if cfg.OutputFolder == "" {
		return nil, errors.New("pipeline: output folder is empty")
	}
	if logger == nil {
		logger = zap.NewNop().Sugar()
	}
	p := &Pipeline{
		config: cfg,
		cards:  cards,
		// Buffered for one result per card, so sends never block.
		outputChan: make(chan Result, len(cards)),
		logger:     logger,
		render:     cfg.Render,
		stopCh:     make(chan struct{}),
	}
	if p.render == nil {
		p.render = render.New().Render
	}
	p.renderOpts = append([]render.Option(nil), cfg.RenderOptions...)
	if cfg.NoBottomLine {
		p.renderOpts = append(p.renderOpts, render.WithoutBottomLine())
	}
	return p, nil
}

// GetOutputChan returns the channel with exactly one Result per input card.
// It is closed when Run returns, on every path.
func (p *Pipeline) GetOutputChan() <-chan Result { return p.outputChan }

// Stop requests a graceful stop: no new card is started, in-flight cards
// finish, and cards not yet started are reported as not processed. Safe to
// call multiple times and from any goroutine. A hard stop is done by
// cancelling the context passed to Run.
func (p *Pipeline) Stop() { p.stopOnce.Do(func() { close(p.stopCh) }) }

func (p *Pipeline) stopped() bool {
	select {
	case <-p.stopCh:
		return true
	default:
		return false
	}
}

func identifierOf(c common.CardInfo) scryfall.Identifier {
	return scryfall.Identifier{Set: c.GetSet(), CollectorNumber: c.GetCollectorNumber()}
}

func (p *Pipeline) frontPath(c common.CardInfo) string {
	return filepath.Join(p.config.OutputFolder, common.CardFileName(p.config.ProjectName, c))
}

func (p *Pipeline) backPath(c common.CardInfo) string {
	return filepath.Join(p.config.OutputFolder, common.CardFileNameBack(p.config.ProjectName, c))
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// planSkip decides, without Scryfall data, whether a card is already done.
// A row with a back name and an existing front but no back file needs the
// layout, so it is not decided here (see process).
func (p *Pipeline) planSkip(c common.CardInfo) (Result, bool) {
	if !p.config.SkipExisting || !fileExists(p.frontPath(c)) {
		return Result{}, false
	}
	switch {
	case c.GetNameBack() == "":
		return Result{Card: c, Status: report.StatusSkipped}, true
	case fileExists(p.backPath(c)):
		// Both files exist: trust the disk, the layout is not re-checked (backlog #27).
		return Result{Card: c, Status: report.StatusSkipped, HasBack: true}, true
	}
	return Result{}, false
}

type job struct {
	card common.CardInfo
	data scryfall.Card
}

// Run processes all cards and returns when every card has a Result. It closes
// the output channel before returning. Call it once.
func (p *Pipeline) Run(ctx context.Context) {
	defer close(p.outputChan)

	var need []common.CardInfo
	for _, c := range p.cards {
		if r, done := p.planSkip(c); done {
			p.logger.Infow("Card exists, skipping", "card", c.GetFullName())
			p.outputChan <- r
			continue
		}
		need = append(need, c)
	}
	if len(need) == 0 {
		return
	}

	jobs := p.resolve(ctx, need)

	workers := p.config.Workers
	if workers < 1 {
		workers = 1
	}
	cardsChan := make(chan job) // unbuffered: nothing is queued
	var wg sync.WaitGroup
	p.logger.Infof("Starting %d worker(s)", workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			p.runWorker(ctx, id, cardsChan)
		}(i)
	}

	next := 0
dispatch:
	for next < len(jobs) {
		if ctx.Err() != nil || p.stopped() {
			break
		}
		select {
		case cardsChan <- jobs[next]:
			next++
		case <-ctx.Done():
			break dispatch
		case <-p.stopCh:
			break dispatch
		}
	}
	close(cardsChan)
	wg.Wait()

	for _, j := range jobs[next:] {
		p.outputChan <- Result{Card: j.card, Status: report.StatusNotProcessed, Err: ctx.Err()}
	}
	p.logger.Info("All workers have finished their work.")
}

// resolve looks every card up with one deduplicated batch lookup. Cards that
// cannot be processed get their Result here; the others are returned as jobs
// in decklist order.
func (p *Pipeline) resolve(ctx context.Context, need []common.CardInfo) []job {
	seen := make(map[scryfall.Identifier]bool, len(need))
	ids := make([]scryfall.Identifier, 0, len(need))
	for _, c := range need {
		id := identifierOf(c)
		if k := id.Key(); !seen[k] {
			seen[k] = true
			ids = append(ids, id)
		}
	}

	// A graceful stop also aborts the lookup: no card starts after it.
	lookupCtx, cancelLookup := context.WithCancel(ctx)
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		select {
		case <-p.stopCh:
			cancelLookup()
		case <-lookupCtx.Done():
		}
	}()
	p.logger.Infof("Looking up %d printing(s) on Scryfall", len(ids))
	res, lookupErr := p.config.Scryfall.Lookup(lookupCtx, ids)
	cancelLookup()
	<-watchDone

	interrupted := lookupErr != nil
	cancelErr := ctx.Err() // nil for a graceful Stop
	notProcessed := func(c common.CardInfo) {
		p.outputChan <- Result{Card: c, Status: report.StatusNotProcessed, Err: cancelErr}
	}
	notFound := make(map[scryfall.Identifier]bool, len(res.NotFound))
	for _, id := range res.NotFound {
		notFound[id.Key()] = true
	}
	jobs := make([]job, 0, len(need))
	for _, c := range need {
		id := identifierOf(c)
		data, err := res.For(id)
		if err == nil {
			jobs = append(jobs, job{card: c, data: data})
			continue
		}
		k := id.Key()
		_, failed := res.Failed[k]
		switch {
		case failed && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)):
			notProcessed(c)
			continue
		case failed || notFound[k] || !interrupted:
			// Definite result: final even when the run is stopped or cancelled.
			p.logger.Errorw("Card lookup failed", "card", c.GetFullName(), "error", err)
			p.outputChan <- Result{Card: c, Status: report.StatusFailed, Err: fmt.Errorf("card %q: %w", c.GetFullName(), err)}
		default:
			// No entry: the interrupted lookup never resolved it.
			notProcessed(c)
		}
	}
	return jobs
}

func (p *Pipeline) runWorker(ctx context.Context, id int, cardsChan <-chan job) {
	for {
		select {
		case <-ctx.Done():
			return
		case j, ok := <-cardsChan:
			if !ok {
				return
			}
			// A card may be handed over in the same instant a stop is requested.
			if ctx.Err() != nil || p.stopped() {
				p.outputChan <- Result{Card: j.card, Status: report.StatusNotProcessed, Err: ctx.Err()}
				continue
			}
			logger := p.logger.With("worker_id", id, "card", j.card.GetFullName())
			out, err := p.process(ctx, logger, j)
			switch {
			case err != nil && ctx.Err() != nil:
				// Aborted by a hard stop: not a card problem.
				p.outputChan <- Result{Card: j.card, Status: report.StatusNotProcessed, Err: err}
			case err != nil:
				logger.Errorw("Card failed", "error", err)
				p.outputChan <- Result{Card: j.card, Status: report.StatusFailed, Err: err}
			default:
				p.outputChan <- Result{Card: j.card, Status: out.Status, HasBack: out.HasBack}
			}
		}
	}
}

type outcome struct {
	Status  report.Status
	HasBack bool
}

func (p *Pipeline) process(ctx context.Context, logger *zap.SugaredLogger, j job) (outcome, error) {
	front := p.frontPath(j.card)

	// Row with a back name, existing front, no back file: the layout decides.
	if p.config.SkipExisting && j.card.GetNameBack() != "" && fileExists(front) &&
		!common.IsDoubleFacedLayout(j.data.Layout) {
		logger.Infow("Front exists and the card has no printed back, skipping", "layout", j.data.Layout)
		return outcome{Status: report.StatusSkipped}, nil
	}

	rc, err := scryfall.ToRenderCard(j.data)
	if err != nil {
		return outcome{}, fmt.Errorf("card %q: %w", j.card.GetFullName(), err)
	}
	rc.BottomLine = p.config.BottomLine

	art, err := p.loadArt(ctx, logger, j)
	if err != nil {
		return outcome{}, fmt.Errorf("card %q: %w", j.card.GetFullName(), err)
	}
	if err := ctx.Err(); err != nil {
		return outcome{}, fmt.Errorf("card %q: %w", j.card.GetFullName(), err)
	}

	img, err := p.render(rc, art, p.renderOpts...)
	if err != nil {
		return outcome{}, fmt.Errorf("card %q: render: %w", j.card.GetFullName(), err)
	}
	if err := writePNGAtomic(front, img, png.Encode); err != nil {
		return outcome{}, fmt.Errorf("card %q: %w", j.card.GetFullName(), err)
	}
	logger.Infow("Card rendered", "file", front)
	return outcome{Status: report.StatusRendered}, nil
}

// loadArt returns the custom artwork if there is one, else the Scryfall
// art_crop. There is no grey fallback: a card without art fails.
func (p *Pipeline) loadArt(ctx context.Context, logger *zap.SugaredLogger, j job) (image.Image, error) {
	face := j.card.GetNameFront()
	path, sanitized, err := artwork.Find(p.config.ArtworkFolder, face)
	if err != nil {
		return nil, fmt.Errorf("find artwork: %w", err)
	}
	if path != "" {
		img, err := decodePNGFile(path)
		if err != nil {
			return nil, fmt.Errorf("custom artwork %s: %w", path, err)
		}
		logger.Infow("Using custom artwork", "file", path, "sanitizedMatch", sanitized)
		return img, nil
	}
	img, cachePath, err := p.config.Scryfall.ArtCrop(ctx, j.data)
	if err != nil {
		return nil, fmt.Errorf("no custom artwork and Scryfall art_crop failed: %w", err)
	}
	logger.Warnw("No custom artwork, using the low-resolution Scryfall art_crop",
		"face", face, "artCrop", cachePath)
	return img, nil
}

func decodePNGFile(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	defer f.Close() // read only
	img, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode png: %w", err)
	}
	return img, nil
}

// writePNGAtomic encodes img into a temp file next to path and renames it, so
// a failure never leaves a partial file under the final name (and an existing
// file stays untouched).
func writePNGAtomic(path string, img image.Image, encode func(io.Writer, image.Image) error) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".tmp-*.png")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmp := f.Name()
	encErr := encode(f, img)
	var chmodErr error
	if encErr == nil {
		// CreateTemp makes the file 0600; rendered cards should be readable.
		chmodErr = f.Chmod(0o644)
	}
	closeErr := f.Close()
	if encErr != nil || chmodErr != nil || closeErr != nil {
		removeBestEffort(tmp)
		if encErr != nil {
			return fmt.Errorf("encode png: %w", encErr)
		}
		if chmodErr != nil {
			return fmt.Errorf("chmod temp file: %w", chmodErr)
		}
		return fmt.Errorf("close temp file: %w", closeErr)
	}
	if err := os.Rename(tmp, path); err != nil {
		removeBestEffort(tmp)
		return fmt.Errorf("rename to %s: %w", path, err)
	}
	return nil
}

func removeBestEffort(path string) {
	_ = os.Remove(path) // leftover temp file; the error that led here is returned to the caller
}

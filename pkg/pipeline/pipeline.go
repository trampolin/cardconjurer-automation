// Package pipeline renders decklist rows natively: Scryfall lookup, artwork
// resolution (custom PNG first, else the Scryfall art_crop), pkg/render and an
// atomic PNG write. It reports exactly one report.Result per input card,
// whatever happens to it.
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
	"slices"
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

// backPath is the back face file; backName is the Scryfall back face name (see
// backFaceName), the single source of the back file name.
func (p *Pipeline) backPath(c common.CardInfo, backName string) string {
	return filepath.Join(p.config.OutputFolder, common.CardFileNameBackFace(p.config.ProjectName, c, backName))
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// backFaceName returns the name of the back face of a double-faced card: the
// Scryfall back face name (card_faces[1]), else, if Scryfall lists no two faces,
// the decklist's back name. It is "" for single-faced layouts.
func backFaceName(data scryfall.Card, c common.CardInfo) string {
	if !common.IsDoubleFacedLayout(data.Layout) {
		return ""
	}
	if len(data.CardFaces) >= 2 && data.CardFaces[1].Name != "" {
		return data.CardFaces[1].Name
	}
	return c.GetNameBack()
}

// fallbackSkip is the decision for a card without usable Scryfall data (failed or
// interrupted lookup): with --skip-existing and an existing front, trust the disk
// so offline re-runs and stops keep finished rows. A decklist back name with an
// existing back file keeps the back. Limit (backlog #71): a row naming only the
// front cannot find its back without Scryfall's back face name, so such a DFC is
// skipped without a back. Not used for printings Scryfall reports as not found.
func (p *Pipeline) fallbackSkip(c common.CardInfo) (Result, bool) {
	if !p.config.SkipExisting || !fileExists(p.frontPath(c)) {
		return Result{}, false
	}
	if b := c.GetNameBack(); b != "" && fileExists(p.backPath(c, b)) {
		return Result{Card: c, Status: report.StatusSkipped, HasBack: true, BackName: b}, true
	}
	return Result{Card: c, Status: report.StatusSkipped}, true
}

// notProcessedResult is the result of a card that was never started and has no
// Scryfall data (failed or interrupted lookup): not
// processed, except that with --skip-existing a row whose files already exist
// counts as skipped (fallbackSkip), so it stays in the XML and the grid.
func (p *Pipeline) notProcessedResult(c common.CardInfo, err error) Result {
	if r, ok := p.fallbackSkip(c); ok {
		return r
	}
	return Result{Card: c, Status: report.StatusNotProcessed, Err: err}
}

type job struct {
	card common.CardInfo
	data scryfall.Card
}

// Run processes all cards and returns when every card has a Result. It closes
// the output channel before returning. Call it once.
func (p *Pipeline) Run(ctx context.Context) {
	defer close(p.outputChan)

	// Every card goes through the (batched, cached) Scryfall lookup, also with
	// --skip-existing: only the layout tells whether a card has a back.
	if len(p.cards) == 0 {
		return
	}
	need := p.cards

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
		p.outputChan <- p.notDispatchedResult(j, ctx.Err())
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
			p.outputChan <- p.notProcessedResult(c, cancelErr)
			continue
		case notFound[k]:
			// Scryfall does not know the printing: failed, even when a front file exists.
			p.logger.Errorw("Card lookup failed", "card", c.GetFullName(), "error", err)
			p.outputChan <- Result{Card: c, Status: report.StatusFailed, Err: fmt.Errorf("card %q: %w", c.GetFullName(), err)}
		case failed || !interrupted:
			// Definite result: final even when the run is stopped or cancelled.
			if r, ok := p.fallbackSkip(c); ok {
				p.logger.Warnw("Card lookup failed, skipping because the front file exists", "card", c.GetFullName(), "error", err)
				p.outputChan <- r
				continue
			}
			p.logger.Errorw("Card lookup failed", "card", c.GetFullName(), "error", err)
			p.outputChan <- Result{Card: c, Status: report.StatusFailed, Err: fmt.Errorf("card %q: %w", c.GetFullName(), err)}
		default:
			// No entry: the interrupted lookup never resolved it.
			p.outputChan <- p.notProcessedResult(c, cancelErr)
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
				p.outputChan <- p.notDispatchedResult(j, ctx.Err())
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
				p.outputChan <- Result{Card: j.card, Status: out.Status, HasBack: out.HasBack, BackName: out.BackName}
			}
		}
	}
}

type outcome struct {
	Status   report.Status
	HasBack  bool
	BackName string
}

// existingOutcome is the data-aware skip-existing decision for a resolved card:
// skipped when SkipExisting is on and the front exists, for a double-faced card
// only when the back (named by Scryfall's back face) exists too.
func (p *Pipeline) existingOutcome(j job) (outcome, bool) {
	if !p.config.SkipExisting || !fileExists(p.frontPath(j.card)) {
		return outcome{}, false
	}
	if !common.IsDoubleFacedLayout(j.data.Layout) {
		return outcome{Status: report.StatusSkipped}, true
	}
	backName := backFaceName(j.data, j.card)
	if backName != "" && fileExists(p.backPath(j.card, backName)) {
		return outcome{Status: report.StatusSkipped, HasBack: true, BackName: backName}, true
	}
	return outcome{}, false
}

// notDispatchedResult is the result of a resolved card that was never started
// (stop or cancel): skipped when existingOutcome says it is complete on disk,
// else not processed.
func (p *Pipeline) notDispatchedResult(j job, err error) Result {
	if out, ok := p.existingOutcome(j); ok {
		return Result{Card: j.card, Status: out.Status, HasBack: out.HasBack, BackName: out.BackName}
	}
	return Result{Card: j.card, Status: report.StatusNotProcessed, Err: err}
}

func (p *Pipeline) process(ctx context.Context, logger *zap.SugaredLogger, j job) (outcome, error) {
	front := p.frontPath(j.card)
	doubleFaced := common.IsDoubleFacedLayout(j.data.Layout)
	backName := backFaceName(j.data, j.card)
	if doubleFaced && backName != "" {
		if csv := j.card.GetNameBack(); csv != "" && common.SanitizeName(csv) != common.SanitizeName(backName) {
			logger.Warnw("Decklist back name differs from Scryfall, using Scryfall's",
				"decklistBack", csv, "scryfallBack", backName)
		}
	}
	var back string
	if doubleFaced && backName != "" {
		back = p.backPath(j.card, backName)
	}

	if out, ok := p.existingOutcome(j); ok {
		logger.Infow("Front (and back) exist, skipping", "layout", j.data.Layout)
		return out, nil
	}

	imgs, err := p.renderFaces(ctx, logger, j)
	if err != nil {
		return outcome{}, err
	}

	// The back goes first: an existing front then implies the back was written.
	if len(imgs) == 2 {
		if back == "" { // cannot happen: two faces only for double-faced layouts
			return outcome{}, fmt.Errorf("card %q: no back face name", j.card.GetFullName())
		}
		if err := writePNGAtomic(back, imgs[1], png.Encode); err != nil {
			return outcome{}, fmt.Errorf("card %q: back: %w", j.card.GetFullName(), err)
		}
	}
	if err := writePNGAtomic(front, imgs[0], png.Encode); err != nil {
		if len(imgs) == 2 {
			logger.Errorw("Front write failed after the back was written: a new back now sits next to an old or missing front",
				"back", back, "front", front, "error", err)
		}
		return outcome{}, fmt.Errorf("card %q: %w", j.card.GetFullName(), err)
	}
	logger.Infow("Card rendered", "file", front, "back", back)
	return outcome{Status: report.StatusRendered, HasBack: len(imgs) == 2, BackName: backName}, nil
}

// renderFaces renders every face of the card in memory (front first, then the
// back of a double-faced card). Nothing is written.
func (p *Pipeline) renderFaces(ctx context.Context, logger *zap.SugaredLogger, j job) ([]*image.RGBA, error) {
	faces, err := scryfall.ToRenderFaces(j.data)
	if err != nil {
		return nil, fmt.Errorf("card %q: %w", j.card.GetFullName(), err)
	}

	imgs := make([]*image.RGBA, len(faces))
	for i := range faces {
		faces[i].BottomLine = p.config.BottomLine
		opts := p.renderOpts
		var art image.Image
		if faces[i].Halves != nil {
			var arts [2]image.Image
			arts, err = p.loadSplitArt(ctx, logger, j, faces[i].Halves)
			if err != nil {
				return nil, fmt.Errorf("card %q: %w", j.card.GetFullName(), err)
			}
			opts = append(slices.Clone(opts), render.WithSplitArt(arts[0], arts[1]))
		} else {
			art, err = p.loadArt(ctx, logger, j, i, faces[i].Name, faces[i].TypeLine)
			if err != nil {
				return nil, fmt.Errorf("card %q: %w", j.card.GetFullName(), err)
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("card %q: %w", j.card.GetFullName(), err)
		}
		imgs[i], err = p.render(faces[i], art, opts...)
		if err != nil {
			return nil, fmt.Errorf("card %q: render %q: %w", j.card.GetFullName(), faces[i].Name, err)
		}
	}
	return imgs, nil
}

// Rendered is a card rendered in memory by RenderCard.
type Rendered struct {
	Front *image.RGBA
	// Back is the back face of a double-faced card, else nil.
	Back *image.RGBA
	// BackName is the Scryfall back face name when Back is set.
	BackName string
}

// RenderCard renders one card from Scryfall data into memory with the pipeline's
// options and artwork folder (custom artwork first, as in a run). It never skips and
// writes nothing; WriteCard stores the result. It is safe to use without Run.
func (p *Pipeline) RenderCard(ctx context.Context, card common.CardInfo, data scryfall.Card) (*Rendered, error) {
	logger := p.logger.With("card", card.GetFullName())
	imgs, err := p.renderFaces(ctx, logger, job{card: card, data: data})
	if err != nil {
		return nil, err
	}
	r := &Rendered{Front: imgs[0]}
	if len(imgs) == 2 {
		r.Back = imgs[1]
		r.BackName = backFaceName(data, card)
		if r.BackName == "" {
			return nil, fmt.Errorf("card %q: no back face name", card.GetFullName())
		}
	}
	return r, nil
}

// WriteCard writes a rendered card below the output folder under the file names of
// card (back first, then the front), each atomically.
func (p *Pipeline) WriteCard(card common.CardInfo, r *Rendered) error {
	if r.Back != nil {
		if err := writePNGAtomic(p.backPath(card, r.BackName), r.Back, png.Encode); err != nil {
			return fmt.Errorf("card %q: back: %w", card.GetFullName(), err)
		}
	}
	if err := writePNGAtomic(p.frontPath(card), r.Front, png.Encode); err != nil {
		return fmt.Errorf("card %q: %w", card.GetFullName(), err)
	}
	return nil
}

// ArtworkFaceNames returns the names of the faces whose custom artwork the pipeline
// looks up for a card, in its order: the two Scryfall face names of a double-faced
// card, the two half names of a split card, else the decklist front name.
func ArtworkFaceNames(data scryfall.Card, card common.CardInfo) []string {
	switch {
	case common.IsDoubleFacedLayout(data.Layout) && len(data.CardFaces) >= 2:
		return []string{data.CardFaces[0].Name, data.CardFaces[1].Name}
	case data.Layout == "split" && len(data.CardFaces) == 2:
		return []string{data.CardFaces[0].Name, data.CardFaces[1].Name}
	}
	return []string{card.GetNameFront()}
}

// FrontPath is the PNG path of a card below the output folder.
func (p *Pipeline) FrontPath(card common.CardInfo) string { return p.frontPath(card) }

// BackPath is the PNG path of the back face of a double-faced card (backName:
// Scryfall's back face name).
func (p *Pipeline) BackPath(card common.CardInfo, backName string) string {
	return p.backPath(card, backName)
}

// loadArt returns the custom artwork of face i (by face name) if there is one,
// else the Scryfall art_crop of that face. There is no grey fallback: a card
// without art fails. For single-faced cards the decklist front name is used.
func (p *Pipeline) loadArt(ctx context.Context, logger *zap.SugaredLogger, j job, i int, faceName, typeLine string) (image.Image, error) {
	face := faceName
	if len(j.data.CardFaces) == 0 || !common.IsDoubleFacedLayout(j.data.Layout) {
		face = j.card.GetNameFront()
	}
	img, err := p.customArt(logger, face)
	if err != nil {
		return nil, err
	}
	if img != nil {
		return img, nil
	}
	artCard := j.data
	if common.IsDoubleFacedLayout(j.data.Layout) {
		artCard, err = scryfall.FaceArtCard(j.data, i)
		if err != nil {
			return nil, fmt.Errorf("no custom artwork for %q and %w", face, err)
		}
	}
	img, cachePath, err := p.config.Scryfall.ArtCrop(ctx, artCard)
	if err != nil {
		return nil, fmt.Errorf("no custom artwork for %q and Scryfall art_crop failed: %w", face, err)
	}
	logger.Warnw("No custom artwork, using the low-resolution Scryfall art_crop",
		"face", face, "artCrop", cachePath)
	if scryfall.IsCreatureSaga(typeLine) {
		// The crop of a creature saga contains printed text strips; never applied to
		// custom artwork (returned above). BorderColor is card-level because Scryfall
		// has no per-face border color.
		img = scryfall.CreatureSagaArt(img, j.data.BorderColor == "borderless")
	}
	return img, nil
}

// customArt returns the custom artwork for name, or nil if there is none.
func (p *Pipeline) customArt(logger *zap.SugaredLogger, name string) (image.Image, error) {
	path, sanitized, err := artwork.Find(p.config.ArtworkFolder, name)
	if err != nil {
		return nil, fmt.Errorf("find artwork: %w", err)
	}
	if path == "" {
		return nil, nil
	}
	img, err := decodePNGFile(path)
	if err != nil {
		return nil, fmt.Errorf("custom artwork %s: %w", path, err)
	}
	logger.Infow("Using custom artwork", "file", path, "sanitizedMatch", sanitized)
	return img, nil
}

// loadSplitArt returns the art of the two halves of a split card: custom artwork by
// half name first, else the matching half of the card's top-level art_crop (one wide
// image with both arts side by side, cut by scryfall.SplitArtHalves). The art_crop is
// only fetched when a half has no custom artwork.
func (p *Pipeline) loadSplitArt(ctx context.Context, logger *zap.SugaredLogger, j job, halves []render.Card) ([2]image.Image, error) {
	var arts [2]image.Image
	for i := range arts {
		img, err := p.customArt(logger, halves[i].Name)
		if err != nil {
			return arts, err
		}
		arts[i] = img
	}
	if arts[0] != nil && arts[1] != nil {
		return arts, nil
	}
	crop, cachePath, err := p.config.Scryfall.ArtCrop(ctx, j.data)
	if err != nil {
		return arts, fmt.Errorf("no custom artwork for %q and Scryfall art_crop failed: %w", j.data.Name, err)
	}
	first, second := scryfall.SplitArtHalves(crop)
	for i, cut := range [2]image.Image{first, second} {
		if arts[i] == nil {
			arts[i] = cut
			logger.Warnw("No custom artwork, using half of the low-resolution Scryfall art_crop",
				"half", halves[i].Name, "artCrop", cachePath)
		}
	}
	return arts, nil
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

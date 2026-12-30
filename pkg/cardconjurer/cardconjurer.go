package cardconjurer

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/report"
)

// Result is the per-card outcome sent on the output channel.
type Result = report.Result

// Outcome is what a processor reports for one card that did not fail.
type Outcome struct {
	// Status is StatusRendered or StatusSkipped.
	Status report.Status
	// HasBack is true if the card is physically double-faced and its back
	// image exists.
	HasBack bool
}

// cardProcessor renders cards for one worker. The production implementation
// owns a Chrome instance; tests use fakes.
type cardProcessor interface {
	// Process handles one card and returns an Outcome with StatusRendered or
	// StatusSkipped, or an error.
	Process(ctx context.Context, card common.CardInfo) (Outcome, error)
	// Close releases the browser and temp directories.
	Close()
}

// processorFactory creates the processor of worker id. A returned error means
// the worker could not start.
type processorFactory func(ctx context.Context, id int) (cardProcessor, error)

type CardConjurer struct {
	config     *Config
	cards      []common.CardInfo
	outputChan chan Result
	logger     *zap.SugaredLogger

	newProcessor processorFactory

	stopCh   chan struct{}
	stopOnce sync.Once

	startErrMu sync.Mutex
	startErr   error
}

func New(cfg *Config, logger *zap.SugaredLogger, cards []common.CardInfo) (*CardConjurer, error) {

	if cfg == nil {
		return nil, errors.New("config is nil")
	}

	cc := &CardConjurer{
		config: cfg,
		cards:  cards,
		// Buffered for one result per card, so sends never block.
		outputChan: make(chan Result, len(cards)),
		logger:     logger,
		stopCh:     make(chan struct{}),
	}
	cc.newProcessor = func(ctx context.Context, id int) (cardProcessor, error) {
		return newBrowserProcessor(ctx, id, cfg, logger)
	}
	return cc, nil
}

// GetOutputChan returns the channel with exactly one Result per input card.
// It is closed when Run returns, on every path.
func (cc *CardConjurer) GetOutputChan() <-chan Result {
	return cc.outputChan
}

// Stop requests a graceful stop: no new card is started, in-flight cards
// finish, and cards not yet started are reported as not processed. Safe to
// call multiple times and from any goroutine. A hard stop is done by
// cancelling the context passed to Run.
func (cc *CardConjurer) Stop() {
	cc.stopOnce.Do(func() { close(cc.stopCh) })
}

func (cc *CardConjurer) stopped() bool {
	select {
	case <-cc.stopCh:
		return true
	default:
		return false
	}
}

func (cc *CardConjurer) ListCards() {
	for _, card := range cc.cards {
		cc.logger.Info(card.GetFullName())
	}
}

// Run processes all cards with the configured number of workers and returns
// when every card has a Result. It closes the output channel before
// returning. Call it once.
func (cc *CardConjurer) Run(ctx context.Context) {
	defer close(cc.outputChan)

	workers := cc.config.Workers
	if workers < 1 {
		workers = 1
	}
	cardsChan := make(chan common.CardInfo) // unbuffered: nothing is queued
	var wg sync.WaitGroup

	cc.logger.Infof("Starting %d worker(s)", workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			cc.runWorker(ctx, id, cardsChan)
		}(i)
	}
	allDone := make(chan struct{})
	go func() {
		wg.Wait()
		close(allDone)
	}()

	cc.logger.Infof("Sending %d cards to workers", len(cc.cards))
	next := 0
dispatch:
	for next < len(cc.cards) {
		if ctx.Err() != nil || cc.stopped() {
			break
		}
		select {
		case cardsChan <- cc.cards[next]:
			next++
		case <-ctx.Done():
			break dispatch
		case <-cc.stopCh:
			break dispatch
		case <-allDone: // every worker exited (e.g. all failed to open a browser)
			break dispatch
		}
	}
	close(cardsChan)
	<-allDone

	if next < len(cc.cards) {
		interrupted := ctx.Err() != nil || cc.stopped()
		cc.startErrMu.Lock()
		startErr := cc.startErr
		cc.startErrMu.Unlock()
		for _, card := range cc.cards[next:] {
			switch {
			case !interrupted && startErr != nil:
				cc.outputChan <- Result{Card: card, Status: report.StatusFailed, Err: startErr}
			default:
				cc.outputChan <- Result{Card: card, Status: report.StatusNotProcessed}
			}
		}
	}
	cc.logger.Info("All workers have finished their work.")
}

func (cc *CardConjurer) runWorker(ctx context.Context, id int, cardsChan <-chan common.CardInfo) {
	logger := cc.logger.With("worker_id", id)
	logger.Info("Starting worker")
	defer logger.Info("Worker finished")

	proc, err := cc.newProcessor(ctx, id)
	if err != nil {
		logger.Errorw("Error opening browser", "error", err)
		cc.startErrMu.Lock()
		if cc.startErr == nil {
			cc.startErr = fmt.Errorf("worker %d could not start: %w", id, err)
		}
		cc.startErrMu.Unlock()
		return
	}
	defer proc.Close()

	for {
		select {
		case <-ctx.Done():
			return
		case card, ok := <-cardsChan:
			if !ok {
				return
			}
			// A card may be handed over in the same instant a stop is requested.
			if ctx.Err() != nil || cc.stopped() {
				cc.outputChan <- Result{Card: card, Status: report.StatusNotProcessed}
				continue
			}
			out, err := proc.Process(ctx, card)
			switch {
			case err != nil && ctx.Err() != nil:
				// Aborted by a hard stop: not a card problem.
				cc.outputChan <- Result{Card: card, Status: report.StatusNotProcessed, Err: err}
			case err != nil:
				cc.outputChan <- Result{Card: card, Status: report.StatusFailed, Err: err}
			default:
				cc.outputChan <- Result{Card: card, Status: out.Status, HasBack: out.HasBack}
			}
		}
	}
}

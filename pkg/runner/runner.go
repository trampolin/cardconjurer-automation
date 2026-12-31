// Package runner wires one run together: the render pipeline, the per-result
// callback, the MPC XML order and the summary. The CLI and the HTTP API both
// use it, so they behave the same.
package runner

import (
	"context"
	"strings"
	"sync"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/mpc"
	"cardconjurer-automation/pkg/pipeline"
	"cardconjurer-automation/pkg/report"
)

// Config configures a Runner.
type Config struct {
	// Pipeline is the pipeline configuration. OutputFolder and ProjectName are
	// also used for the XML order.
	Pipeline pipeline.Config
	// ProjectPath is the directory the <project>.xml order is written to.
	ProjectPath string
	// CardBack is the absolute path of the common cardback image (may be empty).
	CardBack string
	// OnResult, if set, is called for every result in arrival order, always from
	// the same goroutine, before the result is handed to the XML writer. It must
	// not block for long.
	OnResult func(report.Result)
}

// Outcome is what a finished run produced.
type Outcome struct {
	// Results holds one result per card in arrival order.
	Results []report.Result
	Summary report.Summary
	// XMLWritten is true if the order file was written.
	XMLWritten bool
	// XMLPath is where the order is (or would have been) written.
	XMLPath string
	// XMLErr is the XML write error, if any.
	XMLErr error
}

// Runner runs the pipeline once. Create it with New and call Run once.
type Runner struct {
	cfg    Config
	cards  []common.CardInfo
	logger *zap.SugaredLogger
	pl     *pipeline.Pipeline
	writer *mpc.MPC
}

// New creates the pipeline and the order writer for cards.
func New(cfg Config, logger *zap.SugaredLogger, cards []common.CardInfo) (*Runner, error) {
	if logger == nil {
		logger = zap.NewNop().Sugar()
	}
	pl, err := pipeline.New(cfg.Pipeline, logger, cards)
	if err != nil {
		return nil, err
	}
	writer := mpc.New(&mpc.Config{
		ProjectPath: cfg.ProjectPath,
		ProjectName: cfg.Pipeline.ProjectName,
		CardsFolder: cfg.Pipeline.OutputFolder,
		CardBack:    cfg.CardBack,
		Cards:       cards,
	}, logger)
	return &Runner{cfg: cfg, cards: cards, logger: logger, pl: pl, writer: writer}, nil
}

// Stop requests a graceful stop (see pipeline.Pipeline.Stop). Safe to call from
// any goroutine, any number of times, before or during Run.
func (r *Runner) Stop() { r.pl.Stop() }

// Run processes all cards and writes the XML order. It returns when everything
// is done. Cancelling ctx is the hard stop.
func (r *Runner) Run(ctx context.Context) Outcome {
	var wg sync.WaitGroup
	// One slot per card, so neither the tee nor the XML writer can block the other.
	toMPC := make(chan report.Result, len(r.cards))
	var out Outcome

	wg.Add(3)
	go func() {
		defer wg.Done()
		r.pl.Run(ctx)
	}()
	go func() {
		defer wg.Done()
		defer close(toMPC)
		for res := range r.pl.GetOutputChan() {
			out.Results = append(out.Results, res)
			if r.cfg.OnResult != nil {
				r.cfg.OnResult(res)
			}
			toMPC <- res
		}
	}()
	go func() {
		defer wg.Done()
		out.XMLWritten, out.XMLErr = r.writer.Run(toMPC)
	}()
	wg.Wait()

	out.XMLPath = r.writer.XMLPath()
	out.Summary = report.Summarize(out.Results)
	return out
}

// FilterCards keeps the cards whose front face name is in the comma separated
// filter (names are trimmed, matching is exact). An empty or whitespace-only
// filter keeps all cards.
func FilterCards(cards []common.CardInfo, filter string) []common.CardInfo {
	if strings.TrimSpace(filter) == "" {
		return cards
	}
	set := make(map[string]struct{})
	for _, name := range strings.Split(filter, ",") {
		set[strings.TrimSpace(name)] = struct{}{}
	}
	var kept []common.CardInfo
	for _, c := range cards {
		if _, ok := set[c.GetNameFront()]; ok {
			kept = append(kept, c)
		}
	}
	return kept
}

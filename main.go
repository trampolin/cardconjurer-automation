package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"cardconjurer-automation/pkg/api"
	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/pipeline"
	"cardconjurer-automation/pkg/render"
	"cardconjurer-automation/pkg/report"
	"cardconjurer-automation/pkg/resolver"
	"cardconjurer-automation/pkg/runner"
	"cardconjurer-automation/pkg/scryfall"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		os.Exit(runServe(os.Args[2:]))
	}
	os.Exit(run())
}

// watchSignals implements the two-stage interrupt: the first signal calls stop
// (graceful) and logs that a second one forces stop; the second calls cancel
// (hard), then release (e.g. signal.Stop so a third signal kills the process)
// and returns. It also returns when done is closed. interrupted is set on the
// first signal.
func watchSignals(sigCh <-chan os.Signal, done <-chan struct{}, logger *zap.SugaredLogger,
	stop, cancel, release func(), interrupted *atomic.Bool) {
	for n := 0; n < 2; n++ {
		select {
		case <-done:
			return
		case sig := <-sigCh:
			interrupted.Store(true)
			if n == 0 {
				logger.Warnw("Interrupt received: finishing in-flight cards, not starting new ones. Press Ctrl+C again to force stop", "signal", sig.String())
				stop()
			} else {
				logger.Warnw("Second interrupt received: forcing stop. Press Ctrl+C a third time to kill immediately", "signal", sig.String())
				cancel()
				release()
			}
		}
	}
}

// userAgentFor returns the Scryfall User-Agent for a build: the main module
// version when known, else scryfall.DefaultUserAgent (go run / go build in the
// repo reports "(devel)" or nothing).
func userAgentFor(info *debug.BuildInfo, ok bool) string {
	if !ok || info == nil {
		return scryfall.DefaultUserAgent
	}
	v := info.Main.Version
	if v == "" || v == "(devel)" {
		return scryfall.DefaultUserAgent
	}
	return "cardconjurer-automation/" + v
}

// cliArtistLineOptions returns the render options for the --artist-line flag: the
// line is off unless the flag is set.
func cliArtistLineOptions(artistLine bool) []render.Option {
	if artistLine {
		return nil
	}
	return []render.Option{render.WithoutArtistLine()}
}

// bottomLineSettings turns the --bottom-text flag into the pipeline settings.
// set is whether the flag was given explicitly: an explicit empty value means
// no bottom line, a flag that was not given keeps the renderer default.
func bottomLineSettings(value string, set bool) (text string, none bool) {
	if set && strings.TrimSpace(value) == "" {
		return "", true
	}
	return value, false
}

// validateWorkers rejects a --workers value below 1.
func validateWorkers(n int) error {
	if n < 1 {
		return fmt.Errorf("--workers must be at least 1, got %d", n)
	}
	return nil
}

// resolveCardback validates the --cardback flag. An empty value means no common
// cardback and returns "". Otherwise the path must exist and be a regular file;
// its absolute path is returned.
func resolveCardback(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("cardback image: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("cardback image %q is not a regular file", path)
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve cardback path %q: %w", path, err)
	}
	return abs, nil
}

// resolveNameList looks up the printings of a name list and writes the resolved
// CSV next to the decklist (see writeResolvedCSV). all is every row of the list,
// filtered the rows that are rendered (the cards filter, a subset of all).
// The lookup covers all rows, so the CSV holds the whole deck.
//
// It returns the cards to render (looked-up or pinned rows of filtered, in
// order) and a failed result for every row of filtered that was not found. A
// closed stop channel or a cancelled ctx ends it with an error before anything
// is written.
func resolveNameList(ctx context.Context, finder resolver.Finder, logger *zap.SugaredLogger,
	decklistPath string, all, filtered []common.CardInfo, stop <-chan struct{}) ([]common.CardInfo, []report.Result, error) {
	res, err := resolver.Resolve(ctx, finder, logger, all, stop)
	if err != nil {
		return nil, nil, err
	}

	for i, c := range all {
		if res.Cards[i] != nil {
			continue
		}
		if card, ok := c.(*decklist_parser.Card); ok && card.Line > 0 {
			logger.Warnw("Name not resolved, left out of the resolved CSV", "line", card.Line, "name", c.GetNameFront(), "error", res.Errs[i])
		} else {
			logger.Warnw("Name not resolved, left out of the resolved CSV", "name", c.GetNameFront(), "error", res.Errs[i])
		}
	}

	data, _, err := decklist_parser.WriteResolvedCSV(res.Cards)
	if err != nil {
		return nil, nil, err
	}
	if err := writeResolvedCSV(logger, decklistPath, data); err != nil {
		return nil, nil, err
	}

	var cards []common.CardInfo
	var failed []report.Result
	for _, p := range decklist_parser.RowIndexes(all, filtered) {
		if p < 0 {
			continue // cannot happen: filtered is a subset of all
		}
		if res.Cards[p] != nil {
			cards = append(cards, res.Cards[p])
			continue
		}
		failed = append(failed, report.Result{Card: all[p], Status: report.StatusFailed, Err: res.Errs[p]})
	}
	return cards, failed, nil
}

// unstampCSVCards swaps the stamped printings of 4-column CSV rows (after the
// cards filter) for their unstamped same-art printing, in memory only: the
// input file is never rewritten. Each swap is logged. An error means stop or
// cancel.
func unstampCSVCards(ctx context.Context, finder resolver.Finder, logger *zap.SugaredLogger,
	cards []common.CardInfo, stop <-chan struct{}) ([]common.CardInfo, error) {
	out, reps, err := resolver.Unstamp(ctx, finder, logger, cards, stop)
	if err != nil {
		return nil, err
	}
	for _, r := range reps {
		logger.Infof("using %s %s instead of stamped %s %s for %q; update the CSV to keep it",
			r.New.GetSet(), r.New.GetCollectorNumber(), r.Old.GetSet(), r.Old.GetCollectorNumber(), r.Old.GetNameFront())
	}
	return out, nil
}

// resolvedCSVPath is <decklist dir>/<decklist stem>.csv.
func resolvedCSVPath(decklistPath string) string {
	base := filepath.Base(decklistPath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	return filepath.Join(filepath.Dir(decklistPath), stem+".csv")
}

// writeResolvedCSV writes data to the resolved CSV path of decklistPath. An
// existing file is overwritten with a warning; the decklist itself (a name list
// saved as .csv) is never overwritten: a warning and no write.
func writeResolvedCSV(logger *zap.SugaredLogger, decklistPath string, data []byte) error {
	out := resolvedCSVPath(decklistPath)
	if in, err := os.Stat(decklistPath); err == nil {
		if st, err := os.Stat(out); err == nil && os.SameFile(in, st) {
			logger.Warnw("The decklist is itself the resolved CSV path, so the resolved CSV was not written: rename the name list to .txt (e.g. deck.txt) to get deck.csv with the found printings", "path", out)
			return nil
		}
	}
	if _, err := os.Stat(out); err == nil {
		logger.Warnw("Overwriting existing CSV with the resolved decklist", "path", out)
	}
	if err := writeFileAtomic(out, data); err != nil {
		return fmt.Errorf("write resolved decklist %q: %w", out, err)
	}
	logger.Infow("Resolved decklist written", "path", out)
	return nil
}

// writeFileAtomic writes data to a temp file in the target folder and renames it.
func writeFileAtomic(path string, data []byte) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(name) // best-effort cleanup; err is returned
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close() // the write error is the one to report
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Chmod(name, 0o644); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// newLogger builds the production zap logger used by both modes.
func newLogger() (*zap.Logger, error) {
	cfg := zap.NewProductionConfig()
	cfg.EncoderConfig.EncodeTime = zapcore.TimeEncoderOfLayout("2006-01-02 15:04:05.000000")
	return cfg.Build()
}

// newScryfallClient creates the shared Scryfall client.
func newScryfallClient(cacheDir string, logger *zap.SugaredLogger) (*scryfall.Client, error) {
	buildInfo, biOK := debug.ReadBuildInfo()
	return scryfall.New(scryfall.Config{
		UserAgent: userAgentFor(buildInfo, biOK),
		CacheDir:  cacheDir,
	}, logger)
}

// run executes the CLI and returns the exit code, so deferred cleanup
// (logger sync) runs before the process exits.
func run() int {
	logger, _ := newLogger()
	defer logger.Sync()
	sugar := logger.Sugar()

	output := flag.String("output", "", "Path to the output directory for cards")
	input := flag.String("input", "", "Path to the artwork directory")
	cardsFilter := flag.String("cards-filter", "", "Card filter (optional, comma separated)")
	workers := flag.Int("workers", runtime.NumCPU(), "Number of parallel renderers")
	skipExisting := flag.Bool("skip-existing", false, "Skip existing cards in the output directory")
	cardback := flag.String("cardback", "", "Path to the common cardback image used for all slots without their own back (optional)")
	darkText := flag.Bool("dark-text-on-white", false, "Draw black text instead of white on white and colorless (non-artifact) cards")
	modernTap := flag.Bool("modern-tap", false, "Use the modern tap symbol instead of the old-style one")
	artistLine := flag.Bool("artist-line", false, "Draw the 'Illus. <artist>' line")
	bottomText := flag.String("bottom-text", render.DefaultBottomLine, "Text of the second bottom line; an explicitly empty or whitespace-only value omits it")
	scryfallCache := flag.String("scryfall-cache", "", "Scryfall cache directory (default: <user cache dir>/cardconjurer-automation/scryfall)")
	flag.Parse()

	bottomSet := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "bottom-text" {
			bottomSet = true
		}
	})
	bottomLine, noBottomLine := bottomLineSettings(*bottomText, bottomSet)

	// Validate before anything is created.
	if err := validateWorkers(*workers); err != nil {
		sugar.Errorw("Invalid --workers", "error", err)
		return report.ExitFailure
	}
	cardbackPath, err := resolveCardback(*cardback)
	if err != nil {
		sugar.Errorw("Invalid --cardback", "error", err)
		return report.ExitFailure
	}
	if cardbackPath == "" {
		sugar.Warn("No --cardback given: the XML order has no common cardback, MPC Autofill leaves such back slots empty")
	}

	if flag.NArg() < 1 {
		sugar.Error("Error: Path to a decklist (4-column CSV or list of card names) must be provided as an argument.")
		sugar.Info("Usage: ./program [flags] <decklist.csv|decklist.txt>")
		flag.Usage()
		return 1
	}
	csvFile := flag.Arg(0)

	csvBase := strings.TrimSuffix(filepath.Base(csvFile), filepath.Ext(csvFile))
	projectName := common.SanitizeProjectName(csvBase)
	if common.IsFallbackProjectName(csvBase) {
		sugar.Warnw("Decklist file name has no usable letters or digits, using fallback project name", "file", csvBase, "project", projectName)
	}

	if *input == "" && csvFile != "" {
		*input = filepath.Join(filepath.Dir(csvFile), "artworks")
	}

	if *output == "" && csvFile != "" {
		*output = filepath.Join(filepath.Dir(csvFile), "cards")
	}

	if err := os.MkdirAll(*input, 0755); err != nil {
		sugar.Errorw("Could not create artwork folder", "error", err)
		return report.ExitFailure
	}
	if err := os.MkdirAll(*output, 0755); err != nil {
		sugar.Errorw("Could not create cards folder", "error", err)
		return report.ExitFailure
	}

	dp, err := decklist_parser.New(csvFile)
	if err != nil {
		sugar.Errorw("Could not open decklist", "error", err)
		return report.ExitFailure
	}

	decklist, format, err := dp.ParseWithFormat()
	if err != nil {
		sugar.Errorw("Could not parse decklist", "error", err)
		return report.ExitFailure
	}
	if format == decklist_parser.FormatNames && len(decklist) == 0 {
		sugar.Errorw("Could not parse decklist", "error", "the name list has no card rows")
		return report.ExitFailure
	}

	sugar.Infof("card filter: %s", *cardsFilter)
	cardList := runner.FilterCards(decklist, *cardsFilter)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sfClient, err := newScryfallClient(*scryfallCache, sugar)
	if err != nil {
		sugar.Errorw("Could not create Scryfall client", "error", err)
		return report.ExitFailure
	}

	var renderOpts []render.Option
	if *darkText {
		renderOpts = append(renderOpts, render.WithDarkTextOnWhite())
	}
	if *modernTap {
		renderOpts = append(renderOpts, render.WithModernTapSymbol())
	}
	renderOpts = append(renderOpts, cliArtistLineOptions(*artistLine)...)

	// First signal: graceful stop (before rendering starts it ends the lookup).
	// Second signal: cancel the context (hard). Third signal: default Go
	// behavior (signal.Stop was called) kills the process.
	var interrupted atomic.Bool
	var rnPtr atomic.Pointer[runner.Runner]
	lookupStop := make(chan struct{})
	var stopOnce sync.Once
	stopAll := func() {
		stopOnce.Do(func() { close(lookupStop) })
		if r := rnPtr.Load(); r != nil {
			r.Stop()
		}
	}
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	sigDone := make(chan struct{})
	defer close(sigDone)
	go watchSignals(sigCh, sigDone, sugar, stopAll, cancel, func() { signal.Stop(sigCh) }, &interrupted)

	var lookupFailed []report.Result
	if format == decklist_parser.FormatNames {
		sugar.Infow("Name list: looking up the oldest paper printing on Scryfall", "rows", len(decklist))
		cardList, lookupFailed, err = resolveNameList(ctx, sfClient, sugar, csvFile, decklist, cardList, lookupStop)
		if err != nil {
			if errors.Is(err, resolver.ErrStopped) || errors.Is(err, context.Canceled) {
				sugar.Warnw("Interrupted during the printing lookup: nothing rendered, no XML order written", "error", err)
				return report.ExitInterrupted
			}
			sugar.Errorw("Could not resolve the name list", "error", err)
			return report.ExitFailure
		}
	}

	if format == decklist_parser.FormatCSV {
		cardList, err = unstampCSVCards(ctx, sfClient, sugar, cardList, lookupStop)
		if err != nil {
			sugar.Warnw("Interrupted during the stamp check: nothing rendered, no XML order written", "error", err)
			return report.ExitInterrupted
		}
	}

	rn, err := runner.New(runner.Config{
		Pipeline: pipeline.Config{
			Workers:       *workers,
			ArtworkFolder: *input,
			OutputFolder:  *output,
			ProjectName:   projectName,
			SkipExisting:  *skipExisting,
			RenderOptions: renderOpts,
			BottomLine:    bottomLine,
			NoBottomLine:  noBottomLine,
			Scryfall:      sfClient,
		},
		ProjectPath: filepath.Dir(csvFile),
		CardBack:    cardbackPath,
	}, sugar, cardList)
	if err != nil {
		sugar.Errorw("Could not create the render pipeline", "error", err)
		return report.ExitFailure
	}
	rnPtr.Store(rn)
	select {
	case <-lookupStop:
		rn.Stop() // the stop arrived between the lookup and the runner
	default:
	}

	outcome := rn.Run(ctx)
	outcome.Results = append(outcome.Results, lookupFailed...)
	outcome.Summary = report.Summarize(outcome.Results)

	summary := outcome.Summary
	if outcome.XMLErr != nil {
		sugar.Errorw("Could not write XML order", "error", outcome.XMLErr)
	}
	fmt.Println(summary.Format())
	switch {
	case outcome.XMLErr != nil:
		fmt.Println("XML order: NOT written (error, see log)")
	case outcome.XMLWritten:
		fmt.Printf("XML order: %s (%d cards)\n", outcome.XMLPath, summary.Available())
	default:
		fmt.Println("XML order: not written (no cards available)")
	}

	return report.ExitCode(summary, interrupted.Load(), outcome.XMLErr)
}

// serveOptions are the flags of the serve subcommand.
type serveOptions struct {
	addr          string
	projectsDir   string
	frontendDir   string
	scryfallCache string
}

// parseServeFlags parses the arguments after "serve".
func parseServeFlags(args []string) (serveOptions, error) {
	var o serveOptions
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.StringVar(&o.addr, "addr", "127.0.0.1:8080", "Listen address (local only, there is no authentication)")
	fs.StringVar(&o.projectsDir, "projects-dir", "projects", "Folder with one sub folder per project")
	fs.StringVar(&o.frontendDir, "frontend-dir", "frontend/dist/frontend/browser", "Built web UI to serve")
	fs.StringVar(&o.scryfallCache, "scryfall-cache", "", "Scryfall cache directory (default: <user cache dir>/cardconjurer-automation/scryfall)")
	if err := fs.Parse(args); err != nil {
		return serveOptions{}, err
	}
	if fs.NArg() > 0 {
		return serveOptions{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	return o, nil
}

// runServe runs the HTTP server until SIGINT or SIGTERM and returns the exit code.
func runServe(args []string) int {
	opts, err := parseServeFlags(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return report.ExitOK
		}
		fmt.Fprintln(os.Stderr, "serve:", err)
		return 2
	}

	logger, _ := newLogger()
	defer logger.Sync()
	sugar := logger.Sugar()

	projectsDir, err := filepath.Abs(opts.projectsDir)
	if err != nil {
		sugar.Errorw("Invalid --projects-dir", "error", err)
		return report.ExitFailure
	}
	sugar.Infow("Projects directory", "dir", projectsDir)

	sfClient, err := newScryfallClient(opts.scryfallCache, sugar)
	if err != nil {
		sugar.Errorw("Could not create Scryfall client", "error", err)
		return report.ExitFailure
	}
	apiServer, err := api.New(api.Config{
		ProjectsDir: projectsDir,
		FrontendDir: opts.frontendDir,
		Scryfall:    sfClient,
	}, sugar)
	if err != nil {
		sugar.Errorw("Could not create the API", "error", err)
		return report.ExitFailure
	}

	ln, err := net.Listen("tcp", opts.addr)
	if err != nil {
		sugar.Errorw("Could not listen", "addr", opts.addr, "error", err)
		return report.ExitFailure
	}
	// No ReadTimeout: net/http keeps the read deadline active while the handler
	// runs and would cut long SSE streams. MaxBytesReader bounds request bodies.
	// No WriteTimeout either, for the same reason.
	srv := &http.Server{
		Handler:           apiServer.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	sigCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	sugar.Infow("Serving", "addr", ln.Addr().String())

	select {
	case err := <-serveErr:
		sugar.Errorw("HTTP server stopped", "error", err)
		return report.ExitFailure
	case <-sigCtx.Done():
	}
	stopSignals() // a second signal kills the process

	sugar.Info("Shutting down: cancelling the running job")
	jobCtx, cancelJob := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelJob()
	if err := apiServer.Shutdown(jobCtx); err != nil {
		sugar.Warnw("Running job did not finish in time", "error", err)
	}
	httpCtx, cancelHTTP := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelHTTP()
	if err := srv.Shutdown(httpCtx); err != nil {
		sugar.Warnw("HTTP shutdown incomplete, closing connections", "error", err)
		if cerr := srv.Close(); cerr != nil {
			sugar.Warnw("Closing the HTTP server failed", "error", cerr)
		}
	}
	return report.ExitOK
}

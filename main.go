package main

import (
	"cardconjurer-automation/pkg/api"
	"cardconjurer-automation/pkg/cardconjurer"
	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/mpc"
	"cardconjurer-automation/pkg/report"
	"context"
	"flag"
	"fmt"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
)

func main() {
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

const defaultBaseURL = "https://cardconjurer.app/"

// resolveBaseURL validates the --base-url flag: after trimming whitespace it
// must be an absolute http or https URL with a host.
func resolveBaseURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("base url %q: %w", raw, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("base url %q must start with http:// or https://", raw)
	}
	if u.Hostname() == "" {
		return "", fmt.Errorf("base url %q has no host", raw)
	}
	return s, nil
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

// run executes the CLI and returns the exit code, so deferred cleanup
// (logger sync) runs before the process exits.
func run() int {
	cfg := zap.NewProductionConfig()
	cfg.EncoderConfig.EncodeTime = zapcore.TimeEncoderOfLayout("2006-01-02 15:04:05.000000")

	logger, _ := cfg.Build()
	defer logger.Sync()
	sugar := logger.Sugar()

	baseUrl := flag.String("base-url", defaultBaseURL, "CardConjurer base URL (absolute http or https URL)")
	headless := flag.Bool("headless", false, "Run Chrome without a visible window (default: visible window)")
	output := flag.String("output", "", "Path to the output directory for cards")
	input := flag.String("input", "", "Path to the artwork directory")
	cardsFilter := flag.String("cards-filter", "", "Card filter (optional, comma separated)")
	workers := flag.Int("workers", 2, "Number of workers")
	skipExisting := flag.Bool("skip-existing", false, "Skip existing cards in the output directory")
	cardback := flag.String("cardback", "", "Path to the common cardback image used for all slots without their own back (optional)")
	flag.Parse()

	// Validate before anything is created or any browser opens.
	cardbackPath, err := resolveCardback(*cardback)
	if err != nil {
		sugar.Errorw("Invalid --cardback", "error", err)
		return report.ExitFailure
	}
	baseURLValue, err := resolveBaseURL(*baseUrl)
	if err != nil {
		sugar.Errorw("Invalid --base-url", "error", err)
		return report.ExitFailure
	}
	if cardbackPath == "" {
		sugar.Warn("No --cardback given: the XML order has no common cardback, MPC Autofill leaves such back slots empty")
	}

	if flag.NArg() < 1 {
		sugar.Error("Error: Path to CSV file must be provided as an argument.")
		sugar.Info("Usage: ./program [flags] <csv-file>")
		flag.Usage()
		return 1
	}
	csvFile := flag.Arg(0)

	projectName := strings.TrimSuffix(filepath.Base(csvFile), filepath.Ext(csvFile))
	projectName = strings.ToLower(projectName)
	projectName = strings.ReplaceAll(projectName, " ", "_")
	var sanitized strings.Builder
	for _, r := range projectName {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' {
			sanitized.WriteRune(r)
		}
	}
	projectName = sanitized.String()

	if *input == "" && csvFile != "" {
		*input = filepath.Join(filepath.Dir(csvFile), "artworks")
	}

	if *output == "" && csvFile != "" {
		*output = filepath.Join(filepath.Dir(csvFile), "cards")
	}

	//serve(sugar)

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

	decklist, err := dp.Parse()
	if err != nil {
		sugar.Errorw("Could not parse decklist", "error", err)
		return report.ExitFailure
	}

	sugar.Infof("card filter: %s", *cardsFilter)

	var cardList []common.CardInfo
	var filterSet map[string]struct{}
	if *cardsFilter != "" {
		filterSet = make(map[string]struct{})
		for _, name := range strings.Split(*cardsFilter, ",") {
			filterSet[strings.TrimSpace(name)] = struct{}{}
		}
	}
	for _, card := range decklist {
		if filterSet != nil {
			if _, ok := filterSet[card.GetNameFront()]; !ok {
				continue
			}
		}
		cardList = append(cardList, card)
	}

	wg := &sync.WaitGroup{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ccCfg := &cardconjurer.Config{
		Workers:            *workers,
		BaseUrl:            baseURLValue,
		Headless:           *headless,
		InputArtworkFolder: *input,
		OutputCardsFolder:  *output,
		ProjectName:        projectName,
		SkipExistingCards:  *skipExisting,
	}

	cc, err := cardconjurer.New(ccCfg, sugar, cardList)
	if err != nil {
		sugar.Errorw("Could not create CardConjurer", "error", err)
		return report.ExitFailure
	}

	// First signal: graceful stop. Second signal: cancel the context (hard).
	// Third signal: default Go behavior (signal.Stop was called) kills the process.
	var interrupted atomic.Bool
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	sigDone := make(chan struct{})
	defer close(sigDone)
	go watchSignals(sigCh, sigDone, sugar, cc.Stop, cancel, func() { signal.Stop(sigCh) }, &interrupted)

	mpcCfg := &mpc.Config{
		ProjectPath: filepath.Dir(csvFile),
		ProjectName: projectName,
		CardsFolder: *output,
		CardBack:    cardbackPath,
		Cards:       cardList,
	}
	orderWriter := mpc.New(mpcCfg, sugar)

	// Tee: collect every result for the summary and forward it to the XML writer.
	// The output channel holds one slot per card, so neither side can block the other.
	toMPC := make(chan report.Result, len(cardList))
	var results []report.Result
	var xmlWritten bool
	var xmlErr error

	wg.Add(3)
	go func() {
		defer wg.Done()
		cc.Run(ctx)
	}()
	go func() {
		defer wg.Done()
		defer close(toMPC)
		for r := range cc.GetOutputChan() {
			results = append(results, r)
			toMPC <- r
		}
	}()
	go func() {
		defer wg.Done()
		xmlWritten, xmlErr = orderWriter.Run(toMPC)
	}()

	wg.Wait()

	summary := report.Summarize(results)
	if xmlErr != nil {
		sugar.Errorw("Could not write XML order", "error", xmlErr)
	}
	fmt.Println(summary.Format())
	switch {
	case xmlErr != nil:
		fmt.Println("XML order: NOT written (error, see log)")
	case xmlWritten:
		fmt.Printf("XML order: %s (%d cards)\n", orderWriter.XMLPath(), summary.Available())
	default:
		fmt.Println("XML order: not written (no cards available)")
	}

	return report.ExitCode(summary, interrupted.Load(), xmlErr)
}

func serve(logger *zap.SugaredLogger) {
	ccApi := api.New(logger, nil)

	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(cors.AllowAll().Handler)
	r.Get("/api/hello", ccApi.HelloHandler)

	r.Handle("/*", http.FileServer(http.Dir("frontend/dist/frontend/browser/")))
	err := http.ListenAndServe(":8080", r)
	if err != nil {
		panic(err)
	}
}

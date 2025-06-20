package main

import (
	"cardconjurer-automation/pkg/api"
	"cardconjurer-automation/pkg/cardconjurer"
	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/mpc"
	"context"
	"flag"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

func main() {
	cfg := zap.NewProductionConfig()
	cfg.EncoderConfig.EncodeTime = zapcore.TimeEncoderOfLayout("2006-01-02 15:04:05.000000")

	logger, _ := cfg.Build()
	defer logger.Sync()
	sugar := logger.Sugar()

	baseUrl := flag.String("base-url", "", "base url")
	output := flag.String("output", "", "Path to the output directory for cards")
	input := flag.String("input", "", "Path to the artwork directory")
	cardsFilter := flag.String("cards-filter", "", "Card filter (optional, comma separated)")
	workers := flag.Int("workers", 2, "Number of workers")
	skipExisting := flag.Bool("skip-existing", false, "Skip existing cards in the output directory")
	flag.Parse()

	if flag.NArg() < 1 {
		sugar.Error("Error: Path to CSV file must be provided as an argument.")
		sugar.Info("Usage: ./program [flags] <csv-file>")
		flag.Usage()
		os.Exit(1)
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
		sugar.Fatalf("Could not create artwork folder: %v", err)
	}
	if err := os.MkdirAll(*output, 0755); err != nil {
		sugar.Fatalf("Could not create cards folder: %v", err)
	}

	dp, err := decklist_parser.New(csvFile)
	if err != nil {
		sugar.Fatal(err)
	}

	decklist, err := dp.Parse()
	if err != nil {
		sugar.Fatal(err)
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
	ctx := context.Background()

	ccCfg := &cardconjurer.Config{
		Workers:            *workers,
		BaseUrl:            *baseUrl,
		InputArtworkFolder: *input,
		OutputCardsFolder:  *output,
		ProjectName:        projectName,
		SkipExistingCards:  *skipExisting,
	}

	cc, err := cardconjurer.New(ccCfg, sugar, cardList)
	if err != nil {
		sugar.Fatal(err)
	}

	wg.Add(2)
	go func() {
		defer wg.Done()
		cc.Run(ctx)
	}()

	mpcCfg := &mpc.Config{
		ProjectPath: filepath.Dir(csvFile),
		ProjectName: projectName,
	}

	mpc := mpc.New(mpcCfg, sugar)

	go func() {
		defer wg.Done()
		mpc.Run(cc.GetOutputChan(), ctx)
	}()

	wg.Wait()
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

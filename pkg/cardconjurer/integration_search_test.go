//go:build integration

package cardconjurer

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.uber.org/zap/zaptest"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/report"
)

// Regression for backlog #26 and #24: a common name with an old printing
// (Island, LEA #288) and a The List printing (PLST #SNC-51) must render.
func TestIntegrationNarrowedSearch(t *testing.T) {
	baseURL := os.Getenv("CC_BASE_URL")
	if baseURL == "" {
		t.Skip("CC_BASE_URL is not set")
	}
	outDir := t.TempDir()
	cfg := &Config{Workers: 2, BaseUrl: baseURL, InputArtworkFolder: t.TempDir(), OutputCardsFolder: outDir, ProjectName: "it"}
	cards := []common.CardInfo{
		&decklist_parser.Card{Count: 1, Name: "Island", NameFront: "Island", Set: "lea", CollectorNumber: "288"},
		&decklist_parser.Card{Count: 1, Name: "An Offer You Can't Refuse", NameFront: "An Offer You Can't Refuse", Set: "plst", CollectorNumber: "SNC-51"},
	}
	cc, err := New(cfg, zaptest.NewLogger(t).Sugar(), cards)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); cc.Run(ctx) }()
	var got []Result
	for r := range cc.GetOutputChan() {
		got = append(got, r)
	}
	<-done
	if len(got) != len(cards) {
		t.Fatalf("got %d results, want %d", len(got), len(cards))
	}
	for _, r := range got {
		if r.Status != report.StatusRendered || r.Err != nil {
			t.Errorf("status %s, err %v", r.Status, r.Err)
		}
	}
	pngs, err := filepath.Glob(filepath.Join(outDir, "*.png"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(pngs) != 2 {
		t.Fatalf("got %d PNGs %v, want 2", len(pngs), pngs)
	}
	sig := []byte("\x89PNG\r\n\x1a\n")
	for _, p := range pngs {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("read %s: %v", p, err)
			continue
		}
		if !bytes.HasPrefix(b, sig) {
			t.Errorf("%s is not a valid PNG", p)
		}
	}
}

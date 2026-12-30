//go:build integration

package cardconjurer

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.uber.org/zap/zaptest"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/report"
)

// Regression for backlog #4: an unknown printing must fail, not render the default.
func TestIntegrationUnknownPrintingFails(t *testing.T) {
	baseURL := os.Getenv("CC_BASE_URL")
	if baseURL == "" {
		t.Skip("CC_BASE_URL is not set")
	}
	outDir := t.TempDir()
	cfg := &Config{Workers: 1, BaseUrl: baseURL, InputArtworkFolder: t.TempDir(), OutputCardsFolder: outDir, ProjectName: "it"}
	cards := []common.CardInfo{
		&decklist_parser.Card{Count: 1, Name: "Sol Ring", NameFront: "Sol Ring", Set: "c21", CollectorNumber: "99999"},
	}
	cc, err := New(cfg, zaptest.NewLogger(t).Sugar(), cards)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); cc.Run(ctx) }()
	var got []Result
	for r := range cc.GetOutputChan() {
		got = append(got, r)
	}
	<-done
	if len(got) != 1 {
		t.Fatalf("got %d results, want 1", len(got))
	}
	r := got[0]
	if r.Status != report.StatusFailed {
		t.Errorf("status %s, want failed", r.Status)
	}
	if !errors.Is(r.Err, ErrPrintingNotFound) {
		t.Errorf("err %v, want ErrPrintingNotFound", r.Err)
	}
	if pngs, _ := filepath.Glob(filepath.Join(outDir, "*.png")); len(pngs) > 0 {
		t.Errorf("unexpected output: %v", pngs)
	}
}

// assertDistinctPrintings is used by the parallel test: different printings must
// not render byte-identical PNGs.
func assertDistinctPrintings(t *testing.T, dir string, a, b string) {
	t.Helper()
	da, errA := os.ReadFile(filepath.Join(dir, a))
	db, errB := os.ReadFile(filepath.Join(dir, b))
	if errA != nil || errB != nil {
		return // already reported by the caller
	}
	if bytes.Equal(da, db) {
		t.Errorf("%s and %s are byte-identical: requested printing was not applied", a, b)
	}
}

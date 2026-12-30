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

func TestIntegrationHeadless(t *testing.T) {
	baseURL := os.Getenv("CC_BASE_URL")
	if baseURL == "" {
		t.Skip("CC_BASE_URL is not set")
	}

	outDir := t.TempDir()
	artDir := t.TempDir()

	cfg := &Config{
		Workers:            1,
		BaseUrl:            baseURL,
		InputArtworkFolder: artDir,
		OutputCardsFolder:  outDir,
		ProjectName:        "it",
		Headless:           true,
	}
	cards := []common.CardInfo{
		&decklist_parser.Card{Count: 1, Name: "Sol Ring", NameFront: "Sol Ring", Set: "c21", CollectorNumber: "263"},
	}

	cc, err := New(cfg, zaptest.NewLogger(t).Sugar(), cards)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	done := make(chan struct{})
	go func() {
		defer close(done)
		cc.Run(ctx)
	}()

	var got []Result
	out := cc.GetOutputChan()
loop:
	for {
		select {
		case c, ok := <-out:
			if !ok {
				break loop
			}
			got = append(got, c)
		case <-ctx.Done():
			break loop
		}
	}
	<-done

	if len(got) != 1 {
		t.Fatalf("output channel returned %d results, want 1", len(got))
	}
	if got[0].Status != report.StatusRendered {
		t.Errorf("status %s (err %v), want rendered", got[0].Status, got[0].Err)
	}

	name := "it_sol_ring_c21_263.png"
	data, err := os.ReadFile(filepath.Join(outDir, name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	if !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		t.Errorf("%s: missing PNG signature", name)
	}
	if len(data) <= 50*1024 {
		t.Errorf("%s: too small (%d bytes)", name, len(data))
	}
}

//go:build integration

package cardconjurer

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.uber.org/zap/zaptest"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/report"
)

// Exercises the artwork upload wait (replaceArtwork + canvas stability) with one live card.
func TestIntegrationArtworkUpload(t *testing.T) {
	baseURL := os.Getenv("CC_BASE_URL")
	if baseURL == "" {
		t.Skip("CC_BASE_URL is not set")
	}
	artDir := t.TempDir()
	outDir := t.TempDir()

	img := image.NewRGBA(image.Rect(0, 0, 600, 450))
	for y := 0; y < 450; y++ {
		for x := 0; x < 600; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 255 / 600), G: uint8(y * 255 / 450), B: 180, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode art: %v", err)
	}
	if err := os.WriteFile(filepath.Join(artDir, "Sol Ring.png"), buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write art: %v", err)
	}

	cfg := &Config{Workers: 1, BaseUrl: baseURL, InputArtworkFolder: artDir, OutputCardsFolder: outDir, ProjectName: "it"}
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
	go func() { defer close(done); cc.Run(ctx) }()
	var got []Result
	for r := range cc.GetOutputChan() {
		got = append(got, r)
	}
	<-done

	if len(got) != 1 {
		t.Fatalf("got %d results, want 1", len(got))
	}
	if got[0].Status != report.StatusRendered {
		t.Fatalf("status %s (err %v), want rendered", got[0].Status, got[0].Err)
	}
	data, err := os.ReadFile(filepath.Join(outDir, "it_sol_ring_c21_263.png"))
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		t.Errorf("output is not a valid PNG: %v", err)
	}
}

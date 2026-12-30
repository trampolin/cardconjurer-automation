//go:build integration

package cardconjurer

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap/zaptest"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/report"
)

func listEntries(t *testing.T, dir, prefix string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Logf("read dir %s: %v", dir, err)
		return out
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) {
			out[e.Name()] = true
		}
	}
	return out
}

func TestIntegrationParallelDownloads(t *testing.T) {
	baseURL := os.Getenv("CC_BASE_URL")
	if baseURL == "" {
		t.Skip("CC_BASE_URL is not set")
	}

	outDir := t.TempDir()
	artDir := t.TempDir()

	cfg := &Config{
		Workers:            2,
		BaseUrl:            baseURL,
		InputArtworkFolder: artDir,
		OutputCardsFolder:  outDir,
		ProjectName:        "it",
	}
	cards := []common.CardInfo{
		&decklist_parser.Card{Count: 1, Name: "Sol Ring", NameFront: "Sol Ring", Set: "c21", CollectorNumber: "263"},
		// Printings are chosen for different illustrations: c21/263 (and cmr/472) share
		// illustration_id 146aaae4-93f4-409a-be32-010e86d137da and would render
		// identically; ltc/284 uses e49e23ac-910e-4d16-b3af-fb2bba6e99f0.
		&decklist_parser.Card{Count: 1, Name: "Sol Ring", NameFront: "Sol Ring", Set: "ltc", CollectorNumber: "284"},
	}

	logger := zaptest.NewLogger(t).Sugar()
	cc, err := New(cfg, logger, cards)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	tmpBefore := listEntries(t, os.TempDir(), "cardconjurer-worker")
	var dlBefore map[string]bool
	home, homeErr := os.UserHomeDir()
	dlDir := filepath.Join(home, "Downloads")
	if homeErr == nil {
		dlBefore = listEntries(t, dlDir, "Sol Ring")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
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

	if len(got) != 2 {
		t.Errorf("output channel returned %d results, want 2", len(got))
	}
	for _, r := range got {
		if r.Status != report.StatusRendered {
			t.Errorf("%s: status %s (err %v), want rendered", r.Card.GetFullName(), r.Status, r.Err)
		}
	}

	for _, name := range []string{"it_sol_ring_c21_263.png", "it_sol_ring_ltc_284.png"} {
		data, err := os.ReadFile(filepath.Join(outDir, name))
		if err != nil {
			t.Errorf("read %s: %v", name, err)
			continue
		}
		if !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
			t.Errorf("%s: missing PNG signature", name)
		}
		if len(data) <= 50*1024 {
			t.Errorf("%s: too small (%d bytes)", name, len(data))
		}
	}

	assertDistinctPrintings(t, outDir, "it_sol_ring_c21_263.png", "it_sol_ring_ltc_284.png")

	if partial, _ := filepath.Glob(filepath.Join(outDir, "*.partial-*")); len(partial) > 0 {
		t.Errorf("partial files remain: %v", partial)
	}

	for name := range listEntries(t, os.TempDir(), "cardconjurer-worker") {
		if !tmpBefore[name] {
			t.Errorf("worker temp dir not cleaned up: %s", name)
		}
	}

	if homeErr == nil {
		for name := range listEntries(t, dlDir, "Sol Ring") {
			if !dlBefore[name] {
				t.Logf("WARNING: new file in ~/Downloads during run: %s", name)
			}
		}
	}
}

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

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

func isPNG(t *testing.T, path string) bool {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Errorf("read %s: %v", path, err)
		return false
	}
	if !bytes.HasPrefix(data, pngMagic) {
		t.Errorf("%s is not a PNG", path)
		return false
	}
	return true
}

// A physically double-faced card renders two PNGs; a split card renders only
// the front.
func TestIntegrationDoubleFacedAndSplit(t *testing.T) {
	baseURL := os.Getenv("CC_BASE_URL")
	if baseURL == "" {
		t.Skip("CC_BASE_URL is not set")
	}
	outDir := t.TempDir()
	cfg := &Config{Workers: 1, BaseUrl: baseURL, InputArtworkFolder: t.TempDir(), OutputCardsFolder: outDir, ProjectName: "it"}
	delver := &decklist_parser.Card{Count: 1, Name: "Delver of Secrets // Insectile Aberration",
		NameFront: "Delver of Secrets", NameBack: "Insectile Aberration", Set: "isd", CollectorNumber: "51"}
	fire := &decklist_parser.Card{Count: 1, Name: "Fire // Ice",
		NameFront: "Fire", NameBack: "Ice", Set: "apc", CollectorNumber: "128"}
	cards := []common.CardInfo{delver, fire}

	cc, err := New(cfg, zaptest.NewLogger(t).Sugar(), cards)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); cc.Run(ctx) }()
	got := map[string]Result{}
	for r := range cc.GetOutputChan() {
		got[r.Card.GetNameFront()] = r
	}
	<-done

	for name, r := range got {
		t.Logf("result %s: status=%v hasBack=%v err=%v", name, r.Status, r.HasBack, r.Err)
	}
	if entries, err := os.ReadDir(outDir); err == nil {
		for _, e := range entries {
			if info, err := e.Info(); err == nil {
				t.Logf("output file %s: %d bytes", e.Name(), info.Size())
			}
		}
	}

	rd, ok := got["Delver of Secrets"]
	if !ok || rd.Status != report.StatusRendered || rd.Err != nil || !rd.HasBack {
		t.Fatalf("delver result: %+v", rd)
	}
	front := filepath.Join(outDir, common.CardFileName("it", delver))
	back := filepath.Join(outDir, common.CardFileNameBack("it", delver))
	if front == back {
		t.Fatal("front and back paths are equal")
	}
	if isPNG(t, front) && isPNG(t, back) {
		a, _ := os.ReadFile(front)
		b, _ := os.ReadFile(back)
		if bytes.Equal(a, b) {
			t.Error("front and back PNG are byte-identical: the back face was not imported")
		}
	}

	rf, ok := got["Fire"]
	if !ok || rf.Status != report.StatusRendered || rf.Err != nil || rf.HasBack {
		t.Fatalf("fire result: %+v", rf)
	}
	isPNG(t, filepath.Join(outDir, common.CardFileName("it", fire)))
	if _, err := os.Stat(filepath.Join(outDir, common.CardFileNameBack("it", fire))); !os.IsNotExist(err) {
		t.Errorf("split card must not have a back file, stat err = %v", err)
	}
	if pngs, _ := filepath.Glob(filepath.Join(outDir, "*.png")); len(pngs) != 3 {
		t.Errorf("expected exactly 3 PNGs, got %v", pngs)
	}
}

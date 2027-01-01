package pipeline

import (
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"cardconjurer-automation/pkg/report"
	"cardconjurer-automation/pkg/scryfall"
)

// Skip-existing rows go through the (cached, batched) lookup so the layout decides.
// When the lookup finds nothing, an existing front still counts as done.
func TestAllSkippedLookupFailureTrustsDisk(t *testing.T) {
	cards := []tcard{elves, angel}
	e := newEnv(t, cards, func(c *Config) { c.SkipExisting = true })
	for _, c := range cards {
		touch(t, e.front(c))
		e.src.failed[scryfall.Identifier{Set: c.set, CollectorNumber: c.cn}.Key()] = errors.New("HTTP 500")
	}
	res := e.run(t, context.Background(), 2)
	for _, c := range cards {
		status(t, res, c.front, report.StatusSkipped)
	}
	if len(e.src.lookups) != 1 || len(e.rf.cards) != 0 {
		t.Errorf("lookups=%d renders=%d, want one lookup and no renders", len(e.src.lookups), len(e.rf.cards))
	}
}

func TestSkippedMixedWithRenderedOneLookup(t *testing.T) {
	cards := []tcard{elves, angel}
	e := newEnv(t, cards, func(c *Config) { c.SkipExisting = true })
	for _, c := range cards {
		e.src.add(c, "normal")
	}
	touch(t, e.front(elves))
	res := e.run(t, context.Background(), 2)
	status(t, res, elves.front, report.StatusSkipped)
	status(t, res, angel.front, report.StatusRendered)
	if len(e.src.lookups) != 1 || len(e.src.lookups[0]) != 2 {
		t.Errorf("lookups = %v, want one lookup of both identifiers", e.src.lookups)
	}
}

func TestDuplicateRowsSamePrinting(t *testing.T) {
	// Identical rows share a file; the channel still carries one result per
	// row and the lookup is deduplicated.
	cards := []tcard{elves, elves}
	e := newEnv(t, cards, func(c *Config) { c.Workers = 1 })
	e.src.add(elves, "normal")
	e.p.Run(context.Background())
	n := 0
	for r := range e.p.GetOutputChan() {
		n++
		if r.Status != report.StatusRendered {
			t.Errorf("status %s err %v", r.Status, r.Err)
		}
	}
	if n != 2 {
		t.Fatalf("results = %d, want 2", n)
	}
	if len(e.src.lookups) != 1 || len(e.src.lookups[0]) != 1 {
		t.Errorf("lookups = %v", e.src.lookups)
	}
	if left := leftovers(t, e.outDir); len(left) != 1 {
		t.Errorf("output dir = %v, want only the card PNG", left)
	}
}

func TestStopAfterLookupBeforeDispatch(t *testing.T) {
	cards := []tcard{elves, angel}
	e := newEnv(t, cards, nil)
	e.src.lookupFn = func(ctx context.Context, ids []scryfall.Identifier) (scryfall.LookupResult, error) {
		res := scryfall.LookupResult{Cards: map[scryfall.Identifier]scryfall.Card{}, Failed: map[scryfall.Identifier]error{}}
		for _, id := range ids {
			res.Cards[id.Key()] = sfCard(elves, "normal")
		}
		e.p.Stop() // stop lands right as the lookup completes successfully
		return res, nil
	}
	res := e.run(t, context.Background(), 2)
	for _, c := range cards {
		status(t, res, c.front, report.StatusNotProcessed)
	}
	if len(e.rf.cards) != 0 {
		t.Error("card started after Stop")
	}
}

func TestStopAfterLookupKeepsDefiniteFailures(t *testing.T) {
	missing := tcard{front: "Missing", set: "7ed", cn: "999"}
	cards := []tcard{elves, missing}
	e := newEnv(t, cards, nil)
	e.src.add(elves, "normal")
	e.src.lookupFn = func(ctx context.Context, ids []scryfall.Identifier) (scryfall.LookupResult, error) {
		res := scryfall.LookupResult{
			Cards:    map[scryfall.Identifier]scryfall.Card{ids[0].Key(): sfCard(elves, "normal")},
			NotFound: []scryfall.Identifier{ids[1].Key()},
			Failed:   map[scryfall.Identifier]error{},
		}
		e.p.Stop() // arrives after the lookup succeeded
		return res, nil
	}
	res := e.run(t, context.Background(), 2)
	r := status(t, res, elves.front, report.StatusNotProcessed)
	if r.Err != nil {
		t.Errorf("graceful stop: err = %v, want nil", r.Err)
	}
	r = status(t, res, missing.front, report.StatusFailed)
	if !errors.Is(r.Err, scryfall.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", r.Err)
	}
}

func TestCancelDuringLookupSetsErr(t *testing.T) {
	cards := []tcard{elves, angel}
	e := newEnv(t, cards, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.src.lookupFn = func(lctx context.Context, _ []scryfall.Identifier) (scryfall.LookupResult, error) {
		cancel()
		<-lctx.Done()
		return scryfall.LookupResult{}, lctx.Err()
	}
	res := e.run(t, ctx, 2)
	for _, c := range cards {
		r := status(t, res, c.front, report.StatusNotProcessed)
		if !errors.Is(r.Err, context.Canceled) {
			t.Errorf("%s: err = %v, want context.Canceled", c.front, r.Err)
		}
	}
}

func TestCancelBeforeDispatchSetsErr(t *testing.T) {
	cards := []tcard{elves, angel}
	e := newEnv(t, cards, nil)
	for _, c := range cards {
		e.src.add(c, "normal")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.src.lookupFn = func(_ context.Context, ids []scryfall.Identifier) (scryfall.LookupResult, error) {
		res := scryfall.LookupResult{Cards: map[scryfall.Identifier]scryfall.Card{}, Failed: map[scryfall.Identifier]error{}}
		for i, id := range ids {
			res.Cards[id.Key()] = sfCard(cards[i], "normal")
		}
		cancel()
		return res, nil
	}
	res := e.run(t, ctx, 2)
	for _, c := range cards {
		r := status(t, res, c.front, report.StatusNotProcessed)
		if !errors.Is(r.Err, context.Canceled) {
			t.Errorf("%s: err = %v, want context.Canceled", c.front, r.Err)
		}
	}
}

func TestRenderedFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes are not meaningful on Windows")
	}
	e := newEnv(t, []tcard{elves}, nil)
	e.src.add(elves, "normal")
	res := e.run(t, context.Background(), 1)
	status(t, res, elves.front, report.StatusRendered)
	info, err := os.Stat(e.front(elves))
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o644 {
		t.Errorf("mode = %o, want 644", got)
	}
	// Also via the helper directly, independent of the umask of the test run.
	target := filepath.Join(t.TempDir(), "a.png")
	if err := writePNGAtomic(target, image.NewRGBA(image.Rect(0, 0, 2, 2)), png.Encode); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("writePNGAtomic mode = %v, %v", info, err)
	}
}

func TestStopIsIdempotent(t *testing.T) {
	e := newEnv(t, []tcard{elves}, nil)
	e.src.add(elves, "normal")
	e.p.Stop()
	e.p.Stop()
	res := e.run(t, context.Background(), 1)
	status(t, res, elves.front, report.StatusNotProcessed)
}

func TestUnwritableOutputDirFails(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permissions not enforced")
	}
	e := newEnv(t, []tcard{elves}, nil)
	e.src.add(elves, "normal")
	if err := os.Chmod(e.outDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(e.outDir, 0o755) }) // let TempDir cleanup remove it
	res := e.run(t, context.Background(), 1)
	r := status(t, res, elves.front, report.StatusFailed)
	if r.Err == nil {
		t.Error("expected error")
	}
	if _, err := os.Stat(e.front(elves)); err == nil {
		t.Error("output file exists")
	}
}

func TestMissingOutputDirFails(t *testing.T) {
	e := newEnv(t, []tcard{elves}, func(c *Config) { c.OutputFolder = filepath.Join(c.OutputFolder, "missing") })
	e.src.add(elves, "normal")
	res := e.run(t, context.Background(), 1)
	status(t, res, elves.front, report.StatusFailed)
}

func TestWorkersZeroDefaultsToOne(t *testing.T) {
	e := newEnv(t, []tcard{elves, angel}, func(c *Config) { c.Workers = 0 })
	e.src.add(elves, "normal")
	e.src.add(angel, "normal")
	res := e.run(t, context.Background(), 2)
	status(t, res, elves.front, report.StatusRendered)
	status(t, res, angel.front, report.StatusRendered)
}

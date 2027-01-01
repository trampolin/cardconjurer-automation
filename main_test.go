package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/render"
	"cardconjurer-automation/pkg/report"
	"cardconjurer-automation/pkg/resolver"
	"cardconjurer-automation/pkg/runner"
	"cardconjurer-automation/pkg/scryfall"
)

// mapFinder resolves names from a map (lowercase name -> card).
type mapFinder map[string]scryfall.Card

func (m mapFinder) OldestPrinting(_ context.Context, name string) (scryfall.Card, error) {
	if c, ok := m[resolver.NameKey(name)]; ok {
		return c, nil
	}
	return scryfall.Card{}, &scryfall.NoPrintingError{Name: name}
}

func (m mapFinder) Lookup(context.Context, []scryfall.Identifier) (scryfall.LookupResult, error) {
	return scryfall.LookupResult{}, nil
}

func (m mapFinder) UnstampedPrinting(_ context.Context, c scryfall.Card) (scryfall.Card, bool, error) {
	return c, false, nil
}

// stampFinder serves printings by "set/number" and replacements by the stamped
// card's "set/number".
type stampFinder struct {
	mapFinder
	printings    map[string]scryfall.Card
	replacements map[string]scryfall.Card
}

func (s stampFinder) Lookup(_ context.Context, ids []scryfall.Identifier) (scryfall.LookupResult, error) {
	res := scryfall.LookupResult{Cards: map[scryfall.Identifier]scryfall.Card{}}
	for _, id := range ids {
		k := id.Key()
		if c, ok := s.printings[k.Set+"/"+k.CollectorNumber]; ok {
			res.Cards[k] = c
		}
	}
	return res, nil
}

func (s stampFinder) UnstampedPrinting(_ context.Context, c scryfall.Card) (scryfall.Card, bool, error) {
	if r, ok := s.replacements[c.Set+"/"+c.CollectorNumber]; ok {
		return r, true, nil
	}
	return c, false, nil
}

func TestUnstampCSVCards(t *testing.T) {
	finder := stampFinder{
		printings: map[string]scryfall.Card{
			"pxln/46s": {Set: "pxln", CollectorNumber: "46s", PromoTypes: []string{"datestamped"}},
			"lea/269":  {Set: "lea", CollectorNumber: "269"},
		},
		replacements: map[string]scryfall.Card{"pxln/46s": {Set: "xln", CollectorNumber: "46"}},
	}
	dir := t.TempDir()
	deck := filepath.Join(dir, "deck.csv")
	const content = "count,name,set,collector\n2,Arcane Adaptation,pxln,46s\n1,Sol Ring,lea,269\n"
	if err := os.WriteFile(deck, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	all, _, err := mustParse(t, deck)
	if err != nil {
		t.Fatal(err)
	}
	out, err := unstampCSVCards(t.Context(), finder, zap.NewNop().Sugar(), all, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out[0].GetSet() != "xln" || out[0].GetCollectorNumber() != "46" || out[0].GetCount() != 2 || out[0].GetNameFront() != "Arcane Adaptation" {
		t.Fatalf("row 0 = %v", out[0])
	}
	if out[1] != all[1] {
		t.Fatalf("unstamped row must be untouched")
	}
	if all[0].GetSet() != "pxln" {
		t.Fatalf("input cards must not change")
	}
	if got, _ := os.ReadFile(deck); string(got) != content {
		t.Fatalf("input file changed: %q", got)
	}

	stop := make(chan struct{})
	close(stop)
	if _, err := unstampCSVCards(t.Context(), finder, zap.NewNop().Sugar(), all, stop); !errors.Is(err, resolver.ErrStopped) {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveNameList(t *testing.T) {
	finder := mapFinder{
		"sol ring":     {Name: "Sol Ring", Set: "lea", CollectorNumber: "269"},
		"wild mongrel": {Name: "Wild Mongrel", Set: "ody", CollectorNumber: "251"},
		"forest":       {Name: "Forest", Set: "lea", CollectorNumber: "294"},
	}
	dir := t.TempDir()
	deck := filepath.Join(dir, "deck.txt")
	if err := os.WriteFile(deck, []byte("sol ring\nNo Such Card\nwild mongrel\n4 forest\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	all, format, err := mustParse(t, deck)
	if err != nil || format != decklist_parser.FormatNames {
		t.Fatalf("parse: %v %q", err, format)
	}
	filtered := runner.FilterCards(all, "")

	cards, failed, err := resolveNameList(t.Context(), finder, zap.NewNop().Sugar(), deck, all, filtered, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 3 || cards[0].GetSet() != "lea" || cards[1].GetNameFront() != "Wild Mongrel" || cards[2].GetCount() != 4 {
		t.Fatalf("cards = %v", cards)
	}
	if len(failed) != 1 || failed[0].Status != report.StatusFailed || failed[0].Card.GetNameFront() != "No Such Card" || failed[0].Err == nil {
		t.Fatalf("failed = %+v", failed)
	}
	csvData, err := os.ReadFile(filepath.Join(dir, "deck.csv"))
	if err != nil {
		t.Fatal(err)
	}
	want := "count,name,set,collector\n1,Sol Ring,lea,269\n1,Wild Mongrel,ody,251\n4,Forest,lea,294\n"
	if string(csvData) != want {
		t.Fatalf("csv =\n%s\nwant\n%s", csvData, want)
	}
	if back, err := os.ReadFile(deck); err != nil || string(back) == "" {
		t.Fatalf("input file must stay: %v", err)
	}
}

func TestResolveNameListFilter(t *testing.T) {
	finder := mapFinder{
		"sol ring": {Name: "Sol Ring", Set: "lea", CollectorNumber: "269"},
		"forest":   {Name: "Forest", Set: "lea", CollectorNumber: "294"},
	}
	dir := t.TempDir()
	deck := filepath.Join(dir, "deck.txt")
	if err := os.WriteFile(deck, []byte("sol ring\nforest\nNope\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	all, _, err := mustParse(t, deck)
	if err != nil {
		t.Fatal(err)
	}
	// The filter matches the name as written; the CSV still holds the whole deck,
	// and a not-found row outside the filter is not a failed result.
	cards, failed, err := resolveNameList(t.Context(), finder, zap.NewNop().Sugar(), deck, all, runner.FilterCards(all, "forest"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 1 || cards[0].GetNameFront() != "Forest" || len(failed) != 0 {
		t.Fatalf("cards %v failed %v", cards, failed)
	}
	csvData, _ := os.ReadFile(filepath.Join(dir, "deck.csv"))
	if want := "count,name,set,collector\n1,Sol Ring,lea,269\n1,Forest,lea,294\n"; string(csvData) != want {
		t.Fatalf("csv = %q", csvData)
	}
}

func TestResolveNameListNeverOverwritesInput(t *testing.T) {
	finder := mapFinder{"sol ring": {Name: "Sol Ring", Set: "lea", CollectorNumber: "269"}}
	dir := t.TempDir()
	deck := filepath.Join(dir, "deck.csv") // a name list saved as .csv
	const content = "sol ring\n"
	if err := os.WriteFile(deck, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	all, format, err := mustParse(t, deck)
	if err != nil || format != decklist_parser.FormatNames {
		t.Fatalf("parse: %v %q", err, format)
	}
	cards, _, err := resolveNameList(t.Context(), finder, zap.NewNop().Sugar(), deck, all, all, nil)
	if err != nil || len(cards) != 1 {
		t.Fatalf("cards %v err %v", cards, err)
	}
	if got, _ := os.ReadFile(deck); string(got) != content {
		t.Fatalf("input overwritten: %q", got)
	}
}

func TestResolveNameListOverwritesOldCSV(t *testing.T) {
	finder := mapFinder{"sol ring": {Name: "Sol Ring", Set: "lea", CollectorNumber: "269"}}
	dir := t.TempDir()
	deck := filepath.Join(dir, "deck.txt")
	if err := os.WriteFile(deck, []byte("sol ring\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "deck.csv"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	all, _, _ := mustParse(t, deck)
	if _, _, err := resolveNameList(t.Context(), finder, zap.NewNop().Sugar(), deck, all, all, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "deck.csv")); string(got) != "count,name,set,collector\n1,Sol Ring,lea,269\n" {
		t.Fatalf("csv = %q", got)
	}
}

func TestResolveNameListStopped(t *testing.T) {
	dir := t.TempDir()
	deck := filepath.Join(dir, "deck.txt")
	if err := os.WriteFile(deck, []byte("sol ring\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	all, _, _ := mustParse(t, deck)
	stop := make(chan struct{})
	close(stop)
	_, _, err := resolveNameList(t.Context(), mapFinder{}, zap.NewNop().Sugar(), deck, all, all, stop)
	if !errors.Is(err, resolver.ErrStopped) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "deck.csv")); err == nil {
		t.Fatal("no CSV must be written after a stop")
	}
}

func mustParse(t *testing.T, path string) ([]common.CardInfo, decklist_parser.Format, error) {
	t.Helper()
	dp, err := decklist_parser.New(path)
	if err != nil {
		t.Fatal(err)
	}
	return dp.ParseWithFormat()
}

func TestParseServeFlags(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		want    serveOptions
		wantErr bool
	}{
		{"defaults", nil, serveOptions{addr: "127.0.0.1:8080", projectsDir: "projects", frontendDir: "frontend/dist/frontend/browser"}, false},
		{"all flags", []string{"--addr", ":9000", "--projects-dir", "/p", "--frontend-dir", "/f", "--scryfall-cache", "/c"},
			serveOptions{addr: ":9000", projectsDir: "/p", frontendDir: "/f", scryfallCache: "/c"}, false},
		{"unknown flag", []string{"--nope"}, serveOptions{}, true},
		{"stray argument", []string{"deck.csv"}, serveOptions{}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseServeFlags(tc.args)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestUserAgentFor(t *testing.T) {
	tests := []struct {
		name string
		info *debug.BuildInfo
		ok   bool
		want string
	}{
		{"no build info", nil, false, scryfall.DefaultUserAgent},
		{"nil info", nil, true, scryfall.DefaultUserAgent},
		{"devel", &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, true, scryfall.DefaultUserAgent},
		{"empty version", &debug.BuildInfo{}, true, scryfall.DefaultUserAgent},
		{"tagged", &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}}, true, "cardconjurer-automation/v1.2.3"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := userAgentFor(tc.info, tc.ok); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCLIArtistLineOptions(t *testing.T) {
	card := render.Card{Name: "Bear", TypeLine: "Creature", Artist: "Someone"}
	draw := func(opts []render.Option) []byte {
		img, err := render.Render(card, nil, opts...)
		if err != nil {
			t.Fatal(err)
		}
		return img.Pix
	}
	off := cliArtistLineOptions(false)
	if len(off) != 1 {
		t.Fatalf("default options = %d, want 1 (WithoutArtistLine)", len(off))
	}
	if on := cliArtistLineOptions(true); len(on) != 0 {
		t.Fatalf("--artist-line options = %d, want none", len(on))
	}
	noArtist := card
	noArtist.Artist = ""
	want, err := render.Render(noArtist, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(draw(off), want.Pix) {
		t.Error("default CLI options still draw the artist line")
	}
	if bytes.Equal(draw(cliArtistLineOptions(true)), want.Pix) {
		t.Error("--artist-line does not draw the artist line")
	}
}

func TestBottomLineSettings(t *testing.T) {
	tests := []struct {
		name     string
		value    string
		set      bool
		wantText string
		wantNone bool
	}{
		{"default value, not set", render.DefaultBottomLine, false, render.DefaultBottomLine, false},
		{"custom", "My proxy", true, "My proxy", false},
		{"explicit empty", "", true, "", true},
		{"empty but not set", "", false, "", false},
		{"whitespace only", "  \t", true, "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			text, none := bottomLineSettings(tc.value, tc.set)
			if text != tc.wantText || none != tc.wantNone {
				t.Errorf("got (%q, %v), want (%q, %v)", text, none, tc.wantText, tc.wantNone)
			}
		})
	}
}

func TestValidateWorkers(t *testing.T) {
	tests := []struct {
		n       int
		wantErr bool
	}{{-1, true}, {0, true}, {1, false}, {8, false}}
	for _, tc := range tests {
		if err := validateWorkers(tc.n); (err != nil) != tc.wantErr {
			t.Errorf("validateWorkers(%d) error = %v, wantErr %v", tc.n, err, tc.wantErr)
		}
	}
}

func TestResolveCardback(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "back.png")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got, err := resolveCardback(""); err != nil || got != "" {
		t.Errorf("empty: got %q, %v", got, err)
	}
	if got, err := resolveCardback(file); err != nil || got != file {
		t.Errorf("absolute file: got %q, %v", got, err)
	}
	t.Run("relative becomes absolute", func(t *testing.T) {
		t.Chdir(dir)
		got, err := resolveCardback("back.png")
		if err != nil || !filepath.IsAbs(got) {
			t.Fatalf("got %q, %v", got, err)
		}
		want, _ := filepath.EvalSymlinks(file)
		if g, _ := filepath.EvalSymlinks(got); g != want {
			t.Errorf("got %q, want %q", got, file)
		}
	})
	if _, err := resolveCardback(filepath.Join(dir, "missing.png")); err == nil {
		t.Error("missing file must fail")
	}
	if _, err := resolveCardback(dir); err == nil {
		t.Error("directory must fail")
	}
}

type sigHarness struct {
	sigCh                    chan os.Signal
	done                     chan struct{}
	exited                   chan struct{}
	stops, cancels, releases atomic.Int32
	interrupted              atomic.Bool
}

func startWatch(t *testing.T) *sigHarness {
	t.Helper()
	h := &sigHarness{
		sigCh:  make(chan os.Signal, 2),
		done:   make(chan struct{}),
		exited: make(chan struct{}),
	}
	go func() {
		defer close(h.exited)
		watchSignals(h.sigCh, h.done, zap.NewNop().Sugar(),
			func() { h.stops.Add(1) },
			func() { h.cancels.Add(1) },
			func() { h.releases.Add(1) },
			&h.interrupted)
	}()
	return h
}

func (h *sigHarness) waitExit(t *testing.T) {
	t.Helper()
	select {
	case <-h.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("watchSignals did not return")
	}
}

func (h *sigHarness) waitFor(t *testing.T, cond func() bool, timeout time.Duration, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s waiting for %s", timeout, msg)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestWatchSignalsNoSignal(t *testing.T) {
	h := startWatch(t)
	close(h.done)
	h.waitExit(t)
	if h.stops.Load() != 0 || h.cancels.Load() != 0 || h.interrupted.Load() {
		t.Errorf("unexpected effects: stops=%d cancels=%d", h.stops.Load(), h.cancels.Load())
	}
}

func TestWatchSignalsOneSignal(t *testing.T) {
	h := startWatch(t)
	h.sigCh <- os.Interrupt
	h.waitFor(t, func() bool { return h.stops.Load() != 0 }, 5*time.Second, "stop callback")
	close(h.done) // run finished
	h.waitExit(t)
	if h.stops.Load() != 1 || h.cancels.Load() != 0 || h.releases.Load() != 0 || !h.interrupted.Load() {
		t.Errorf("stops=%d cancels=%d releases=%d interrupted=%v",
			h.stops.Load(), h.cancels.Load(), h.releases.Load(), h.interrupted.Load())
	}
}

func TestWatchSignalsTwoSignals(t *testing.T) {
	h := startWatch(t)
	h.sigCh <- os.Interrupt
	h.sigCh <- os.Interrupt
	h.waitExit(t) // returns by itself after the second signal
	if h.stops.Load() != 1 || h.cancels.Load() != 1 || h.releases.Load() != 1 || !h.interrupted.Load() {
		t.Errorf("stops=%d cancels=%d releases=%d interrupted=%v",
			h.stops.Load(), h.cancels.Load(), h.releases.Load(), h.interrupted.Load())
	}
}

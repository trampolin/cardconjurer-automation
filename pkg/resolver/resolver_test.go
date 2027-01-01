package resolver

import (
	"context"
	"errors"
	"strings"
	"testing"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/scryfall"
)

type fakeFinder struct {
	calls []string
	cards map[string]scryfall.Card // by lowercase name
	onGet func(name string)

	printings    map[string]scryfall.Card // "set/number"
	replacements map[string]scryfall.Card // stamped "set/number" -> replacement
	searchErr    error
	lookups      [][]scryfall.Identifier
	searches     []string
}

func (f *fakeFinder) Lookup(_ context.Context, ids []scryfall.Identifier) (scryfall.LookupResult, error) {
	f.lookups = append(f.lookups, ids)
	res := scryfall.LookupResult{Cards: map[scryfall.Identifier]scryfall.Card{}}
	for _, id := range ids {
		k := id.Key()
		if c, ok := f.printings[k.Set+"/"+k.CollectorNumber]; ok {
			res.Cards[k] = c
		}
	}
	return res, nil
}

func (f *fakeFinder) UnstampedPrinting(_ context.Context, c scryfall.Card) (scryfall.Card, bool, error) {
	k := c.Set + "/" + c.CollectorNumber
	f.searches = append(f.searches, k)
	if f.searchErr != nil {
		return c, false, f.searchErr
	}
	if r, ok := f.replacements[k]; ok {
		return r, true, nil
	}
	return c, false, nil
}

func TestUnstamp(t *testing.T) {
	stamped := scryfall.Card{Set: "pxln", CollectorNumber: "46s", PromoTypes: []string{"datestamped"}}
	f := &fakeFinder{
		printings: map[string]scryfall.Card{
			"pxln/46s": stamped,
			"lea/269":  {Set: "lea", CollectorNumber: "269"},
		},
		replacements: map[string]scryfall.Card{"pxln/46s": {Set: "xln", CollectorNumber: "46"}},
	}
	cards := list(t, "2 Arcane Adaptation (PXLN) 46s\nSol Ring (LEA) 269\n1 Arcane Adaptation (PXLN) 46s\nForest\n")
	out, reps, err := Unstamp(t.Context(), f, nil, cards, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.lookups) != 1 || len(f.lookups[0]) != 2 {
		t.Fatalf("want one batch lookup of the 2 distinct printings, got %v", f.lookups)
	}
	if len(f.searches) != 1 {
		t.Fatalf("searches = %v, want one per distinct stamped printing", f.searches)
	}
	if len(reps) != 2 || reps[0].Index != 0 || reps[1].Index != 2 {
		t.Fatalf("reps = %+v", reps)
	}
	if out[0].GetSet() != "xln" || out[0].GetCount() != 2 || out[0].GetNameFront() != "Arcane Adaptation" || out[0].(*decklist_parser.Card).Line != 1 {
		t.Fatalf("out[0] = %+v", out[0])
	}
	if out[1] != cards[1] || out[3] != cards[3] {
		t.Fatal("unstamped and unresolved rows must stay the same card")
	}
	if cards[0].GetSet() != "PXLN" {
		t.Fatal("input must not change")
	}
}

func TestUnstampNoStampedNoSearch(t *testing.T) {
	f := &fakeFinder{printings: map[string]scryfall.Card{"lea/269": {Set: "lea", CollectorNumber: "269"}}}
	_, reps, err := Unstamp(t.Context(), f, nil, list(t, "Sol Ring (LEA) 269\n"), nil)
	if err != nil || len(reps) != 0 || len(f.searches) != 0 {
		t.Fatalf("reps %v searches %v err %v", reps, f.searches, err)
	}
}

func TestUnstampFailuresKeepRows(t *testing.T) {
	stamped := scryfall.Card{Set: "pxln", CollectorNumber: "46s", PromoTypes: []string{"stamped"}}
	cards := list(t, "Arcane Adaptation (PXLN) 46s\n")
	f := &fakeFinder{printings: map[string]scryfall.Card{"pxln/46s": stamped}, searchErr: errors.New("boom")}
	out, reps, err := Unstamp(t.Context(), f, nil, cards, nil)
	if err != nil || len(reps) != 0 || out[0] != cards[0] {
		t.Fatalf("search failure: out %v reps %v err %v", out, reps, err)
	}
	out, reps, err = Unstamp(t.Context(), errFinder{err: errors.New("down")}, nil, cards, nil)
	if err != nil || len(reps) != 0 || out[0] != cards[0] {
		t.Fatalf("lookup failure: out %v reps %v err %v", out, reps, err)
	}
}

func TestUnstampStopAndCancel(t *testing.T) {
	f := &fakeFinder{printings: map[string]scryfall.Card{}}
	cards := list(t, "Sol Ring (LEA) 269\n")
	stop := make(chan struct{})
	close(stop)
	if _, _, err := Unstamp(t.Context(), f, nil, cards, stop); !errors.Is(err, ErrStopped) {
		t.Fatalf("err = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := Unstamp(ctx, f, nil, cards, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveUnstampsPinnedAndLookedUp(t *testing.T) {
	f := &fakeFinder{
		// The oldest pick is stamped and has no same-art alternative on its page.
		cards: map[string]scryfall.Card{
			"arcane adaptation": {Name: "Arcane Adaptation", Set: "pxln", CollectorNumber: "46s", PromoTypes: []string{"datestamped"}},
		},
		printings: map[string]scryfall.Card{
			"pxln/46p": {Set: "pxln", CollectorNumber: "46p", PromoTypes: []string{"stamped"}},
		},
		replacements: map[string]scryfall.Card{
			"pxln/46s": {Set: "xln", CollectorNumber: "46"},
			"pxln/46p": {Set: "xln", CollectorNumber: "46"},
		},
	}
	res, err := Resolve(t.Context(), f, nil, list(t, "Arcane Adaptation\n1 Arcane Adaptation (PXLN) 46p\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range res.Cards {
		if c.GetSet() != "xln" || c.GetCollectorNumber() != "46" || c.GetNameFront() != "Arcane Adaptation" {
			t.Fatalf("card %d = %v", i, c)
		}
	}
	if len(f.lookups) != 1 || len(f.lookups[0]) != 1 {
		t.Fatalf("only the pinned printing needs a lookup, got %v", f.lookups)
	}
}

func (f *fakeFinder) OldestPrinting(_ context.Context, name string) (scryfall.Card, error) {
	f.calls = append(f.calls, name)
	if f.onGet != nil {
		f.onGet(name)
	}
	if c, ok := f.cards[NameKey(name)]; ok {
		return c, nil
	}
	return scryfall.Card{}, &scryfall.NoPrintingError{Name: name}
}

func list(t *testing.T, in string) []common.CardInfo {
	t.Helper()
	cards, err := decklist_parser.ParseNames("", strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	return cards
}

func TestResolve(t *testing.T) {
	f := &fakeFinder{cards: map[string]scryfall.Card{
		"sol ring": {Name: "Sol Ring", Set: "lea", CollectorNumber: "269"},
		"forest":   {Name: "Forest", Set: "lea", CollectorNumber: "294"},
	}}
	cards := list(t, "sol ring\n4 Forest\n1 Sol Ring (C21) 263\nforest\nNope\nSOL  RING\n")
	res, err := Resolve(t.Context(), f, nil, cards, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Distinct names only, pinned rows not looked up.
	if len(f.calls) != 3 || f.calls[0] != "sol ring" || f.calls[1] != "Forest" || f.calls[2] != "Nope" {
		t.Fatalf("calls = %v", f.calls)
	}
	type want struct {
		name, set, cn string
		count         int
		failed        bool
	}
	wants := []want{
		{"Sol Ring", "lea", "269", 1, false},
		{"Forest", "lea", "294", 4, false},
		{"Sol Ring", "C21", "263", 1, false},
		{"Forest", "lea", "294", 1, false},
		{"", "", "", 0, true},
		{"Sol Ring", "lea", "269", 1, false},
	}
	for i, w := range wants {
		if w.failed {
			if res.Cards[i] != nil || res.Errs[i] == nil || !errors.Is(res.Errs[i], scryfall.ErrNotFound) {
				t.Fatalf("card %d: want failure, got %v / %v", i, res.Cards[i], res.Errs[i])
			}
			continue
		}
		c := res.Cards[i]
		if c == nil || c.GetNameFront() != w.name || c.GetSet() != w.set || c.GetCollectorNumber() != w.cn || c.GetCount() != w.count {
			t.Fatalf("card %d = %+v, want %+v", i, c, w)
		}
	}
	if res.Cards[2] != cards[2] {
		t.Error("pinned row must be passed through unchanged")
	}
}

func TestResolveDFCName(t *testing.T) {
	f := &fakeFinder{cards: map[string]scryfall.Card{
		"delver of secrets": {Name: "Delver of Secrets // Insectile Aberration", Set: "isd", CollectorNumber: "51"},
	}}
	res, err := Resolve(t.Context(), f, nil, list(t, "delver of secrets\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	c := res.Cards[0]
	if c.GetNameFront() != "Delver of Secrets" || c.GetNameBack() != "Insectile Aberration" {
		t.Fatalf("faces = %q / %q", c.GetNameFront(), c.GetNameBack())
	}
}

func TestResolveStop(t *testing.T) {
	stop := make(chan struct{})
	f := &fakeFinder{cards: map[string]scryfall.Card{
		"a": {Name: "A", Set: "x", CollectorNumber: "1"},
		"b": {Name: "B", Set: "x", CollectorNumber: "2"},
	}}
	f.onGet = func(string) { close(stop) } // the stop arrives during the first lookup
	_, err := Resolve(t.Context(), f, nil, list(t, "a\nb\n"), stop)
	if !errors.Is(err, ErrStopped) {
		t.Fatalf("err = %v, want ErrStopped", err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("calls = %v, want only the one in flight", f.calls)
	}
}

func TestResolveCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	f := &fakeFinder{}
	f.onGet = func(string) { cancel() }
	_, err := Resolve(ctx, f, nil, list(t, "a\nb\n"), nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestResolveOtherError(t *testing.T) {
	boom := errors.New("boom")
	f := errFinder{err: boom}
	res, err := Resolve(t.Context(), f, nil, list(t, "a\n"), nil)
	if err != nil || !errors.Is(res.Errs[0], boom) {
		t.Fatalf("res %+v err %v", res, err)
	}
}

type errFinder struct{ err error }

func (e errFinder) OldestPrinting(context.Context, string) (scryfall.Card, error) {
	return scryfall.Card{}, e.err
}

func (e errFinder) Lookup(context.Context, []scryfall.Identifier) (scryfall.LookupResult, error) {
	return scryfall.LookupResult{}, e.err
}

func (e errFinder) UnstampedPrinting(_ context.Context, c scryfall.Card) (scryfall.Card, bool, error) {
	return c, false, e.err
}

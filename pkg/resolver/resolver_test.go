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

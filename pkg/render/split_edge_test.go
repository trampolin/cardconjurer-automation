package render

import (
	"errors"
	"image"
	"strings"
	"sync"
	"testing"
)

func splitHalf(name, cost string, colors ...string) Card {
	return Card{Name: name, ManaCost: cost, TypeLine: "Instant", OracleText: "Draw a card.",
		Colors: colors, Artist: "A"}
}

func TestSplitEdgeRendersWithoutError(t *testing.T) {
	wide := image.NewRGBA(image.Rect(0, 0, 4000, 10))
	tall := image.NewRGBA(image.Rect(0, 0, 10, 4000))
	tiny := image.NewRGBA(image.Rect(0, 0, 1, 1))
	tests := []struct {
		name string
		card Card
		opts []Option
	}{
		{"hybrid", Card{Name: "A // B", Halves: []Card{splitHalf("A", "{R/G}", "R"), splitHalf("B", "{2}{W/U}", "W")}}, nil},
		{"phyrexian", Card{Name: "A // B", Halves: []Card{splitHalf("A", "{B/P}"), splitHalf("B", "{1}{G/P}")}}, nil},
		{"colorless no colors", Card{Name: "A // B", Halves: []Card{splitHalf("A", "{3}"), splitHalf("B", "")}}, nil},
		{"white dark text", Card{Name: "A // B", Halves: []Card{splitHalf("A", "{W}"), splitHalf("B", "{1}{W}")}},
			[]Option{WithDarkTextOnWhite()}},
		{"no bottom line", Card{Name: "A // B", Halves: []Card{splitHalf("A", "{W}"), splitHalf("B", "{U}")}},
			[]Option{WithoutBottomLine()}},
		{"nil art one half", Card{Name: "A // B", Halves: []Card{splitHalf("A", "{W}"), splitHalf("B", "{U}")}},
			[]Option{WithSplitArt(syntheticArt(), nil)}},
		{"nil art both", Card{Name: "A // B", Halves: []Card{splitHalf("A", "{W}"), splitHalf("B", "{U}")}},
			[]Option{WithSplitArt(nil, nil)}},
		{"extreme art", Card{Name: "A // B", Halves: []Card{splitHalf("A", "{W}"), splitHalf("B", "{U}")}},
			[]Option{WithSplitArt(wide, tall)}},
		{"1x1 art", Card{Name: "A // B", Halves: []Card{splitHalf("A", "{W}"), splitHalf("B", "{U}")}},
			[]Option{WithSplitArt(tiny, tiny)}},
		{"parent loyalty and bottom line ignored", Card{Name: "A // B", Loyalty: "3", BottomLine: "x",
			Halves: []Card{splitHalf("A", "{W}"), splitHalf("B", "{U}")}}, nil},
	}
	r := New()
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			img, err := r.Render(tc.card, nil, tc.opts...)
			if err != nil {
				t.Fatal(err)
			}
			if b := img.Bounds(); b.Dx() != wantOutW || b.Dy() != wantOutH {
				t.Errorf("size = %v", b)
			}
		})
	}
}

func TestSplitEdgeHybridIsGold(t *testing.T) {
	r := New()
	mk := func(cost string) *image.RGBA {
		img, err := r.Render(Card{Name: "A // B", Halves: []Card{
			splitHalf("A", cost), splitHalf("B", "{U}")}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	gold, red := mk("{R/G}"), mk("{R}")
	if compareImages(gold, red, 8) == 0 {
		t.Error("hybrid half renders like a mono-red half")
	}
	gold2 := mk("{R}{G}")
	// Frame color (title strip away from the symbols) equals a two-color half.
	bx, by := bleedPx(cardPxW, cardPxH)
	for x := 94; x < 160; x += 7 {
		for y := 1300; y < 1900; y += 37 {
			a, b := gold.RGBAAt(bx+x, by+y), gold2.RGBAAt(bx+x, by+y)
			if abs8(a.R, b.R) > 8 || abs8(a.G, b.G) > 8 || abs8(a.B, b.B) > 8 {
				t.Fatalf("frame differs at (%d,%d): %v vs %v", x, y, a, b)
			}
		}
	}
}

func abs8(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

func TestSplitEdgeOverflow(t *testing.T) {
	h := splitHalf("A", "{W}")
	h.Name = strings.Repeat("W", 4000)
	_, err := New().Render(Card{Name: "A // B", Halves: []Card{h, splitHalf("B", "{U}")}}, nil)
	if !errors.Is(err, ErrTextOverflow) {
		t.Errorf("err = %v, want ErrTextOverflow", err)
	}
}

func TestSplitEdgeDirectHalfCounts(t *testing.T) {
	a := splitHalf("A", "{W}")
	for _, n := range []int{1, 3} {
		halves := make([]Card, n)
		for i := range halves {
			halves[i] = a
		}
		_, err := New().Render(Card{Name: "A", Halves: halves}, nil)
		if err == nil {
			t.Errorf("%d halves: want error", n)
		}
	}
}

func TestSplitEdgeConcurrentDeterministic(t *testing.T) {
	r := New()
	split := splitFixtures[0].card
	normal := Card{Name: "Bear", ManaCost: "{1}{G}", TypeLine: "Creature — Bear", Power: "2", Toughness: "2", Colors: []string{"G"}}
	wantS, err := r.Render(split, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantN, err := r.Render(normal, syntheticArt())
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, want, art := split, wantS, image.Image(nil)
			if i%2 == 1 {
				c, want, art = normal, wantN, syntheticArt()
			}
			got, err := r.Render(c, art)
			if err != nil {
				errs <- err.Error()
				return
			}
			if compareImages(got, want, 0) != 0 {
				errs <- "non-deterministic output for " + c.Name
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

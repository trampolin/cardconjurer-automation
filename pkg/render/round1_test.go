package render

import (
	"bytes"
	"image"
	"strings"
	"sync"
	"testing"
)

func pixEqual(a, b *image.RGBA) bool {
	return a.Bounds() == b.Bounds() && bytes.Equal(a.Pix, b.Pix)
}

func mustRender(t testing.TB, r *Renderer, c Card, opts ...Option) *image.RGBA {
	t.Helper()
	img, err := r.Render(c, nil, opts...)
	if err != nil {
		t.Fatalf("render %q: %v", c.Name, err)
	}
	return img
}

// ccSwap ports the swap table of CardConjurer's cardFrameProperties (creator-23.js:579).
func ccSwap(colors []string) []string {
	out := append([]string(nil), colors...)
	if len(out) != 2 {
		return out
	}
	switch out[0] + out[1] {
	case "UW", "BW", "RB", "GB", "BU", "RU", "GR", "WR", "WG", "UG":
		out[0], out[1] = out[1], out[0]
	}
	return out
}

func TestAllColorPairsMatchCardConjurer(t *testing.T) {
	// Scryfall color order for each of the ten pairs.
	scryfall := [][2]string{
		{"W", "U"}, {"U", "B"}, {"B", "R"}, {"R", "G"}, {"G", "W"},
		{"W", "B"}, {"U", "R"}, {"B", "G"}, {"R", "W"}, {"G", "U"},
	}
	for _, p := range scryfall {
		name := p[0] + p[1]
		t.Run(name, func(t *testing.T) {
			// CardConjurer, fed Scryfall order, uses colors[0] for the left half.
			want := ccSwap([]string{p[0], p[1]})
			for _, land := range []bool{true, false} {
				for _, in := range [][]string{{p[0], p[1]}, {p[1], p[0]}} {
					c := Card{Name: "X", TypeLine: "Instant"}
					if land {
						c.TypeLine = "Land"
						c.ColorIdentity = in
					} else {
						c.Colors = in
					}
					got, err := selectFrame(c)
					if err != nil {
						t.Fatal(err)
					}
					if land {
						exp := frameSpec{
							Frame: "l", Pinline: "l",
							Rules:      strings.ToLower(want[0]) + "l",
							RulesRight: strings.ToLower(want[1]) + "l",
						}
						if got != exp {
							t.Errorf("land input %v: %+v, want %+v", in, got, exp)
						}
					} else {
						exp := frameSpec{Frame: "m", Pinline: "m", Rules: "m"}
						if got != exp {
							t.Errorf("input %v: %+v, want %+v", in, got, exp)
						}
					}
				}
			}
		})
	}
}

func TestBasicLandDetectionTable(t *testing.T) {
	tests := []struct {
		typeLine string
		want     string
		ok       bool
	}{
		{"Basic Land \u2014 Plains", "w", true},
		{"Basic Land \u2014 Island", "u", true},
		{"Basic Land \u2014 Swamp", "b", true},
		{"Basic Land \u2014 Mountain", "r", true},
		{"Basic Land \u2014 Forest", "g", true},
		{"Basic Snow Land \u2014 Island", "u", true},
		{"Basic Land \u2014 Wastes", "c", true},
		{"Land \u2014 Forest", "", false},
		{"Basic Land \u2014 Forest Island", "", false},
		{"Snow Land", "", false},
		{"Legendary Land", "", false},
		{"Basic Land", "c", true},      // real Wastes type line
		{"Basic Snow Land", "c", true}, // snow Wastes
		{"Basic Land \u2014 ", "", false},
		{"Basic Land - Forest", "g", true},
		{"Basic Land -- Forest", "g", true},
		{"Basic Snow Land - Island", "u", true},
		{"Basic Land - Forest Island", "", false},
		{"Basic Legendary Land", "", false},
		{"Snow Land", "", false},
	}
	for _, tc := range tests {
		got, ok := basicLandSymbol(tc.typeLine)
		if got != tc.want || ok != tc.ok {
			t.Errorf("basicLandSymbol(%q) = %q, %v; want %q, %v", tc.typeLine, got, ok, tc.want, tc.ok)
		}
	}
}

func TestBasicLandIgnoresOracleAndFlavor(t *testing.T) {
	r := New()
	a := Card{Name: "Forest", TypeLine: "Basic Land \u2014 Forest", ColorIdentity: []string{"G"},
		OracleText: "({T}: Add {G}.)", FlavorText: "Lots of flavor", Artist: "A"}
	b := a
	b.OracleText, b.FlavorText = "", ""
	c := a
	c.OracleText = "Totally different \u00e6 text {Z}" // unknown symbol must not matter either
	ia := mustRender(t, r, a)
	if !pixEqual(ia, mustRender(t, r, b)) {
		t.Error("basic land output depends on empty oracle/flavor")
	}
	if !pixEqual(ia, mustRender(t, r, c)) {
		t.Error("basic land output depends on oracle text")
	}
	// Non-basic land with the same text does draw it.
	nb := a
	nb.TypeLine = "Land \u2014 Forest"
	if pixEqual(ia, mustRender(t, r, nb)) {
		t.Error("non-basic land should differ from a basic land")
	}
}

func TestDarkTextLeavesOtherFramesIdentical(t *testing.T) {
	r := New()
	cards := map[string]Card{
		"blue": fixtures[3].card,
		"gold": fixtures[4].card, // R/W
		"white identity land": {Name: "Plains Land", TypeLine: "Land",
			OracleText: "{T}: Add {W}.", ColorIdentity: []string{"W"}, Artist: "A"},
		"white basic": {Name: "Plains", TypeLine: "Basic Land \u2014 Plains",
			ColorIdentity: []string{"W"}, Artist: "A"},
		"artifact": {Name: "Bauble", ManaCost: "{2}", TypeLine: "Artifact",
			OracleText: "{T}: Add {C}.", Artist: "A"},
		"colorless land": {Name: "Waste Land", TypeLine: "Land",
			OracleText: "{T}: Add {C}.", Artist: "A"},
	}
	for name, c := range cards {
		t.Run(name, func(t *testing.T) {
			if !pixEqual(mustRender(t, r, c), mustRender(t, r, c, WithDarkTextOnWhite())) {
				t.Error("WithDarkTextOnWhite changed a non-white frame")
			}
		})
	}
	w := fixtures[1].card
	if pixEqual(mustRender(t, r, w), mustRender(t, r, w, WithDarkTextOnWhite())) {
		t.Error("WithDarkTextOnWhite had no effect on a white card")
	}
	eldrazi := Card{Name: "Void Spawn", ManaCost: "{5}", TypeLine: "Creature \u2014 Eldrazi",
		OracleText: "Annihilator 1", Power: "4", Toughness: "4", Artist: "A"}
	if pixEqual(mustRender(t, r, eldrazi), mustRender(t, r, eldrazi, WithDarkTextOnWhite())) {
		t.Error("WithDarkTextOnWhite had no effect on a colorless non-artifact card")
	}
}

func TestModernTapOnlyAffectsTapCards(t *testing.T) {
	r := New()
	noTap := fixtures[2].card // Wrath of God, no {T}
	if !pixEqual(mustRender(t, r, noTap), mustRender(t, r, noTap, WithModernTapSymbol())) {
		t.Error("WithModernTapSymbol changed a card without {T}")
	}
	tap := fixtures[3].card
	if pixEqual(mustRender(t, r, tap), mustRender(t, r, tap, WithModernTapSymbol())) {
		t.Error("WithModernTapSymbol did not change a card with {T}")
	}
}

func TestNonBasicLandUnaffectedByBasicGlyph(t *testing.T) {
	r := New()
	a := mustRender(t, r, Card{Name: "X", TypeLine: "Land \u2014 Forest", Artist: "A"})
	b := mustRender(t, r, Card{Name: "X", TypeLine: "Land", Artist: "A"})
	bx, by := bleedPx(cardPxW, cardPxH)
	rb := rulesBox.rect(cardPxW, cardPxH).Add(image.Pt(bx, by))
	for y := rb.Min.Y; y < rb.Max.Y; y++ {
		for x := rb.Min.X; x < rb.Max.X; x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				t.Fatalf("rules area differs at %d,%d: glyph drawn for a non-basic land", x, y)
			}
		}
	}
}

func TestPartialPowerToughnessDrawsNothing(t *testing.T) {
	r := New()
	base := edgeBase()
	base.Power, base.Toughness = "", ""
	none := mustRender(t, r, base)
	for _, pt := range [][2]string{{"2", ""}, {"", "2"}} {
		c := base
		c.Power, c.Toughness = pt[0], pt[1]
		if !pixEqual(none, mustRender(t, r, c)) {
			t.Errorf("P/T %q/%q drew something", pt[0], pt[1])
		}
	}
	c := base
	c.Power, c.Toughness = "2", "2"
	if pixEqual(none, mustRender(t, r, c)) {
		t.Error("full P/T drew nothing")
	}
}

func TestCRLFEqualsLF(t *testing.T) {
	r := New()
	lf := fixtures[1].card
	lf.OracleText = "Flying\nVigilance (Attacking doesn't cause this creature to tap.)"
	crlf := lf
	crlf.OracleText = strings.ReplaceAll(lf.OracleText, "\n", "\r\n")
	if !pixEqual(mustRender(t, r, lf), mustRender(t, r, crlf)) {
		t.Error("CRLF oracle text renders differently from LF")
	}
	crlf.FlavorText = "A\r\nB"
	lf.FlavorText = "A\nB"
	if !pixEqual(mustRender(t, r, lf), mustRender(t, r, crlf)) {
		t.Error("CRLF flavor text renders differently from LF")
	}
}

func TestConcurrentMixedOptionsDeterministic(t *testing.T) {
	r := New()
	type job struct {
		card Card
		opts []Option
	}
	jobs := []job{
		{fixtures[0].card, nil},
		{fixtures[1].card, []Option{WithDarkTextOnWhite()}},
		{fixtures[3].card, []Option{WithModernTapSymbol()}},
		{fixtures[5].card, []Option{WithoutBottomLine()}},
		{fixtures[6].card, nil},
		{fixtures[7].card, nil},
	}
	want := make([]*image.RGBA, len(jobs))
	for i, j := range jobs {
		want[i] = mustRender(t, New(), j.card, j.opts...)
	}
	var wg sync.WaitGroup
	for rep := 0; rep < 2; rep++ {
		for i, j := range jobs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				img, err := r.Render(j.card, nil, j.opts...)
				if err != nil {
					t.Errorf("job %d: %v", i, err)
					return
				}
				if !pixEqual(img, want[i]) {
					t.Errorf("job %d: concurrent render differs from sequential", i)
				}
			}()
		}
	}
	wg.Wait()
}

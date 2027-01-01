package render

import (
	"image"
	"image/color"
	"sync"
	"testing"
)

func TestHybridEdgeFrameSelection(t *testing.T) {
	gold := frameSpec{Frame: "m", Pinline: "m", Rules: "m"}
	tests := []struct {
		name string
		card Card
		want frameSpec
	}{
		{"lowercase cost", Card{TypeLine: "Creature", ManaCost: "{g/w}", Colors: []string{"G", "W"}}, hyb("g", "w")},
		{"lowercase phyrexian", Card{TypeLine: "Creature", ManaCost: "{1}{g/w/p}", Colors: []string{"G", "W"}}, hyb("g", "w")},
		{"lowercase colors", Card{TypeLine: "Creature", ManaCost: "{G/W}", Colors: []string{"w", "g"}}, hyb("g", "w")},
		{"duplicate colors", Card{TypeLine: "Creature", ManaCost: "{G/W}", Colors: []string{"G", "W", "G"}}, hyb("g", "w")},
		{"duplicate colors collapse to mono", Card{TypeLine: "Creature", ManaCost: "{G/W}", Colors: []string{"G", "g"}},
			frameSpec{Frame: "g", Pinline: "g", Rules: "g"}},
		{"hybrid repeated", Card{TypeLine: "Creature", ManaCost: "{R/W}{R/W}{R/W}", Colors: []string{"R", "W"}}, hyb("r", "w")},
		{"reversed hybrid letters", Card{TypeLine: "Creature", ManaCost: "{W/G}", Colors: []string{"G", "W"}}, hyb("g", "w")},
		{"hybrid of other pair than Colors", Card{TypeLine: "Creature", ManaCost: "{R/W}", Colors: []string{"G", "W"}}, gold},
		{"same-letter symbol is not hybrid", Card{TypeLine: "Creature", ManaCost: "{G/G}{W}", Colors: []string{"G", "W"}}, gold},
		{"spaced symbol is not recognized", Card{TypeLine: "Creature", ManaCost: "{ G/W }", Colors: []string{"G", "W"}}, gold},
		{"empty cost two colors", Card{TypeLine: "Creature", Colors: []string{"G", "W"}}, gold},
		{"artifact creature hybrid", Card{TypeLine: "Artifact Creature \u2014 Golem", ManaCost: "{B/G}", Colors: []string{"B", "G"}}, hyb("b", "g")},
		{"land with hybrid cost text", Card{TypeLine: "Land", ManaCost: "{B/G}", ColorIdentity: []string{"B", "G"}},
			frameSpec{Frame: "l", Pinline: "l", Rules: "bl", RulesRight: "gl"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := selectFrame(tc.card)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("selectFrame = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// A DFC face is chosen by its own cost and colors: a hybrid front with a two-color
// back without cost gives a hybrid front and a gold back.
func TestHybridEdgeDFCFaces(t *testing.T) {
	gw := []string{"G", "W"}
	front := Card{Name: "F", TypeLine: "Creature \u2014 Elf", ManaCost: "{G/W}", Colors: gw,
		Face: Face{Kind: FaceTransform}}
	back := Card{Name: "B", TypeLine: "Creature \u2014 Elf", Colors: gw,
		Face: Face{Kind: FaceTransform, Back: true}}
	fs, err := selectFrame(front)
	if err != nil || fs != hyb("g", "w") {
		t.Errorf("front = %+v, %v", fs, err)
	}
	bs, err := selectFrame(back)
	if err != nil || bs != (frameSpec{Frame: "m", Pinline: "m", Rules: "m"}) {
		t.Errorf("back = %+v, %v", bs, err)
	}
	r := New()
	for _, c := range []Card{front, back} {
		mustRender(t, r, c)
	}
}

func TestHybridEdgeSplitDifferentPairs(t *testing.T) {
	a := splitHalf("A", "{B/G}", "B", "G", "R", "W")
	b := splitHalf("B", "{2}{R/W}", "B", "G", "R", "W")
	colors := func(c Card) []string { return splitHalfColors(c.ManaCost, c.Colors) }
	for _, tc := range []struct {
		c    Card
		want frameSpec
	}{{a, hyb("b", "g")}, {b, hyb("r", "w")}} {
		h := tc.c
		h.Colors = colors(h)
		got, err := selectFrame(h)
		if err != nil || got != tc.want {
			t.Errorf("%s: %+v, %v, want %+v", h.Name, got, err, tc.want)
		}
	}
	img, err := New().Render(Card{Name: "A // B", Halves: []Card{a, b}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != wantOutW {
		t.Errorf("size = %v", img.Bounds())
	}
}

func TestHybridEdgePlaneswalkerShields(t *testing.T) {
	r := New()
	hybrid := hybridFixtures[3].card
	gold := hybrid
	gold.ManaCost = "{1}{G}{G}{W}"
	noLoyalty := hybrid
	noLoyalty.Loyalty = ""
	a := mustRender(t, r, hybrid)
	b := mustRender(t, r, gold)
	c := mustRender(t, r, noLoyalty)
	bx, by := bleedPx(cardPxW, cardPxH)
	// The starting loyalty shield sits on the P/T box center (about x 1229..1399,
	// y 1884..2006): without it that area is plain stone, so most samples must differ.
	diff, total := 0, 0
	for y := 1900; y < 1990; y += 3 {
		for x := 1240; x < 1390; x += 3 {
			total++
			if !nearRGB(a.RGBAAt(bx+x, by+y), c.RGBAAt(bx+x, by+y), 12) {
				diff++
			}
		}
	}
	if diff*2 < total {
		t.Errorf("only %d of %d samples differ from the same card without loyalty: shield not drawn", diff, total)
	}
	// The shield fill is a patch of the first rules layer: the left color's (green,
	// tan) box on a hybrid, the pink-grey m box on a plain gold card. Sample the left
	// part of the shield, clear of the number.
	tint := func(img *image.RGBA) float64 {
		sum, n := 0, 0
		for y := 1925; y < 1965; y += 2 {
			for x := 1245; x < 1265; x += 2 {
				p := img.RGBAAt(bx+x, by+y)
				sum += int(p.R) - int(p.B)
				n++
			}
		}
		return float64(sum) / float64(n)
	}
	if th, tg := tint(a), tint(b); th < tg+15 {
		t.Errorf("shield fill tint (R-B) hybrid %.1f vs gold %.1f: not the left color's rules box", th, tg)
	}
	if compareImages(a, b, 8) == 0 {
		t.Error("hybrid planeswalker renders like the gold one")
	}
}

func nearRGB(p, q color.RGBA, tol int) bool {
	return abs8(p.R, q.R) <= tol && abs8(p.G, q.G) <= tol && abs8(p.B, q.B) <= tol
}

func abs8(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

// Dark text: the white side decides which fields turn black.
func TestHybridEdgeDarkTextSides(t *testing.T) {
	mk := func(cost string, colors ...string) Card {
		return Card{Name: "X", ManaCost: cost, TypeLine: "Creature \u2014 Elf", OracleText: "Draw a card.",
			Power: "1", Toughness: "1", Colors: colors, Artist: "A"}
	}
	dark := options{darkTextOnWhite: true}
	tests := []struct {
		name string
		card Card
		want map[string]bool
	}{
		{"white left W/B", mk("{W/B}", "W", "B"), map[string]bool{"title": true, "type": true, "pt": false, "artist": false, "bottom": false}},
		{"white right R/W", mk("{R/W}", "R", "W"), map[string]bool{"title": false, "type": false, "pt": true, "artist": false, "bottom": false}},
		{"white right G/W", mk("{G/W}", "G", "W"), map[string]bool{"title": false, "type": false, "pt": true, "artist": false, "bottom": false}},
		{"no white", mk("{U/R}", "U", "R"), map[string]bool{"title": false, "type": false, "pt": false, "artist": false, "bottom": false}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := fieldInk(t, tc.card, dark)
			for k, w := range tc.want {
				if got[k] != w {
					t.Errorf("%s black = %v, want %v", k, got[k], w)
				}
			}
		})
	}
}

// Hybrid and non-hybrid cards rendered concurrently match their sequential output.
func TestHybridEdgeConcurrent(t *testing.T) {
	r := New()
	cards := []Card{hybridFixtures[0].card, hybridFixtures[1].card}
	plain := hybridFixtures[1].card
	plain.ManaCost = "{1}{G}{W}"
	cards = append(cards, plain)
	want := make([]*image.RGBA, len(cards))
	for i, c := range cards {
		want[i] = mustRender(t, r, c)
	}
	var wg sync.WaitGroup
	errs := make(chan string, 12)
	for n := 0; n < 3; n++ {
		for i, c := range cards {
			wg.Add(1)
			go func() {
				defer wg.Done()
				img, err := r.Render(c, nil)
				if err != nil {
					errs <- err.Error()
					return
				}
				if compareImages(img, want[i], 0) != 0 {
					errs <- "nondeterministic output for card " + c.Name
				}
			}()
		}
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

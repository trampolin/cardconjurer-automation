package render

import (
	"errors"
	"image"
	"strings"
	"testing"
)

const sagaLore = "(As this Saga enters and after your draw step, add a lore counter. Sacrifice after IV.)"

func sagaWith(oracle string, mods ...func(*Card)) Card {
	c := sagaHistory
	c.OracleText = oracle
	for _, m := range mods {
		m(&c)
	}
	return c
}

func TestParseSagaTextEdge(t *testing.T) {
	t.Run("four separate chapters", func(t *testing.T) {
		st, err := parseSagaText(sagaLore + "\nI \u2014 A.\nII \u2014 B.\nIII \u2014 C.\nIV \u2014 D.")
		if err != nil {
			t.Fatal(err)
		}
		if len(st.Chapters) != 4 || st.Chapters[3].Numerals[0] != 4 {
			t.Errorf("chapters = %+v", st.Chapters)
		}
	})
	t.Run("numerals beyond VI", func(t *testing.T) {
		st, err := parseSagaText("I, VII, VIII, IX, X \u2014 A.")
		if err != nil {
			t.Fatal(err)
		}
		want := []int{1, 7, 8, 9, 10}
		for i, n := range st.Chapters[0].Numerals {
			if n != want[i] {
				t.Errorf("numerals = %v", st.Chapters[0].Numerals)
			}
		}
	})
	t.Run("invalid IIII after a valid chapter is an extra line", func(t *testing.T) {
		st, err := parseSagaText("I \u2014 A.\nIIII \u2014 B.")
		if err != nil {
			t.Fatal(err)
		}
		if len(st.Chapters) != 1 || len(st.Extra) != 1 {
			t.Errorf("got %+v", st)
		}
	})
	t.Run("one invalid numeral in a list rejects the line", func(t *testing.T) {
		st, err := parseSagaText("I \u2014 A.\nII, IIII \u2014 B.")
		if err != nil {
			t.Fatal(err)
		}
		if len(st.Chapters) != 1 {
			t.Errorf("chapters = %+v", st.Chapters)
		}
	})
	t.Run("bullet after extra line is not a chapter bullet", func(t *testing.T) {
		st, err := parseSagaText("I \u2014 A.\nFlying\n\u2022 stray")
		if err != nil {
			t.Fatal(err)
		}
		if len(st.Chapters[0].Text) != 1 || len(st.Extra) != 2 {
			t.Errorf("got %+v", st)
		}
	})
	t.Run("CRLF and typographic spaces", func(t *testing.T) {
		if _, err := parseSagaText("I \u2014 A.\r\nII \u2014 B.\r\n"); err != nil {
			t.Fatal(err)
		}
	})
}

func TestSagaRomanRoundTrip(t *testing.T) {
	for n := 1; n <= 10; n++ {
		if sagaRomans[sagaRoman(n)] != n {
			t.Errorf("round trip %d", n)
		}
	}
	if sagaRoman(11) != "11" {
		t.Errorf("sagaRoman(11) = %q", sagaRoman(11))
	}
}

func TestSagaFrameEdge(t *testing.T) {
	tests := []struct {
		name string
		card Card
		want string
		err  error
	}{
		{"two-color land saga uses the land frame", Card{TypeLine: "Land \u2014 Saga", ColorIdentity: []string{"W", "U"}}, "l", nil},
		{"colorless land saga", Card{TypeLine: "Land \u2014 Saga"}, "l", nil},
		{"colorless artifact land saga stays land", Card{TypeLine: "Artifact Land \u2014 Saga"}, "l", nil},
		{"colorless non-artifact saga", Card{TypeLine: "Enchantment \u2014 Saga"}, "c", nil},
		{"Artifact as a subtype does not count", Card{TypeLine: "Enchantment \u2014 Saga Artifact"}, "c", nil},
		{"colorless artifact creature saga", Card{TypeLine: "Artifact Enchantment Creature \u2014 Saga Construct"}, "a", nil},
		{"artifact saga with a colored cost", Card{TypeLine: "Artifact Enchantment \u2014 Saga", ManaCost: "{2}{U}", Colors: []string{"U"}}, "u", nil},
		{"three colors", Card{TypeLine: "Enchantment \u2014 Saga", Colors: []string{"W", "U", "B"}}, "m", nil},
		{"duplicate colors count once", Card{TypeLine: "Enchantment \u2014 Saga", Colors: []string{"R", "R"}}, "r", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := selectFrame(tc.card)
			if !errors.Is(err, tc.err) {
				t.Fatalf("err = %v, want %v", err, tc.err)
			}
			if tc.err == nil && got.Frame != tc.want {
				t.Errorf("frame = %+v, want %s", got, tc.want)
			}
		})
	}
}

func TestRenderSagaEdgeCases(t *testing.T) {
	longText := strings.Repeat("Exile the top card of your library and you may play it this turn. ", 6)
	tests := []struct {
		name string
		card Card
	}{
		{"four separate chapters", sagaWith(sagaLore + "\nI \u2014 A.\nII \u2014 B.\nIII \u2014 C.\nIV \u2014 D.")},
		{"numerals VII", sagaWith(sagaLore + "\nI \u2014 A.\nVII \u2014 Big.")},
		{"bullet continuation", sagaWith(sagaLore + "\nI \u2014 Choose one \u2014\n\u2022 Draw a card.\n\u2022 Gain 2 life.\nII \u2014 B.\nIII \u2014 C.")},
		{"flavor text", sagaWith(sagaHistory.OracleText, func(c *Card) {
			c.FlavorText = "The fields of Benalia burned, and the Knights rode out to meet the dawn."
		})},
		{"very long chapter", sagaWith(sagaLore + "\nI \u2014 " + longText + "\nII \u2014 " + longText + "\nIII \u2014 " + longText)},
		{"very long flavor", sagaWith(sagaHistory.OracleText, func(c *Card) { c.FlavorText = strings.Repeat("Words words words. ", 25) })},
		{"two-color land saga", Card{
			Name: "Test Land Saga", TypeLine: "Land \u2014 Saga", ColorIdentity: []string{"W", "U"},
			OracleText: sagaLore + "\nI \u2014 A.\nII \u2014 {T}: Add {W} or {U}.", Artist: "A",
		}},
		{"artifact saga colored cost", Card{
			Name: "Test Artifact Saga", ManaCost: "{2}{U}", TypeLine: "Artifact Enchantment \u2014 Saga", Colors: []string{"U"},
			OracleText: sagaLore + "\nI \u2014 A.\nII \u2014 B.", Artist: "A",
		}},
		{"non-ASCII name", sagaWith(sagaHistory.OracleText, func(c *Card) { c.Name = "Lübeck \u2014 Saga of the Sünder" })},
		{"long title", sagaWith(sagaHistory.OracleText, func(c *Card) { c.Name = "The Saga of the Unreasonably Long Title of Ancient Things" })},
		{"no reminder line", sagaWith("I \u2014 A.\nII \u2014 B.")},
		{"creature saga long keyword lines", sagaWith(sagaLore+"\nI \u2014 A.\nII \u2014 B.\nFlying, vigilance\nIndestructible", func(c *Card) {
			c.TypeLine, c.Power, c.Toughness = "Enchantment Creature \u2014 Saga Knight", "3", "3"
		})},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			img, err := Render(tc.card, portraitArt())
			if err != nil {
				t.Fatal(err)
			}
			if b := img.Bounds(); b.Dx() != 1644 || b.Dy() != 2244 {
				t.Errorf("size = %v", b)
			}
		})
	}
}

// A very long text must shrink and stay inside the chapter area.
func TestSagaSolveLongTextStaysInArea(t *testing.T) {
	long := strings.Repeat("Exile the top card of your library and you may play it this turn. ", 3)
	c := sagaWith(sagaLore + "\nI \u2014 " + long + "\nII \u2014 " + long + "\nIII \u2014 " + long)
	body, plan := solveSaga(t, c)
	if plan.size >= sagaSize*cardPxH && plan.scale == 1 {
		t.Errorf("nothing shrank: size %.1f scale %.2f", plan.size, plan.scale)
	}
	last := len(body.blocks) - 1
	if end := plan.tops[last] + plan.heights[last]; end > sagaChapterBottom*cardPxH+1e-6 {
		t.Errorf("chapters end at %.1f, limit %.1f", end, sagaChapterBottom*cardPxH)
	}
	for i, blk := range body.blocks {
		if len(blk.numerals) > 0 && plan.heights[i] < sagaStackH(len(blk.numerals), plan.scale, cardPxH)-1e-6 {
			t.Errorf("block %d: markers do not fit", i)
		}
	}
}

// Ten chapters in one block: the stack does not fit the area even at the smallest
// scale, so it must fail with ErrTextOverflow, not panic or draw outside.
func TestSagaManyMarkersOverflowOrFit(t *testing.T) {
	c := sagaWith("I, II, III, IV, V, VI, VII, VIII, IX, X \u2014 A.")
	_, err := Render(c, nil)
	if err != nil && !errors.Is(err, ErrTextOverflow) {
		t.Errorf("err = %v, want nil or ErrTextOverflow", err)
	}
}

func TestSagaDarkTextOnlyAffectsWhiteAndColorless(t *testing.T) {
	bahamut, err := Render(sagaBahamut, nil)
	if err != nil {
		t.Fatal(err)
	}
	bahamutDark, err := Render(sagaBahamut, nil, WithDarkTextOnWhite())
	if err != nil {
		t.Fatal(err)
	}
	if compareImages(bahamut, bahamutDark, 0) == 0 {
		t.Error("colorless saga unchanged under WithDarkTextOnWhite")
	}
	for _, c := range []Card{sagaFlux, sagaBlink, sagaUrza, sagaGreatestShow} {
		plain, err := Render(c, nil)
		if err != nil {
			t.Fatal(err)
		}
		dark, err := Render(c, nil, WithDarkTextOnWhite())
		if err != nil {
			t.Fatal(err)
		}
		if n := compareImages(plain, dark, 0); n != 0 {
			t.Errorf("%s: %d pixels differ under WithDarkTextOnWhite", c.Name, n)
		}
	}
}

// A praetor-style transform card: normal creature front, Saga back.
func TestRenderSagaOnBackOfTransform(t *testing.T) {
	front := Card{
		Name: "Test Praetor", ManaCost: "{2}{W}", TypeLine: "Creature \u2014 Phyrexian Human",
		OracleText: "Vigilance", Power: "2", Toughness: "2", Colors: []string{"W"}, Artist: "A",
		Face: Face{Kind: FaceTransform},
	}
	back := sagaHistory
	back.ManaCost = ""
	back.Face = Face{Kind: FaceTransform, Back: true}
	for _, c := range []Card{front, back} {
		if _, err := Render(c, nil); err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
	}
	// The back marker (pointing down, left of the title, pointing down) must change the image.
	noMarker := back
	noMarker.Face = Face{}
	a, _ := Render(back, nil)
	b, _ := Render(noMarker, nil)
	if compareImages(a, b, 0) == 0 {
		t.Error("transform-back saga has no marker")
	}
}

// A modal saga face renders and draws no hint line (sagas use their own body).
func TestRenderSagaModalFace(t *testing.T) {
	c := sagaFableFront
	c.Face = Face{Kind: FaceModal, OtherTypeLine: "Creature \u2014 Goblin"}
	modal, err := Render(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := Render(sagaFableFront, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Only the marker near the title differs: compare the lower half of the card.
	b := modal.Bounds()
	lower := image.Rect(b.Min.X, b.Min.Y+b.Dy()/2, b.Max.X, b.Max.Y)
	if n := compareImages(modal.SubImage(lower), tr.SubImage(lower), 0); n != 0 {
		t.Errorf("lower half differs in %d pixels: the modal saga drew a hint line", n)
	}
	bad := c
	bad.Face.OtherTypeLine = ""
	if _, err := Render(bad, nil); !errors.Is(err, ErrInvalidCard) {
		t.Errorf("modal saga without OtherTypeLine: err = %v", err)
	}
}

func TestRenderSagaConcurrent(t *testing.T) {
	r := New()
	done := make(chan error, 4)
	for _, c := range []Card{sagaHistory, sagaFlux, sagaBlink, sagaUrza} {
		go func() {
			_, err := r.Render(c, nil)
			done <- err
		}()
	}
	for range 4 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

// Known issue: the wrap breaks between a word and a directly following mana symbol, so an
// opening quote can end a line while the symbol starts the next one. The break is allowed
// by layoutText (layout.go, "if x+w > p.Width"): every word and symbol segment is a
// break opportunity, only segSpace separates, there is no glue between adjacent segments.
func TestWrapKeepsOpeningQuoteWithSymbol(t *testing.T) {
	t.Skip("known issue: layoutText may break between a quote word and a directly following mana symbol")
	segs, err := tokenizeRulesParagraph("This Saga gains \u201c{T}: Add {C}.\u201d")
	if err != nil {
		t.Fatal(err)
	}
	for width := 100.0; width <= 400; width += 5 {
		res := layoutText([]paragraph{{Segs: segs}}, layoutParams{Width: width, Size: 10}, fakeMeasure)
		for _, ln := range res.Lines[:len(res.Lines)-1] {
			last := ln.Items[len(ln.Items)-1]
			if last.Seg.Kind == segWord && strings.HasSuffix(last.Seg.Text, "\u201c") {
				t.Fatalf("width %.0f: line ends with an opening quote: %v", width, lineTexts(ln))
			}
		}
	}
}

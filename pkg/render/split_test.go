package render

import (
	"errors"
	"image"
	"image/color"
	"math"
	"reflect"
	"testing"
)

const fuseReminder = "Fuse (You may cast one or both halves of this card from your hand.)"

// splitFixtures are Scryfall data fetched 2027-01-01. Split faces have no colors; the
// card colors are the fallback of each half.
var splitFixtures = []struct {
	file string
	card Card
}{
	{"split-fire-ice", Card{Name: "Fire // Ice", Halves: []Card{
		{Name: "Fire", ManaCost: "{1}{R}", TypeLine: "Instant",
			OracleText: "Fire deals 2 damage divided as you choose among one or two targets.",
			Colors:     []string{"R", "U"}, Artist: "David Martin"},
		{Name: "Ice", ManaCost: "{1}{U}", TypeLine: "Instant",
			OracleText: "Tap target permanent.\nDraw a card.",
			Colors:     []string{"R", "U"}, Artist: "Franz Vohwinkel"},
	}}},
	{"split-armed-dangerous", Card{Name: "Armed // Dangerous", Halves: []Card{
		{Name: "Armed", ManaCost: "{1}{R}", TypeLine: "Sorcery",
			OracleText: "Target creature gets +1/+1 and gains double strike until end of turn.\n" + fuseReminder,
			Colors:     []string{"G", "R"}, Artist: "David Palumbo"},
		{Name: "Dangerous", ManaCost: "{3}{G}", TypeLine: "Sorcery",
			OracleText: "All creatures able to block target creature this turn do so.\n" + fuseReminder,
			Colors:     []string{"G", "R"}, Artist: "David Palumbo"},
	}}},
	{"split-bottomless-pool-locker-room", Card{Name: "Bottomless Pool // Locker Room", Halves: []Card{
		{Name: "Bottomless Pool", ManaCost: "{U}", TypeLine: "Enchantment \u2014 Room",
			OracleText: "When you unlock this door, return up to one target creature to its owner's hand.\n(You may cast either half. That door unlocks on the battlefield. As a sorcery, you may pay the mana cost of a locked door to unlock it.)",
			Colors:     []string{"U"}, Artist: "Jesper Ejsing"},
		{Name: "Locker Room", ManaCost: "{4}{U}", TypeLine: "Enchantment \u2014 Room",
			OracleText: "Whenever one or more creatures you control deal combat damage to a player, draw a card.\n(You may cast either half. That door unlocks on the battlefield. As a sorcery, you may pay the mana cost of a locked door to unlock it.)",
			Colors:     []string{"U"}, Artist: "Jesper Ejsing"},
	}}},
	{"split-assure-assemble", Card{Name: "Assure // Assemble", Halves: []Card{
		{Name: "Assure", ManaCost: "{G/W}{G/W}", TypeLine: "Instant",
			OracleText: "Put a +1/+1 counter on target creature. That creature gains indestructible until end of turn.",
			Colors:     []string{"G", "W"}, Artist: "Jason A. Engle"},
		{Name: "Assemble", ManaCost: "{4}{G}{W}", TypeLine: "Instant",
			OracleText: "Create three 2/2 green and white Elf Knight creature tokens with vigilance.",
			Colors:     []string{"G", "W"}, Artist: "Jason A. Engle"},
	}}},
}

func TestSplitHalfColors(t *testing.T) {
	tests := []struct {
		name     string
		cost     string
		fallback []string
		want     []string
	}{
		{"mono", "{1}{R}", []string{"R", "U"}, []string{"R"}},
		{"mono blue", "{3}{U}", []string{"R", "U"}, []string{"U"}},
		{"gold", "{1}{W}{B}", nil, []string{"W", "B"}},
		{"sorted", "{G}{W}", nil, []string{"W", "G"}},
		{"hybrid", "{W/U}{W/U}", nil, []string{"W", "U"}},
		{"phyrexian", "{2}{B/P}", nil, []string{"B"}},
		{"generic hybrid", "{2/G}", nil, []string{"G"}},
		{"colorless cost uses fallback", "{3}", []string{"G"}, []string{"G"}},
		{"empty cost uses fallback", "", []string{"U", "W"}, []string{"U", "W"}},
		{"x and snow are not colors", "{X}{S}{C}", nil, nil},
		{"unclosed symbol ignored", "{R", []string{"B"}, []string{"B"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := splitHalfColors(tc.cost, tc.fallback)
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("splitHalfColors(%q, %v) = %v, want %v", tc.cost, tc.fallback, got, tc.want)
			}
		})
	}
}

func TestSplitHalfColorsDoesNotAliasFallback(t *testing.T) {
	fb := []string{"R"}
	got := splitHalfColors("", fb)
	got[0] = "X"
	if fb[0] != "R" {
		t.Error("fallback slice was aliased")
	}
}

func TestSplitFrameRects(t *testing.T) {
	w, h := cardPxW, cardPxH
	r := splitFrameRects(w, h)
	border := splitBorder * float64(w)
	if r[1].x0 != border || r[1].y0 != border || r[0].x1 != float64(w)-border || r[0].y1 != float64(h)-border {
		t.Errorf("outer border wrong: %+v", r)
	}
	if gutter := r[0].y0 - r[1].y1; math.Abs(gutter-border) > 1e-9 {
		t.Errorf("gutter = %v, want the border %v", gutter, border)
	}
	if h0, h1 := r[0].y1-r[0].y0, r[1].y1-r[1].y0; math.Abs(h0-h1) > 1e-9 {
		t.Errorf("halves differ in height: %v vs %v", h0, h1)
	}
	// Half a card turned has nearly the proportions of a whole card.
	ratio := (r[0].x1 - r[0].x0) / (r[0].y1 - r[0].y0)
	if ratio < 1.40 || ratio > 1.48 {
		t.Errorf("half frame ratio = %v, want about 1.44", ratio)
	}
}

func TestSplitDestRect(t *testing.T) {
	w, h := cardPxW, cardPxH
	for i, fr := range splitFrameRects(w, h) {
		dr := splitDestRect(fr, w, h)
		// The turned card's frame edge maps back onto the frame rectangle.
		sx := float64(dr.Dx()) / float64(h)
		sy := float64(dr.Dy()) / float64(w)
		left := float64(dr.Min.X) + splitFrameInsetY*float64(h)*sx
		top := float64(dr.Min.Y) + splitFrameInsetX*float64(w)*sy
		if math.Abs(left-fr.x0) > 1.5 || math.Abs(top-fr.y0) > 1.5 {
			t.Errorf("half %d: frame starts at (%v, %v), want (%v, %v)", i, left, top, fr.x0, fr.y0)
		}
		if sx < 0.6 || sx > 0.8 || sy < 0.6 || sy > 0.8 {
			t.Errorf("half %d: scale %v x %v", i, sx, sy)
		}
	}
}

func TestRotateCCW(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	top := color.RGBA{255, 0, 0, 255}
	src.SetRGBA(0, 0, top) // top-left
	dst := rotateCCW(src)
	if b := dst.Bounds(); b.Dx() != 2 || b.Dy() != 3 {
		t.Fatalf("size = %v", b)
	}
	// The top-left corner moves to the bottom-left; the top edge becomes the left edge.
	if got := dst.RGBAAt(0, 2); got != top {
		t.Errorf("bottom-left = %v, want the former top-left", got)
	}
	src.SetRGBA(2, 0, top) // top-right
	if got := rotateCCW(src).RGBAAt(0, 0); got != top {
		t.Errorf("top-left = %v, want the former top-right", got)
	}
}

func TestRenderSplitErrors(t *testing.T) {
	half := func(name string) Card { return Card{Name: name, TypeLine: "Instant"} }
	tests := []struct {
		name string
		card Card
		want error
	}{
		{"three halves", Card{Name: "A // B // C", Halves: []Card{half("A"), half("B"), half("C")}}, ErrUnsupported},
		{"one half", Card{Name: "A", Halves: []Card{half("A")}}, ErrInvalidCard},
		{"no halves", Card{Name: "A", Halves: []Card{}}, ErrInvalidCard},
		{"nameless half", Card{Name: "A // B", Halves: []Card{half("A"), {TypeLine: "Instant"}}}, ErrInvalidCard},
		{"nested", Card{Name: "A // B", Halves: []Card{half("A"), {Name: "B", TypeLine: "Instant", Halves: []Card{half("C")}}}}, ErrInvalidCard},
		{"half with face", Card{Name: "A // B", Halves: []Card{half("A"), {Name: "B", TypeLine: "Instant", Face: Face{Kind: FaceTransform}}}}, ErrInvalidCard},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New().Render(tc.card, nil)
			if !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

// The first half is drawn at the bottom, the second at the top, each in the color of its
// own cost; the bottom line appears only on the second half.
func TestRenderSplitArrangement(t *testing.T) {
	r := New()
	card := splitFixtures[0].card // Fire (red) // Ice (blue)
	img, err := r.Render(card, nil)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != wantOutW || b.Dy() != wantOutH {
		t.Fatalf("size = %v", b)
	}
	bx, by := bleedPx(cardPxW, cardPxH)
	// Average color of the title bar strip of a half (x 94..160, between the cost at one
	// end and the title at the other), where the frame shows through.
	strip := func(y0, y1 int) (r, b int) {
		for y := y0; y < y1; y++ {
			for x := 94; x < 160; x++ {
				c := img.RGBAAt(bx+x, by+y)
				r += int(c.R)
				b += int(c.B)
			}
		}
		return r, b
	}
	if tr, tb := strip(300, 900); tb <= tr {
		t.Errorf("top half (Ice) is not blue: r=%d b=%d", tr, tb)
	}
	if br, bb := strip(1250, 1950); br <= bb {
		t.Errorf("bottom half (Fire) is not red: r=%d b=%d", br, bb)
	}

	with, err := r.Render(card, nil)
	if err != nil {
		t.Fatal(err)
	}
	without, err := r.Render(card, nil, WithoutBottomLine())
	if err != nil {
		t.Fatal(err)
	}
	// The bottom line is turned: it sits on the right edge of the second (top) half, so
	// differences between the two renders are confined to the top half.
	mid := by + cardPxH/2
	for y := mid; y < with.Bounds().Dy(); y++ {
		for x := 0; x < with.Bounds().Dx(); x++ {
			if with.RGBAAt(x, y) != without.RGBAAt(x, y) {
				t.Fatalf("bottom half differs at (%d, %d): the bottom line must be on the top half only", x, y)
			}
		}
	}
	diff := 0
	for y := 0; y < mid; y++ {
		for x := 0; x < with.Bounds().Dx(); x++ {
			if with.RGBAAt(x, y) != without.RGBAAt(x, y) {
				diff++
			}
		}
	}
	if diff == 0 {
		t.Error("the top half has no bottom line")
	}
}

func TestRenderSplitOptionsAndArt(t *testing.T) {
	r := New()
	card := splitFixtures[2].card
	plain, err := r.Render(card, nil)
	if err != nil {
		t.Fatal(err)
	}
	withArt, err := r.Render(card, nil, WithSplitArt(syntheticArt(), nil), WithDarkTextOnWhite(), WithModernTapSymbol())
	if err != nil {
		t.Fatal(err)
	}
	if compareImages(plain, withArt, 0) == 0 {
		t.Error("WithSplitArt changed nothing")
	}
}

// regionDiff counts differing pixels of two renders inside r (output pixels, with bleed).
func regionDiff(a, b *image.RGBA, r image.Rectangle) int {
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				n++
			}
		}
	}
	return n
}

// Card regions (card pixels, offset by the bleed): the turned footer sits at the right
// end of each half; the turned title bar at the left end.
func splitRegions() (topFooter, bottomFooter, topTitle, bottomTitle image.Rectangle) {
	bx, by := bleedPx(cardPxW, cardPxH)
	at := func(x0, y0, x1, y1 int) image.Rectangle {
		return image.Rect(bx+x0, by+y0, bx+x1, by+y1)
	}
	return at(1340, 80, 1430, 1010), at(1340, 1090, 1430, 2020),
		at(88, 80, 160, 1010), at(88, 1090, 160, 2020)
}

func TestRenderSplitWithoutBottomLine(t *testing.T) {
	r := New()
	card := splitFixtures[0].card
	with, err := r.Render(card, nil)
	if err != nil {
		t.Fatal(err)
	}
	without, err := r.Render(card, nil, WithoutBottomLine())
	if err != nil {
		t.Fatal(err)
	}
	topFooter, bottomFooter, _, _ := splitRegions()
	if regionDiff(with, without, topFooter) == 0 {
		t.Error("WithoutBottomLine did not remove the bottom line of the top half")
	}
	if n := regionDiff(with, without, bottomFooter); n != 0 {
		t.Errorf("bottom half footer differs in %d pixels", n)
	}
}

func TestRenderSplitDarkTextReachesBothHalves(t *testing.T) {
	r := New()
	card := Card{Name: "A // B", Halves: []Card{
		{Name: "Alpha", ManaCost: "{W}", TypeLine: "Instant", OracleText: "Draw a card.", Artist: "A"},
		{Name: "Beta", ManaCost: "{1}{W}", TypeLine: "Instant", OracleText: "Draw a card.", Artist: "A"},
	}}
	def, err := r.Render(card, nil)
	if err != nil {
		t.Fatal(err)
	}
	dark, err := r.Render(card, nil, WithDarkTextOnWhite())
	if err != nil {
		t.Fatal(err)
	}
	_, _, topTitle, bottomTitle := splitRegions()
	if regionDiff(def, dark, topTitle) == 0 {
		t.Error("dark text did not reach the top half")
	}
	if regionDiff(def, dark, bottomTitle) == 0 {
		t.Error("dark text did not reach the bottom half")
	}
}

func TestRenderSplitBottomLineComesFromOuterCard(t *testing.T) {
	r := New()
	mk := func(outer, half0, half1 string) Card {
		c := splitFixtures[0].card
		c.BottomLine = outer
		c.Halves = []Card{c.Halves[0], c.Halves[1]}
		c.Halves[0].BottomLine, c.Halves[1].BottomLine = half0, half1
		return c
	}
	base, err := r.Render(mk("Custom line", "", ""), nil)
	if err != nil {
		t.Fatal(err)
	}
	same, err := r.Render(mk("Custom line", "Ignored A", "Ignored B"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := compareImages(base, same, 0); n != 0 {
		t.Errorf("half BottomLine changed %d pixels; only the outer one counts", n)
	}
	other, err := r.Render(mk("Other line", "", ""), nil)
	if err != nil {
		t.Fatal(err)
	}
	topFooter, bottomFooter, _, _ := splitRegions()
	if regionDiff(base, other, topFooter) == 0 || regionDiff(base, other, bottomFooter) != 0 {
		t.Error("the outer BottomLine must show on the top half only")
	}
}

func TestRenderSplitMisuse(t *testing.T) {
	card := splitFixtures[0].card
	if _, err := New().Render(card, syntheticArt()); !errors.Is(err, ErrInvalidCard) {
		t.Errorf("art for a split card: err = %v, want ErrInvalidCard", err)
	}
	c := card
	c.Face = Face{Kind: FaceTransform}
	if _, err := New().Render(c, nil); !errors.Is(err, ErrInvalidCard) {
		t.Errorf("outer Face: err = %v, want ErrInvalidCard", err)
	}
}

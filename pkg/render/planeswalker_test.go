package render

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestIsPlaneswalker(t *testing.T) {
	tests := []struct {
		typeLine string
		want     bool
	}{
		{"Legendary Planeswalker \u2014 Jace", true},
		{"Planeswalker", true},
		{"Planeswalker \u2014 Chandra", true},
		{"Creature \u2014 Planeswalker Elf", false}, // only in the subtype part
		{"Legendary Creature \u2014 Human Planeswalker", false},
		{"Creature \u2014 Elf Druid", false},
		{"Sorcery", false},
		{"Planeswalkers", false},
		{"", false},
	}
	for _, tc := range tests {
		t.Run(tc.typeLine, func(t *testing.T) {
			if got := isPlaneswalker(tc.typeLine); got != tc.want {
				t.Errorf("isPlaneswalker(%q) = %v, want %v", tc.typeLine, got, tc.want)
			}
		})
	}
}

func TestParsePWAbilities(t *testing.T) {
	tests := []struct {
		name   string
		oracle string
		want   []pwAbility
	}{
		{"unicode minus", "+1: Each player discards a card.\n\u22122: Target player sacrifices a creature.",
			[]pwAbility{{"+1", "Each player discards a card."}, {"\u22122", "Target player sacrifices a creature."}}},
		{"ascii minus normalized", "-2: Draw.", []pwAbility{{"\u22122", "Draw."}}},
		{"en dash normalized", "\u20133: Draw.", []pwAbility{{"\u22123", "Draw."}}},
		{"zero", "0: Draw three cards.", []pwAbility{{"0", "Draw three cards."}}},
		{"minus X", "\u2212X: Exile each permanent.", []pwAbility{{"\u2212X", "Exile each permanent."}}},
		{"plus X", "+X: Do it.", []pwAbility{{"+X", "Do it."}}},
		{"two digits", "\u221210: You gain 7 life.\n\u221212: Exile all cards.",
			[]pwAbility{{"\u221210", "You gain 7 life."}, {"\u221212", "Exile all cards."}}},
		{"static first", "At the beginning of your end step, he phases out.\n+1: Draw a card.",
			[]pwAbility{{"", "At the beginning of your end step, he phases out."}, {"+1", "Draw a card."}}},
		{"static last", "+1: Draw a card.\nYou may activate loyalty abilities twice.",
			[]pwAbility{{"+1", "Draw a card."}, {"", "You may activate loyalty abilities twice."}}},
		{"colon inside text is not a cost", "Create a token: it is 1/1.", []pwAbility{{"", "Create a token: it is 1/1."}}},
		{"number without sign is static", "3: nope", []pwAbility{{"", "3: nope"}}},
		{"blank lines skipped", "+1: A.\n\n\u22121: B.\n", []pwAbility{{"+1", "A."}, {"\u22121", "B."}}},
		{"cost without space after colon", "+1:Draw.", []pwAbility{{"+1", "Draw."}}},
		{"empty", "", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parsePWAbilities(tc.oracle)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestPWShapeFor(t *testing.T) {
	tests := []struct {
		cost string
		want pwShape
	}{
		{"+1", pwShapePlus}, {"+X", pwShapePlus}, {"+10", pwShapePlus},
		{"\u22122", pwShapeMinus}, {"\u2212X", pwShapeMinus}, {"-3", pwShapeMinus}, {"\u20138", pwShapeMinus},
		{"0", pwShapeNeutral}, {"X", pwShapeNeutral},
	}
	for _, tc := range tests {
		if got := pwShapeFor(tc.cost); got != tc.want {
			t.Errorf("pwShapeFor(%q) = %v, want %v", tc.cost, got, tc.want)
		}
	}
}

func TestPWPlace(t *testing.T) {
	tests := []struct {
		name    string
		heights []float64
		minGap  float64
		want    []float64
		ok      bool
	}{
		{"none", nil, 5, nil, true},
		{"one centered", []float64{20}, 5, []float64{40}, true},
		{"even spread", []float64{20, 20}, 5, []float64{20, 60}, true},
		{"packed when tight", []float64{40, 40}, 10, []float64{5, 55}, true},
		{"does not fit", []float64{50, 50}, 10, nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := pwPlace(tc.heights, 0, 100, tc.minGap)
			if ok != tc.ok || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, %v want %v, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestPWCostText(t *testing.T) {
	fonts, err := newAssets().fonts()
	if err != nil {
		t.Fatal(err)
	}
	f := fonts[fontPlantin]
	// MPlantin draws nothing for U+2212 (seen in a golden), so the en dash is used.
	if got := pwCostText(f, "\u221212"); !strings.HasPrefix(got, "\u2013") || strings.ContainsRune(got, '\u2212') {
		t.Errorf("pwCostText(\"\u221212\") = %q, want a leading en dash", got)
	}
	if got := pwCostText(f, "+2"); got != "+2" {
		t.Errorf("pwCostText(+2) = %q", got)
	}
	if !hasGlyph(f, '2') || !hasGlyph(f, 'X') || !hasGlyph(f, '\u2013') {
		t.Error("mplantin lacks a glyph needed for loyalty values")
	}
	// substMinus stays generic: a font with U+2212 keeps it, one without gets the en dash.
	if got := substMinus(f, "\u22122"); got != "\u22122" {
		t.Errorf("substMinus with a U+2212 font changed the text: %q", got)
	}
}

func TestPlaneswalkerNoPT(t *testing.T) {
	c := pwJace
	c.Power, c.Toughness = "1", "1"
	texts, err := buildTexts(c, options{}, frameSpec{Frame: "u"}, false)
	if err != nil {
		t.Fatal(err)
	}
	// Neither P/T nor loyalty is a text field: the loyalty is drawn on its shield.
	for _, ft := range texts {
		if ft.style.box == ptBox || ft.style.box == rulesBox {
			t.Errorf("unexpected field at %+v", ft.style.box)
		}
	}
	creature := Card{Name: "X", TypeLine: "Creature \u2014 Elf", OracleText: "+1: not a loyalty ability",
		Power: "1", Toughness: "1"}
	texts, err = buildTexts(creature, options{}, frameSpec{Frame: "c"}, false)
	if err != nil {
		t.Fatal(err)
	}
	var rules bool
	for _, ft := range texts {
		rules = rules || ft.style.box == rulesBox
	}
	if !rules {
		t.Error("creature with a '+1:' line lost its rules text")
	}
}

func TestPlaneswalkerFlavorBlock(t *testing.T) {
	c := pwJace
	c.FlavorText = "A mind is a terrible thing."
	pc, err := buildPlaneswalker(c)
	if err != nil {
		t.Fatal(err)
	}
	last := pc.blocks[len(pc.blocks)-1]
	if !last.flavor || last.cost != "" || last.x != pwWideX {
		t.Fatalf("last block = %+v, want full-width flavor block", last)
	}
	for _, s := range last.paras[0].Segs {
		if s.Kind == segWord && !s.Italic {
			t.Errorf("flavor word %q is not italic", s.Text)
		}
	}
	for _, b := range pc.blocks[:len(pc.blocks)-1] {
		if b.flavor || b.cost == "" || b.x != pwTextX {
			t.Errorf("ability block %+v: want costed, narrow", b)
		}
	}
	// The card with flavor still renders.
	if _, err := New().Render(c, nil); err != nil {
		t.Fatal(err)
	}
}

func TestPlaneswalkerStaticWide(t *testing.T) {
	pc, err := buildPlaneswalker(Card{OracleText: "Static line.\n+1: Draw."})
	if err != nil {
		t.Fatal(err)
	}
	if pc.blocks[0].cost != "" || pc.blocks[0].x != pwWideX {
		t.Errorf("static block = %+v", pc.blocks[0])
	}
	if pc.blocks[1].cost != "+1" || pc.blocks[1].x != pwTextX {
		t.Errorf("costed block = %+v", pc.blocks[1])
	}
	if pwRight > rulesBox.x+rulesBox.w+1e-9 {
		t.Error("text box exceeds the rules box")
	}
}

func TestPWDividerYs(t *testing.T) {
	tests := []struct {
		name    string
		tops    []float64
		heights []float64
		want    []float64
	}{
		{"none", nil, nil, nil},
		{"one block", []float64{10}, []float64{20}, nil},
		{"three blocks", []float64{10, 50, 90}, []float64{20, 20, 20}, []float64{40, 80}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := pwDividerYs(tc.tops, tc.heights); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
	// Divider count is blocks - 1 for a real card, static block included.
	pc, err := buildPlaneswalker(Card{OracleText: "Static line.\n+1: Draw.\n\u22121: Discard."})
	if err != nil {
		t.Fatal(err)
	}
	n := len(pc.blocks)
	tops := make([]float64, n)
	hs := make([]float64, n)
	for i := range tops {
		tops[i], hs[i] = float64(i*50), 20
	}
	if got := len(pwDividerYs(tops, hs)); got != n-1 {
		t.Errorf("%d dividers for %d blocks", got, n)
	}
}

// flatTex returns a w x h image filled with one color.
func flatTex(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	return img
}

func TestPWPolygonShapes(t *testing.T) {
	const cx, cy, w, h = 100.0, 100.0, 140.0, 100.0
	for _, shape := range []pwShape{pwShapePlus, pwShapeMinus, pwShapeNeutral} {
		poly := pwPolygon(shape, cx, cy, w, h)
		minY, maxY := math.Inf(1), math.Inf(-1)
		for _, p := range poly {
			minY, maxY = math.Min(minY, p.y), math.Max(maxY, p.y)
		}
		topVerts, botVerts := 0, 0
		for _, p := range poly {
			if p.y == minY {
				topVerts++
			}
			if p.y == maxY {
				botVerts++
			}
		}
		switch shape {
		case pwShapePlus:
			if topVerts != 1 || botVerts != 2 {
				t.Errorf("plus: %d top and %d bottom vertices, want a point up and a flat bottom", topVerts, botVerts)
			}
		case pwShapeMinus:
			if topVerts != 2 || botVerts != 1 {
				t.Errorf("minus: %d top and %d bottom vertices, want a flat top and a point down", topVerts, botVerts)
			}
		default:
			if topVerts != 2 || botVerts != 2 {
				t.Errorf("neutral: %d top and %d bottom vertices, want flat top and bottom", topVerts, botVerts)
			}
		}
		if !pwInside(poly, cx, cy) {
			t.Errorf("shape %v does not contain its center", shape)
		}
	}
}

func TestDrawShieldShapesAndBounds(t *testing.T) {
	const W, H = 400, 300
	bg := color.RGBA{200, 180, 150, 255}
	const cx, cy, w, h = 200.0, 150.0, 140.0, 100.0
	c := pwChamfer * h
	touched := func(img *image.RGBA, x, y int) bool { return img.RGBAAt(x, y) != bg }
	for _, tc := range []struct {
		shape            pwShape
		topCenter, botLC bool // top-center and bottom-left-inner pixels inside the shield
		topLC, botCenter bool
	}{
		{pwShapePlus, true, true, false, true},
		{pwShapeMinus, true, false, true, true},
		{pwShapeNeutral, true, true, true, true},
	} {
		tex := flatTex(W, H, bg)
		img := flatTex(W, H, bg)
		drawShield(img, tex, tc.shape, cx, cy, w, h)
		top, bot := int(cy-h/2)+3, int(cy+h/2)-4
		// Top-left and bottom-left corner pixels (outside the chamfer / shoulder) are only
		// covered by the shapes that are flat there; plus is cut at the top, minus at the
		// bottom, and every shape is cut at the corners.
		left := int(cx-w/2) + 3
		if got := touched(img, int(cx), top); got != tc.topCenter {
			t.Errorf("shape %v: top center covered = %v, want %v", tc.shape, got, tc.topCenter)
		}
		if got := touched(img, int(cx), bot); got != tc.botCenter {
			t.Errorf("shape %v: bottom center covered = %v, want %v", tc.shape, got, tc.botCenter)
		}
		if tc.shape != pwShapeNeutral {
			// The point side is narrow at its tip and wide at the shoulders.
			tipY := top
			if tc.shape == pwShapeMinus {
				tipY = bot
			}
			if touched(img, left, tipY) {
				t.Errorf("shape %v: the pointed end is as wide as the shield", tc.shape)
			}
		}
		// A corner pixel is outside every shape because of the chamfer.
		if touched(img, left, top) && tc.shape == pwShapeNeutral && c > 6 {
			t.Errorf("neutral: the corner is not cut")
		}
		// Nothing is drawn right of the shield except its small drop shadow (no colon or
		// ornament).
		for y := 0; y < H; y++ {
			for x := int(cx + w/2 + pwDropPx + 3); x < W; x++ {
				if touched(img, x, y) {
					t.Fatalf("shape %v: pixel (%d,%d) right of the shield changed", tc.shape, x, y)
				}
			}
		}
	}
}

// meanLum returns the mean luminance of img over r.
func meanLum(img *image.RGBA, r image.Rectangle) float64 {
	sum, n := 0.0, 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := img.RGBAAt(x, y)
			sum += 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
			n++
		}
	}
	return sum / float64(n)
}

// The shield interior is the text box texture from the source patch, not a copy of the
// frame under the shield (which would read as a transparent window).
func TestShieldFillIsSeparatePatch(t *testing.T) {
	a := newAssets()
	cx, cy := pwLoyaltyCenter(cardPxW, cardPxH)
	w, h := pwLoyaltyShieldW*cardPxW, pwLoyaltyShieldH*cardPxH
	inner := image.Rect(int(cx-w*0.25), int(cy-h*0.2), int(cx+w*0.25), int(cy+h*0.2))
	for _, frame := range []string{"u", "w", "b"} {
		tex, err := a.frame(frame, cardPxW, cardPxH)
		if err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(tex.Bounds())
		copy(img.Pix, tex.Pix)
		drawShield(img, tex, pwShapeNeutral, cx, cy, w, h)
		equalPatch, equalUnder, n := 0, 0, 0
		for y := inner.Min.Y; y < inner.Max.Y; y++ {
			for x := inner.Min.X; x < inner.Max.X; x++ {
				got := img.RGBAAt(x, y)
				sp := pwSourcePoint(x, y, cx, cy, cardPxW, cardPxH)
				src := tex.RGBAAt(sp.X, sp.Y)
				under := tex.RGBAAt(x, y)
				near := func(a, b color.RGBA, tol float64) bool {
					return math.Abs(float64(a.R)-float64(b.R)*pwDarken) <= tol &&
						math.Abs(float64(a.G)-float64(b.G)*pwDarken) <= tol &&
						math.Abs(float64(a.B)-float64(b.B)*pwDarken) <= tol
				}
				if near(got, src, 1.5) {
					equalPatch++
				}
				if near(got, under, 1.5) {
					equalUnder++
				}
				n++
			}
		}
		t.Logf("frame %s: %d/%d interior pixels equal the darkened source patch, %d equal the darkened frame under the shield",
			frame, equalPatch, n, equalUnder)
		if equalPatch < n*9/10 {
			t.Errorf("frame %s: only %d of %d interior pixels come from the source patch", frame, equalPatch, n)
		}
		if equalUnder > n/4 {
			t.Errorf("frame %s: %d of %d interior pixels equal the frame under the shield (transparent look)", frame, equalUnder, n)
		}
	}
}

// inkCenter returns the center of the bounding box of pixels that are darker in after
// than in before (the black number drawn on a shield).
func inkCenter(before, after *image.RGBA, r image.Rectangle) (x, y float64, ok bool) {
	ink := image.Rectangle{Min: r.Max, Max: r.Min}
	for py := r.Min.Y; py < r.Max.Y; py++ {
		for px := r.Min.X; px < r.Max.X; px++ {
			if int(before.RGBAAt(px, py).R)-int(after.RGBAAt(px, py).R) > 60 {
				ink.Min.X, ink.Min.Y = min(ink.Min.X, px), min(ink.Min.Y, py)
				ink.Max.X, ink.Max.Y = max(ink.Max.X, px+1), max(ink.Max.Y, py+1)
			}
		}
	}
	if ink.Empty() {
		return 0, 0, false
	}
	return float64(ink.Min.X+ink.Max.X) / 2, float64(ink.Min.Y+ink.Max.Y) / 2, true
}

func TestShieldNumbersCentered(t *testing.T) {
	a := newAssets()
	tex, err := a.frame("u", cardPxW, cardPxH)
	if err != nil {
		t.Fatal(err)
	}
	ink := color.Color(black)
	for _, tc := range []struct {
		name, text string
		loyalty    bool
		shape      pwShape
	}{
		{"loyalty 3", "3", true, pwShapeNeutral},
		{"loyalty 10", "10", true, pwShapeNeutral},
		{"loyalty X", "X", true, pwShapeNeutral},
		{"loyalty 100", "100", true, pwShapeNeutral},
		{"loyalty 1000", "1000", true, pwShapeNeutral},
		{"plus 1", "+1", false, pwShapePlus},
		{"minus 12", "\u221212", false, pwShapeMinus},
		{"zero", "0", false, pwShapeNeutral},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, err := newEnv(a, cardPxW, cardPxH, false)
			if err != nil {
				t.Fatal(err)
			}
			var cx, cy, w, h, size float64
			if tc.loyalty {
				cx, cy = pwLoyaltyCenter(cardPxW, cardPxH)
				w, h, size = pwLoyaltyShieldW*cardPxW, pwLoyaltyShieldH*cardPxH, pwLoyaltySize*cardPxH
			} else {
				cx, cy = pwCostX*cardPxW, 1400
				w, h, size = pwCostShieldW*cardPxW, pwCostShieldH*cardPxH, pwCostSize*cardPxH
			}
			base := image.NewRGBA(tex.Bounds())
			copy(base.Pix, tex.Pix)
			drawShield(base, tex, tc.shape, cx, cy, w, h)
			with := image.NewRGBA(base.Bounds())
			copy(with.Pix, base.Pix)
			fx, fy := pwFaceCenter(tc.shape, cx, cy, h)
			text := pwCostText(e.fonts[fontPlantin], tc.text)
			if err := e.drawCenteredText(with, text, fx, fy, pwShieldFill*w, size, ink); err != nil {
				t.Fatal(err)
			}
			r := image.Rect(int(cx-w/2), int(cy-h/2), int(cx+w/2), int(cy+h/2))
			ix, iy, ok := inkCenter(base, with, r)
			if !ok {
				t.Fatal("no number pixels found")
			}
			t.Logf("face center (%.1f, %.1f), ink center (%.1f, %.1f)", fx, fy, ix, iy)
			if math.Abs(ix-fx) > 2 || math.Abs(iy-fy) > 2 {
				t.Errorf("ink center (%.1f, %.1f) is off the face center (%.1f, %.1f) by more than 2 px", ix, iy, fx, fy)
			}
		})
	}
}

// countIn counts pixels of the full render (with bleed) inside r (card coordinates) for
// which pred holds.
func countIn(img *image.RGBA, r image.Rectangle, pred func(c color.RGBA) bool) int {
	bx, by := bleedPx(cardPxW, cardPxH)
	r = r.Add(image.Pt(bx, by))
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if pred(img.RGBAAt(x, y)) {
				n++
			}
		}
	}
	return n
}

func TestElspethFixture(t *testing.T) {
	if n := planeswalkerFixtures[5].card.Name; n != "Elspeth, Sun's Champion" {
		t.Fatalf("fixture 5 is %q", n)
	}
}

// frameEdges measures the outer edge of the colored frame of a rendered card: the first
// non-black pixel from the left (row y = 600) and from the bottom (column x = 1000), in
// card pixels. The black outer border of the card is not part of the frame.
func frameEdges(t *testing.T, img *image.RGBA) (left, bottom int) {
	t.Helper()
	bx, by := bleedPx(cardPxW, cardPxH)
	probeY, probeX := cardPxH*600/2100, cardPxW*1000/1500 // fractions of the card size
	lit := func(c color.RGBA) bool { return max(c.R, c.G, c.B) > 40 }
	left, bottom = -1, -1
	for x := 0; x < cardPxW; x++ {
		if lit(img.RGBAAt(bx+x, by+probeY)) {
			left = x
			break
		}
	}
	for y := cardPxH - 1; y >= 0; y-- {
		if lit(img.RGBAAt(bx+probeX, by+y)) {
			bottom = y + 1
			break
		}
	}
	return left, bottom
}

// A long custom bottom line also stays left of the loyalty shield with a small gap.
func TestLongBottomLineClearOfLoyaltyShield(t *testing.T) {
	r := New()
	c := pwJace
	c.Artist = ""
	c.BottomLine = strings.Repeat("Proxy - not for sale. ", 6)
	only, err := r.Render(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	noBottom, err := r.Render(c, nil, WithoutBottomLine())
	if err != nil {
		t.Fatal(err)
	}
	cx, _ := pwLoyaltyCenter(cardPxW, cardPxH)
	shieldLeft := cx - pwLoyaltyShieldW*cardPxW/2
	footer := image.Rect(0, int(bottomBox.y*cardPxH)-4, cardPxW, cardPxH)
	box, ok := diffBox(only, noBottom, footer)
	if !ok {
		t.Fatal("bottom line not drawn")
	}
	if gap := shieldLeft - float64(box.Max.X); gap < 8 {
		t.Errorf("bottom line ends at x %d, gap to the shield %.1f px, want at least 8", box.Max.X, gap)
	}
}

// The shields keep a small gap (8-15 px at 1500 px wide) to the outer edge of the frame:
// the ability shields on the left, the starting-loyalty shield (with its drop shadow)
// at the bottom, and the ability shields stay clear of the text box.
func TestShieldGapsToFrameEdge(t *testing.T) {
	img, err := New().Render(pwJace, nil)
	if err != nil {
		t.Fatal(err)
	}
	left, bottom := frameEdges(t, img)
	if left < 0 || bottom < 0 {
		t.Fatalf("frame edges not found: left %d bottom %d", left, bottom)
	}
	cx := pwCostX * cardPxW
	w := pwCostShieldW * cardPxW
	leftGap := cx - w/2 - float64(left)
	_, ly := pwLoyaltyCenter(cardPxW, cardPxH)
	bottomGap := float64(bottom) - (ly + pwLoyaltyShieldH*cardPxH/2 + pwDropPx)
	t.Logf("frame edge left %d bottom %d; gap left %.1f bottom %.1f", left, bottom, leftGap, bottomGap)
	if leftGap < 8 || leftGap > 15 {
		t.Errorf("left gap %.1f px, want 8-15", leftGap)
	}
	if bottomGap < 8 || bottomGap > 15 {
		t.Errorf("bottom gap %.1f px, want 8-15", bottomGap)
	}
	if right := cx + w/2 + pwDropPx; right >= 0.18*cardPxW {
		t.Errorf("ability shields reach x %.1f, want < 0.18 W", right)
	}
}

func TestNoShieldWithoutLoyalty(t *testing.T) {
	r := New()
	cx, cy := pwLoyaltyCenter(cardPxW, cardPxH)
	w, h := pwLoyaltyShieldW*cardPxW, pwLoyaltyShieldH*cardPxH
	area := image.Rect(int(cx-w/2), int(cy-h/2), int(cx+w/2), int(cy+h/2))
	isDark := func(c color.RGBA) bool { return c.R < 30 && c.G < 30 && c.B < 30 }
	c := planeswalkerFixtures[5].card // white frame: no dark pixels in this area by itself
	with, err := r.Render(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.Loyalty = ""
	without, err := r.Render(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := countIn(with, area, isDark); n < 200 {
		t.Errorf("with loyalty: %d dark pixels, want a shield", n)
	}
	if n := countIn(without, area, isDark); n > 20 {
		t.Errorf("without loyalty: %d dark pixels in the shield area, want none", n)
	}
}

// The textbox fill comes from the middle of the rules box: opaque, textured text box
// texture on every frame letter that can be a rules layer, away from the box edges and
// from every shield.
func TestTextboxSourcePatchIsTexture(t *testing.T) {
	a := newAssets()
	half := image.Pt(100, 70) // the largest shield (loyalty) is 185 x 122
	srcX, srcY := int(math.Round(pwSrcX*cardPxW)), int(math.Round(pwSrcY*cardPxH))
	patchR := image.Rect(srcX-half.X, srcY-half.Y, srcX+half.X, srcY+half.Y)
	box := rulesBox.px(cardPxW, cardPxH)
	if float64(patchR.Min.X) < box.x+40 || float64(patchR.Max.X) > box.x+box.w-40 ||
		float64(patchR.Min.Y) < box.y+40 || float64(patchR.Max.Y) > box.y+box.h-40 {
		t.Errorf("patch %v is not well inside the rules box %+v", patchR, box)
	}
	cx, cy := pwLoyaltyCenter(cardPxW, cardPxH)
	if patchR.Overlaps(image.Rect(int(cx-100), int(cy-70), int(cx+100), int(cy+70))) ||
		patchR.Overlaps(image.Rect(40, 1000, 260, 2000)) {
		t.Error("the textbox patch lies near a shield")
	}
	for _, frame := range []string{"w", "u", "b", "r", "g", "m", "a", "c", "l", "wl", "ul", "bl", "rl", "gl"} {
		tex, err := a.frame(frame, cardPxW, cardPxH)
		if err != nil {
			t.Fatal(err)
		}
		opaque := true
		var sum, sum2 float64
		n := 0
		for y := patchR.Min.Y; y < patchR.Max.Y; y++ {
			for x := patchR.Min.X; x < patchR.Max.X; x++ {
				c := tex.RGBAAt(x, y)
				if c.A != 255 {
					opaque = false
				}
				l := 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
				sum += l
				sum2 += l * l
				n++
			}
		}
		mean := sum / float64(n)
		std := math.Sqrt(math.Max(0, sum2/float64(n)-mean*mean))
		t.Logf("frame %s: textbox patch mean %.1f std %.1f", frame, mean, std)
		if !opaque {
			t.Errorf("frame %s: the textbox patch has transparent pixels", frame)
		}
		// Some rules boxes (the land ones) are nearly smooth, so only a flat fill fails.
		if std < 0.5 {
			t.Errorf("frame %s: the textbox patch is flat (std %.1f)", frame, std)
		}
		if mean < 40 {
			t.Errorf("frame %s: the textbox patch is too dark (%.1f) for a text box", frame, mean)
		}
	}
}

// The numbers are black without shadow on every frame, with and without the dark text
// option.
func TestShieldNumbersBlack(t *testing.T) {
	r := New()
	cx, cy := pwLoyaltyCenter(cardPxW, cardPxH)
	w, h := pwLoyaltyShieldW*cardPxW, pwLoyaltyShieldH*cardPxH
	face := image.Rect(int(cx-w*0.25), int(cy-h*0.25), int(cx+w*0.25), int(cy+h*0.25))
	isBlack := func(c color.RGBA) bool { return c.R < 40 && c.G < 40 && c.B < 40 }
	isWhite := func(c color.RGBA) bool { return c.R > 235 && c.G > 235 && c.B > 235 }
	black := planeswalkerFixtures[0].card
	for _, c := range []Card{pwJace, black, planeswalkerFixtures[5].card} {
		for _, opts := range [][]Option{nil, {WithDarkTextOnWhite()}} {
			img, err := r.Render(c, nil, opts...)
			if err != nil {
				t.Fatal(err)
			}
			if n := countIn(img, face, isBlack); n < 100 {
				t.Errorf("%s (%d options): %d black pixels in the shield face, want a black number", c.Name, len(opts), n)
			}
			if n := countIn(img, face, isWhite); n > 20 {
				t.Errorf("%s (%d options): %d white pixels in the shield face, want none", c.Name, len(opts), n)
			}
		}
	}
}

func TestPlaneswalkerOverflow(t *testing.T) {
	c := pwJace
	c.OracleText = "+1: " + strings.Repeat("Draw a card then discard a card. ", 4000)
	_, err := New().Render(c, nil)
	if !errors.Is(err, ErrTextOverflow) {
		t.Errorf("err = %v, want ErrTextOverflow", err)
	}
}

func TestPlaneswalkerUnknownSymbol(t *testing.T) {
	c := pwJace
	c.OracleText = "+1: Add {ZZ}."
	if _, err := New().Render(c, nil); !errors.Is(err, ErrUnsupported) {
		t.Errorf("err = %v, want ErrUnsupported", err)
	}
}

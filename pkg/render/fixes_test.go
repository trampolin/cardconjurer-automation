package render

import (
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
)

func TestWithArtFillNil(t *testing.T) {
	img, err := Render(fixtures[0].card, nil, WithArtFill(nil))
	if err != nil {
		t.Fatal(err)
	}
	bx, by := bleedPx(cardPxW, cardPxH)
	if c := img.RGBAAt(bx+750, by+500); c.R != 0x30 || c.G != 0x30 || c.B != 0x30 {
		t.Errorf("art fill = %v, want default gray", c)
	}
}

func TestNormalizeColorsOrder(t *testing.T) {
	a, err := normalizeColors([]string{"U", "W"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := normalizeColors([]string{"W", "u", "W"})
	if !reflect.DeepEqual(a, []string{"W", "U"}) || !reflect.DeepEqual(a, b) {
		t.Errorf("normalizeColors = %v and %v, want [W U] twice", a, b)
	}
	for _, pair := range [][2]string{{"U", "W"}, {"G", "R"}, {"B", "R"}} {
		s1, _ := selectFrame(Card{TypeLine: "Land", ColorIdentity: []string{pair[0], pair[1]}})
		s2, _ := selectFrame(Card{TypeLine: "Land", ColorIdentity: []string{pair[1], pair[0]}})
		if s1 != s2 {
			t.Errorf("%v: frame depends on order: %+v vs %+v", pair, s1, s2)
		}
	}
}

func TestTokenizeWhitespace(t *testing.T) {
	segs, err := tokenizeInline("a\tb\r\nc\u00a0d", false)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range segs {
		got = append(got, s.Text)
	}
	want := []string{"a", " ", "b", " ", "c", " ", "d"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("segments = %q, want %q", got, want)
	}
	paras, err := buildRulesParagraphs("One\r\nTwo\tthree", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(paras) != 2 {
		t.Errorf("paragraphs = %d, want 2", len(paras))
	}
}

func TestShrinkToFitNonPositiveStep(t *testing.T) {
	size, ok := shrinkToFit(20, 10, 0, func(s float64) bool { return s <= 15 })
	if !ok || size != 15 {
		t.Errorf("size = %v, %v; want 15, true", size, ok)
	}
	if _, ok := shrinkToFit(20, 10, -3, func(float64) bool { return false }); ok {
		t.Error("never fitting must report false")
	}
}

func TestPowerToughnessNeedsBoth(t *testing.T) {
	count := func(p, tough string) int {
		c := edgeBase()
		c.Power, c.Toughness = p, tough
		texts, err := buildTexts(c, options{}, frameSpec{Frame: "g"}, false)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, ft := range texts {
			if ft.style.box == ptBox {
				n++
			}
		}
		return n
	}
	for _, tc := range []struct {
		p, t string
		want int
	}{{"2", "2", 1}, {"2", "", 0}, {"", "2", 0}, {"", "", 0}} {
		if got := count(tc.p, tc.t); got != tc.want {
			t.Errorf("P/T %q/%q: %d fields, want %d", tc.p, tc.t, got, tc.want)
		}
	}
}

func TestBasicLandSymbol(t *testing.T) {
	tests := []struct {
		typeLine string
		want     string
		ok       bool
	}{
		{"Basic Land \u2014 Forest", "g", true},
		{"Basic Land \u2014 Plains", "w", true},
		{"Basic Land \u2014 Island", "u", true},
		{"Basic Land \u2014 Swamp", "b", true},
		{"Basic Land \u2014 Mountain", "r", true},
		{"Basic Snow Land \u2014 Forest", "g", true},
		{"Basic Land \u2014 Wastes", "c", true},
		{"Basic Land", "c", true},
		{"Basic Snow Land", "c", true},
		{"Basic Land - Forest", "g", true},
		{"Basic Land -- Forest", "g", true},
		{"Snow Land", "", false},
		{"Legendary Land", "", false},
		{"Land \u2014 Forest", "", false},
		{"Land \u2014 Forest Plains", "", false},
		{"Basic Land \u2014 Forest Plains", "", false},
		{"Land", "", false},
		{"Creature \u2014 Forest", "", false},
	}
	for _, tc := range tests {
		got, ok := basicLandSymbol(tc.typeLine)
		if got != tc.want || ok != tc.ok {
			t.Errorf("basicLandSymbol(%q) = %q, %v; want %q, %v", tc.typeLine, got, ok, tc.want, tc.ok)
		}
	}
	if f := basicSymbolFile("g", true); f != "old/oldg" {
		t.Errorf("old file = %q", f)
	}
	if f := basicSymbolFile("c", true); f != "c" {
		t.Errorf("wastes file = %q, want modern", f)
	}
}

func TestBasicLandDrawsNoText(t *testing.T) {
	c := fixtures[6].card
	texts, err := buildTexts(c, options{}, frameSpec{Frame: "l"}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, ft := range texts {
		if ft.style.box == rulesBox {
			t.Error("basic land must have no rules text field")
		}
	}
	img, err := Render(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The big symbol changes the watermark area compared to an empty non-basic land.
	empty := c
	empty.TypeLine, empty.OracleText = "Land", ""
	plain, err := Render(empty, nil)
	if err != nil {
		t.Fatal(err)
	}
	b := basicWatermarkBox.px(cardPxW, cardPxH)
	bx, by := bleedPx(cardPxW, cardPxH)
	cx, cy := bx+int(b.x+b.w/2), by+int(b.y+b.h/2)
	differs := false
	for dy := -40; dy <= 40 && !differs; dy += 8 {
		for dx := -40; dx <= 40; dx += 8 {
			if img.RGBAAt(cx+dx, cy+dy) != plain.RGBAAt(cx+dx, cy+dy) {
				differs = true
				break
			}
		}
	}
	if !differs {
		t.Error("watermark center is empty")
	}
	// A non-basic land keeps its rules text.
	c.TypeLine = "Land"
	texts, _ = buildTexts(c, options{}, frameSpec{Frame: "l"}, false)
	found := false
	for _, ft := range texts {
		found = found || ft.style.box == rulesBox
	}
	if !found {
		t.Error("non-basic land lost its rules text")
	}
}

func TestDarkTextOnWhite(t *testing.T) {
	fieldColors := func(card Card, o options) []string {
		spec, err := selectFrame(card)
		if err != nil {
			t.Fatal(err)
		}
		_, isBasic := basicLandSymbol(card.TypeLine)
		texts, err := buildTexts(card, o, spec, isBasic)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, ft := range texts {
			if ft.style.box == rulesBox || ft.style.box == manaBox {
				continue
			}
			c := ft.style.color.(interface{ RGBA() (r, g, b, a uint32) })
			r, _, _, _ := c.RGBA()
			shadow := ft.style.shadowX != 0 || ft.style.shadowY != 0
			switch {
			case r == 0 && !shadow:
				out = append(out, "black")
			case r != 0 && shadow:
				out = append(out, "white")
			default:
				out = append(out, "mixed")
			}
		}
		return out
	}
	all := func(got []string, want string) bool {
		for _, g := range got {
			if g != want {
				return false
			}
		}
		return len(got) > 0
	}
	white := fixtures[1].card // Serra Angel
	if got := fieldColors(white, options{}); !all(got, "white") {
		t.Errorf("default white card = %v", got)
	}
	if got := fieldColors(white, options{darkTextOnWhite: true}); !all(got, "black") {
		t.Errorf("dark white card = %v", got)
	}
	green := fixtures[0].card
	if got := fieldColors(green, options{darkTextOnWhite: true}); !all(got, "white") {
		t.Errorf("dark option must not touch green cards: %v", got)
	}
}

func TestTapSymbolStyle(t *testing.T) {
	old := newEnvForTest(t, false)
	if got := old.symbolFile("t"); got != "oldtap" {
		t.Errorf("default tap = %q", got)
	}
	modern := newEnvForTest(t, true)
	if got := modern.symbolFile("t"); got != "t" {
		t.Errorf("modern tap = %q", got)
	}
	if got := old.symbolFile("g"); got != "g" {
		t.Errorf("colored symbol changed: %q", got)
	}
	a, err := Render(fixtures[0].card, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Render(fixtures[0].card, nil, WithModernTapSymbol())
	if err != nil {
		t.Fatal(err)
	}
	if compareImages(a, b, 0) == 0 {
		t.Error("WithModernTapSymbol did not change the image")
	}
}

func newEnvForTest(t *testing.T, modern bool) *env {
	t.Helper()
	e, err := newEnv(newAssets(), cardPxW, cardPxH, modern)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestOnceCacheComputesOncePerKey(t *testing.T) {
	var c onceCache[int, int]
	var calls atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := c.get(i%2, func() (int, error) {
				calls.Add(1)
				return 7, nil
			})
			if err != nil || v != 7 {
				t.Errorf("get = %d, %v", v, err)
			}
		}()
	}
	wg.Wait()
	if n := calls.Load(); n != 2 {
		t.Errorf("computed %d times, want 2 (once per key)", n)
	}
}

func TestOldSymbolsHaveGlyphHole(t *testing.T) {
	for _, k := range []string{"w", "u", "b", "r", "g"} {
		img, err := symbolImage("old/old"+k, 120, 120)
		if err != nil {
			t.Fatal(err)
		}
		if img.RGBAAt(0, 0).A != 0 {
			t.Errorf("old %s: corner must be transparent", k)
		}
		ring := img.RGBAAt(8, 60)
		if ring.A != 255 {
			t.Errorf("old %s: ring pixel = %v, want opaque", k, ring)
		}
		diff := 0
		for y := 20; y < 100; y++ {
			for x := 20; x < 100; x++ {
				c := img.RGBAAt(x, y)
				if c.A == 255 && absInt(int(c.R)-int(ring.R)) > 100 {
					diff++
				}
			}
		}
		if diff < 200 {
			t.Errorf("old %s: only %d glyph pixels contrast with the ring, the glyph hole is missing", k, diff)
		}
	}
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestFontsParsedOncePerAssets(t *testing.T) {
	a := newAssets()
	f1, err := a.fonts()
	if err != nil {
		t.Fatal(err)
	}
	f2, _ := a.fonts()
	if f1[fontGoudy] != f2[fontGoudy] {
		t.Error("fonts re-parsed")
	}
}

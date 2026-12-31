package render

import (
	"image"
	"testing"
)

// fakeMeasure: words are 10 px per rune, spaces 5, symbols 20, independent of size.
func fakeMeasure(seg segment, _ float64) float64 {
	switch seg.Kind {
	case segSpace:
		return 5
	case segSymbol:
		return 20
	}
	return 10 * float64(len([]rune(seg.Text)))
}

func para(gap gapKind, words ...string) paragraph {
	p := paragraph{Gap: gap}
	for i, w := range words {
		if i > 0 {
			p.Segs = append(p.Segs, segment{Kind: segSpace, Text: " "})
		}
		p.Segs = append(p.Segs, segment{Kind: segWord, Text: w})
	}
	return p
}

func lineTexts(l line) []string {
	var out []string
	for _, it := range l.Items {
		if it.Seg.Kind == segWord {
			out = append(out, it.Seg.Text)
		}
	}
	return out
}

func TestLayoutTextWrap(t *testing.T) {
	// "aaaa bbbb cccc" = 40 + 5 + 40 + 5 + 40. Width 90 fits two words per line.
	res := layoutText([]paragraph{para(gapNone, "aaaa", "bbbb", "cccc")},
		layoutParams{Width: 90, Size: 10}, fakeMeasure)
	if !res.Fits {
		t.Fatal("should fit")
	}
	if len(res.Lines) != 2 {
		t.Fatalf("lines = %d, want 2", len(res.Lines))
	}
	if got := lineTexts(res.Lines[0]); len(got) != 2 || got[0] != "aaaa" || got[1] != "bbbb" {
		t.Errorf("line 0 = %v", got)
	}
	if res.Lines[0].Width != 85 {
		t.Errorf("line 0 width = %v, want 85 (no trailing space)", res.Lines[0].Width)
	}
	if res.Lines[1].Y != 10 || res.Height != 20 {
		t.Errorf("line 1 y = %v, height = %v", res.Lines[1].Y, res.Height)
	}
	if first := res.Lines[1].Items[0]; first.Seg.Kind != segWord || first.X != 0 {
		t.Errorf("wrapped line must start with a word at x=0, got %+v", first)
	}
}

func TestLayoutTextGaps(t *testing.T) {
	tests := []struct {
		name       string
		gap        gapKind
		wantSecond float64
	}{
		{"none", gapNone, 10},
		{"paragraph", gapParagraph, 10 + 3.5},
		{"flavor", gapFlavor, 10 + (10 - 2)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := layoutText([]paragraph{para(tc.gap, "a"), para(gapParagraph, "b")},
				layoutParams{Width: 100, Size: 10, FlavorUp: 2}, fakeMeasure)
			if len(res.Lines) != 2 || res.Lines[1].Y != tc.wantSecond {
				t.Fatalf("lines = %+v, want second at y=%v", res.Lines, tc.wantSecond)
			}
			// The gap after the last paragraph is ignored.
			if want := tc.wantSecond + 10; res.Height != want {
				t.Errorf("height = %v, want %v", res.Height, want)
			}
		})
	}
}

func TestLayoutTextFits(t *testing.T) {
	paras := []paragraph{para(gapNone, "aaaa", "bbbb", "cccc")}
	tests := []struct {
		name string
		p    layoutParams
		want bool
	}{
		{"fits height", layoutParams{Width: 90, Size: 10, MaxHeight: 20}, true},
		{"too high", layoutParams{Width: 90, Size: 10, MaxHeight: 19}, false},
		{"no wrap overflows", layoutParams{Width: 90, Size: 10, NoWrap: true}, false},
		{"no wrap fits", layoutParams{Width: 130, Size: 10, NoWrap: true}, true},
		{"word wider than box", layoutParams{Width: 30, Size: 10}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := layoutText(paras, tc.p, fakeMeasure).Fits; got != tc.want {
				t.Errorf("Fits = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestLayoutTextSymbolsAndEmpty(t *testing.T) {
	p := paragraph{Segs: []segment{
		{Kind: segSymbol, Symbol: "t"},
		{Kind: segWord, Text: ":"},
		{Kind: segSpace, Text: " "},
	}}
	res := layoutText([]paragraph{p}, layoutParams{Width: 100, Size: 10}, fakeMeasure)
	if len(res.Lines) != 1 || res.Lines[0].Width != 30 {
		t.Errorf("lines = %+v", res.Lines)
	}
	if res := layoutText(nil, layoutParams{Width: 100, Size: 10}, fakeMeasure); !res.Fits || len(res.Lines) != 0 {
		t.Errorf("empty layout = %+v", res)
	}
}

func TestShrinkToFit(t *testing.T) {
	tests := []struct {
		name        string
		limit       float64
		wantSize    float64
		wantOK      bool
		start, min_ float64
		step        float64
	}{
		{"fits immediately", 100, 50, true, 50, 8, 1},
		{"shrinks", 30.5, 30, true, 50, 8, 1},
		{"never fits", 5, 8, false, 50, 8, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			size, ok := shrinkToFit(tc.start, tc.min_, tc.step, func(s float64) bool { return s <= tc.limit })
			if size != tc.wantSize || ok != tc.wantOK {
				t.Errorf("got %v, %v; want %v, %v", size, ok, tc.wantSize, tc.wantOK)
			}
		})
	}
}

func TestBleedPx(t *testing.T) {
	tests := []struct {
		w, h   int
		bx, by int
	}{
		{1500, 2100, 72, 72},
		{750, 1050, 36, 36},
		{2010, 2814, 96, 96},
	}
	for _, tc := range tests {
		bx, by := bleedPx(tc.w, tc.h)
		if bx != tc.bx || by != tc.by {
			t.Errorf("bleedPx(%d,%d) = %d,%d; want %d,%d", tc.w, tc.h, bx, by, tc.bx, tc.by)
		}
	}
	if got := DPI(1500); got != 600 {
		t.Errorf("DPI(1500) = %v, want 600", got)
	}
}

func TestCoverRect(t *testing.T) {
	tests := []struct {
		name           string
		sw, sh, dw, dh int
		want           image.Rectangle
	}{
		{"same aspect", 400, 200, 200, 100, image.Rect(0, 0, 400, 200)},
		{"wider source crops sides", 800, 600, 100, 100, image.Rect(100, 0, 700, 600)},
		{"taller source crops top and bottom", 600, 800, 100, 100, image.Rect(0, 100, 600, 700)},
		{"art box", 1000, 1000, 1150, 930, image.Rect(0, 95, 1000, 904)},
		{"empty", 0, 0, 10, 10, image.Rectangle{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := coverRect(tc.sw, tc.sh, tc.dw, tc.dh)
			if got != tc.want {
				t.Errorf("coverRect = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRightHalfRamp(t *testing.T) {
	r := rightHalfRamp(1000)
	if r[0] != 0 || r[399] != 0 || r[999] != 255 || r[600] != 255 {
		t.Errorf("ramp ends wrong: %d %d %d %d", r[0], r[399], r[600], r[999])
	}
	if r[500] < 120 || r[500] > 135 {
		t.Errorf("ramp middle = %d, want ~128", r[500])
	}
}

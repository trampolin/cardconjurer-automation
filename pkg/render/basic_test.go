package render

import (
	"image"
	"math"
	"testing"
)

var basicTestCards = []struct {
	sym  string
	card Card
}{
	{"w", Card{Name: "Plains", TypeLine: "Basic Land \u2014 Plains", ColorIdentity: []string{"W"}, Artist: "A"}},
	{"u", Card{Name: "Island", TypeLine: "Basic Land \u2014 Island", ColorIdentity: []string{"U"}, Artist: "A"}},
	{"b", Card{Name: "Swamp", TypeLine: "Basic Land \u2014 Swamp", ColorIdentity: []string{"B"}, Artist: "A"}},
	{"r", Card{Name: "Mountain", TypeLine: "Basic Land \u2014 Mountain", ColorIdentity: []string{"R"}, Artist: "A"}},
	{"g", Card{Name: "Forest", TypeLine: "Basic Land \u2014 Forest", ColorIdentity: []string{"G"}, Artist: "A"}},
	{"c", Card{Name: "Wastes", TypeLine: "Basic Land", Artist: "A"}},
}

// glyphPlacement returns the mask and its top-left position in the bleed-less card.
func glyphPlacement(t *testing.T, r *Renderer, sym string) (*image.Alpha, image.Point) {
	t.Helper()
	m, err := r.a.glyph(sym, int(math.Round(basicGlyphFitW*cardPxW)), int(math.Round(basicGlyphFitH*cardPxH)))
	if err != nil {
		t.Fatal(err)
	}
	b := rulesBox.px(cardPxW, cardPxH)
	return m, image.Pt(int(math.Round(b.x+(b.w-float64(m.Rect.Dx()))/2)), int(math.Round(b.y+(b.h-float64(m.Rect.Dy()))/2)))
}

func maskAt(m *image.Alpha, x, y int) uint8 {
	if !image.Pt(x, y).In(m.Rect) {
		return 0
	}
	return m.AlphaAt(x, y).A
}

func lum(c [4]uint8) int { return int(c[0]) + int(c[1]) + int(c[2]) }

func TestBasicGlyphHasNoCircleAndIsFilled(t *testing.T) {
	r := New()
	for _, tc := range basicTestCards {
		t.Run(tc.sym, func(t *testing.T) {
			m, org := glyphPlacement(t, r, tc.sym)
			// Size: fits 0.28 x 0.20 of the card and touches at least one of the limits.
			maxW, maxH := int(math.Round(basicGlyphFitW*cardPxW)), int(math.Round(basicGlyphFitH*cardPxH))
			if m.Rect.Dx() > maxW || m.Rect.Dy() > maxH || (m.Rect.Dx() < maxW-1 && m.Rect.Dy() < maxH-1) {
				t.Errorf("glyph %v does not fit %dx%d tightly", m.Rect, maxW, maxH)
			}
			// The Wastes glyph is a curved diamond with an inner cut-out; its edges reach
			// close to the box corners, so only check the corners for the other symbols.
			if tc.sym != "c" {
				if maskAt(m, 0, 0) != 0 || maskAt(m, m.Rect.Dx()-1, 0) != 0 ||
					maskAt(m, 0, m.Rect.Dy()-1) != 0 || maskAt(m, m.Rect.Dx()-1, m.Rect.Dy()-1) != 0 {
					t.Error("glyph box corners are covered: a circle seems to be drawn")
				}
			}
			// The mask must not be a disc: coverage well below the bounding box area.
			sum := 0
			for _, a := range m.Pix {
				sum += int(a)
			}
			if frac := float64(sum) / 255 / float64(m.Rect.Dx()*m.Rect.Dy()); frac > 0.8 {
				t.Errorf("glyph covers %.2f of its box", frac)
			}
			img := mustRender(t, r, tc.card)
			bx, by := bleedPx(cardPxW, cardPxH)
			want := basicGlyphColors[tc.sym]
			n := 0
			for y := 0; y < m.Rect.Dy(); y += 3 {
				for x := 0; x < m.Rect.Dx(); x += 3 {
					if m.AlphaAt(x, y).A != 255 {
						continue
					}
					n++
					got := img.RGBAAt(bx+org.X+x, by+org.Y+y)
					if got.R != want.R || got.G != want.G || got.B != want.B {
						t.Fatalf("pixel (%d,%d) = %v, want fill %v", x, y, got, want)
					}
				}
			}
			if n < 500 {
				t.Errorf("only %d opaque glyph samples", n)
			}
		})
	}
}

func TestBasicGlyphEmboss(t *testing.T) {
	r := New()
	off := int(math.Round(basicEmbossOffset * cardPxW))
	for _, tc := range basicTestCards {
		t.Run(tc.sym, func(t *testing.T) {
			m, org := glyphPlacement(t, r, tc.sym)
			img := mustRender(t, r, tc.card)
			plainCard := tc.card
			plainCard.TypeLine = "Land"
			plain := mustRender(t, r, plainCard)
			{
				bx, by := bleedPx(cardPxW, cardPxH)
				lighter, darker := 0, 0
				for y := -off; y < m.Rect.Dy()+off; y++ {
					for x := -off; x < m.Rect.Dx()+off; x++ {
						if maskAt(m, x, y) != 0 {
							continue
						}
						hl := maskAt(m, x+off, y+off) == 255 && maskAt(m, x-off, y-off) == 0
						sh := maskAt(m, x-off, y-off) == 255 && maskAt(m, x+off, y+off) == 0
						if !hl && !sh {
							continue
						}
						px, py := bx+org.X+x, by+org.Y+y
						a, b := img.RGBAAt(px, py), plain.RGBAAt(px, py)
						d := lum([4]uint8{a.R, a.G, a.B}) - lum([4]uint8{b.R, b.G, b.B})
						switch {
						case hl && d > 20:
							lighter++
						case sh && d < -20:
							darker++
						case hl:
							t.Fatalf("highlight pixel (%d,%d) not lighter: %v vs %v", x, y, a, b)
						default:
							t.Fatalf("shadow pixel (%d,%d) not darker: %v vs %v", x, y, a, b)
						}
					}
				}
				if lighter < 500 || darker < 500 {
					t.Errorf("emboss too small: %d lighter, %d darker pixels", lighter, darker)
				}
			}
		})
	}
}

func TestStripCircle(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{"self-closing", `<svg><circle cx="1" r="2"/><path d="M0 0"/></svg>`, `<svg><path d="M0 0"/></svg>`, false},
		{"no circle", `<svg><path d="M0 0"/></svg>`, "", true},
		{"non-self-closing circle", `<svg><circle cx="1" r="2"></circle><path d="M0 0"/></svg>`, "", true},
		{"ellipse left", `<svg><circle r="2"/><ellipse rx="1"/></svg>`, "", true},
		{"second circle left", `<svg><circle r="2"/><circle r="3"></circle></svg>`, "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := stripCircle(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestBasicGlyphColorsComplete(t *testing.T) {
	for _, sym := range basicLandSymbols {
		if _, ok := basicGlyphColors[sym]; !ok {
			t.Errorf("no glyph color for %q", sym)
		}
	}
}

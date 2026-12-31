package render

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

// diffBounds returns the bounding box of all pixels that differ between a and b.
func diffBounds(a, b *image.RGBA) (r image.Rectangle, n int) {
	bd := a.Bounds()
	r = image.Rectangle{Min: bd.Max, Max: bd.Min}
	for y := bd.Min.Y; y < bd.Max.Y; y++ {
		for x := bd.Min.X; x < bd.Max.X; x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				n++
				r.Min.X, r.Min.Y = min(r.Min.X, x), min(r.Min.Y, y)
				r.Max.X, r.Max.Y = max(r.Max.X, x+1), max(r.Max.Y, y+1)
			}
		}
	}
	return r, n
}

// Long loyalty values change nothing outside the starting loyalty shield (plus its
// bevel and drop shadow), which stays inside the card.
func TestLoyaltyStaysInsideShield(t *testing.T) {
	r := New()
	bx, by := bleedPx(cardPxW, cardPxH)
	cx, cy := pwLoyaltyCenter(cardPxW, cardPxH)
	w, h := pwLoyaltyShieldW*cardPxW, pwLoyaltyShieldH*cardPxH
	box := image.Rect(int(cx-w/2)-3+bx, int(cy-h/2)-3+by, int(cx+w/2)+8+bx, int(cy+h/2)+8+by)
	card := image.Rect(bx, by, bx+cardPxW, by+cardPxH)
	if !box.In(card) {
		t.Fatalf("loyalty shield box %v not inside card %v", box, card)
	}
	base := pwJace
	base.Loyalty = "4"
	ref, err := r.Render(base, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, loy := range []string{"0", "X", "*", "100", "\u221212", "+X", "20202020202020202020", strings.Repeat("W", 20)} {
		c := base
		c.Loyalty = loy
		img, err := r.Render(c, nil)
		if err != nil {
			t.Fatalf("%q: %v", loy, err)
		}
		d, n := diffBounds(ref, img)
		if n == 0 {
			continue
		}
		if !d.In(box) {
			t.Errorf("loyalty %q: ink at %v outside shield box %v", loy, d, box)
		}
	}
}

// Long costs change nothing outside the ability shield column, and the shields never
// reach the art box.
func TestCostsStayInsideShield(t *testing.T) {
	r := New()
	bx, by := bleedPx(cardPxW, cardPxH)
	w, h := pwCostShieldW*cardPxW, pwCostShieldH*cardPxH
	cx := pwCostX * cardPxW
	art := artBox.rect(cardPxW, cardPxH).Add(image.Pt(bx, by))
	for _, cost := range []string{"+X", "\u2212X", "+10", "\u221210", "+100", "\u221212", "0", "+99999"} {
		mk := func(c string) Card {
			card := pwJace
			card.OracleText = c + ": Do something."
			return card
		}
		ref, err := r.Render(mk("+1"), nil)
		if err != nil {
			t.Fatal(err)
		}
		img, err := r.Render(mk(cost), nil)
		if err != nil {
			t.Fatalf("%q: %v", cost, err)
		}
		d, n := diffBounds(ref, img)
		if n == 0 {
			continue
		}
		xr := image.Rect(int(cx-w/2)-3+bx, 0, int(cx+w/2)+8+bx, 1<<20)
		if d.Min.X < xr.Min.X || d.Max.X > xr.Max.X {
			t.Errorf("cost %q: ink x-range %v outside shield column %v", cost, d, xr)
		}
		if d.Overlaps(art) {
			t.Errorf("cost %q: ink %v overlaps art box %v", cost, d, art)
		}
		if h <= 0 || !d.In(image.Rect(bx, by, bx+cardPxW, by+cardPxH)) {
			t.Errorf("cost %q: ink %v outside card", cost, d)
		}
	}
}

// Shield interiors are opaque for every plane shape, even on a transparent target.
func TestDrawShieldOpaqueInterior(t *testing.T) {
	for _, shape := range []pwShape{pwShapeNeutral, pwShapePlus, pwShapeMinus} {
		dst := image.NewRGBA(image.Rect(0, 0, 400, 300))
		tex := flatTex(900, 1700, color.RGBA{120, 130, 140, 255})
		cx, cy, w, h := 200.0, 150.0, 147.0, 100.8
		drawShield(dst, tex, shape, cx, cy, w, h)
		poly := pwPolygon(shape, cx, cy, w-2*pwOutlinePx, h-2*pwOutlinePx)
		cnt := 0
		for y := 0; y < 300; y++ {
			for x := 0; x < 400; x++ {
				if pwCoverage(poly, float64(x), float64(y)) == 1 {
					cnt++
					if a := dst.RGBAAt(x, y).A; a != 255 {
						t.Fatalf("shape %d: alpha %d at %d,%d inside shield", shape, a, x, y)
					}
				}
			}
		}
		if cnt == 0 {
			t.Errorf("shape %d: empty interior", shape)
		}
	}
}

// Every frame color renders a planeswalker, with and without the dark-text option.
func TestPlaneswalkerAllFrameColors(t *testing.T) {
	r := New()
	cols := map[string][]string{
		"W": {"W"}, "U": {"U"}, "B": {"B"}, "R": {"R"}, "G": {"G"},
		"gold": {"W", "U"}, "colorless": nil,
	}
	for name, c := range cols {
		for _, opts := range [][]Option{nil, {WithDarkTextOnWhite()}} {
			card := pwJace
			card.Colors = c
			card.ColorIdentity = c
			if name == "colorless" {
				card.TypeLine = "Legendary Artifact Planeswalker \u2014 Jace"
			}
			img, err := r.Render(card, nil, opts...)
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			// The starting loyalty shield center must be opaque and not black.
			bx, by := bleedPx(cardPxW, cardPxH)
			cx, cy := pwLoyaltyCenter(cardPxW, cardPxH)
			px := img.RGBAAt(int(cx)+bx-40, int(cy)+by)
			if px.A != 255 {
				t.Errorf("%s: alpha %d", name, px.A)
			}
		}
	}
}

func TestPlaneswalkerConcurrentShields(t *testing.T) {
	r := New()
	done := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() {
			c := pwJace
			c.Loyalty = []string{"4", "X", "100", "\u221212"}[i%4]
			_, err := r.Render(c, nil)
			done <- err
		}()
	}
	for i := 0; i < 8; i++ {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

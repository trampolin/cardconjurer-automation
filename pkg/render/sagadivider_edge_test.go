package render

import (
	"math"
	"testing"
)

// The blade edge never moves right going down and has no jump at its breakpoints.
func TestSagaBladeEdgeMonotoneContinuous(t *testing.T) {
	prev := sagaBladeEdge(0)
	for i := 1; i <= 20000; i++ {
		y := float64(i) / 20000
		cur := sagaBladeEdge(y)
		if cur > prev+1e-12 {
			t.Fatalf("edge grows at y=%.5f: %.6f -> %.6f", y, prev, cur)
		}
		if prev-cur > 0.001 { // steepest slope is ~0.0027 per 1/1000 of H... jumps would be larger per step
			t.Fatalf("jump at y=%.5f: %.6f -> %.6f", y, prev, cur)
		}
		prev = cur
	}
	for _, y := range []float64{sagaBladeY0, sagaBladeY1, sagaBladeY2, sagaBladeY3} {
		l, r := sagaBladeEdge(y-1e-9), sagaBladeEdge(y+1e-9)
		if math.Abs(l-r) > 1e-6 {
			t.Errorf("discontinuity at breakpoint %.5f: %.8f vs %.8f", y, l, r)
		}
	}
}

// The divider start never touches the measured blade, also for a top pushed down by a
// grown reminder or any top over the whole text box.
func TestSagaDividerX0NeverOnBlade(t *testing.T) {
	edges := bannerRightEdges(t)
	th := max(1, int(math.Round(sagaDividerH*cardPxH)))
	for y := 209; y+th < 1735; y++ {
		x0 := sagaDividerX0(y, th, cardPxW, cardPxH)
		for r := y; r < y+th; r++ {
			if x0 <= edges[r] {
				t.Fatalf("top %d row %d: x0 %d on or left of blade %d", y, r, x0, edges[r])
			}
		}
		if x0 >= int(math.Round(sagaDividerRight*cardPxW)) {
			t.Fatalf("top %d: x0 %d not left of the right end", y, x0)
		}
	}
}

// Other output sizes scale by fractions.
func TestSagaDividerX0Scales(t *testing.T) {
	for _, s := range [][2]int{{750, 1050}, {3000, 4200}} {
		w, h := s[0], s[1]
		for _, f := range []float64{0.15, 0.3, 0.5, 0.7, 0.8} {
			y := int(f * float64(h))
			got := float64(sagaDividerX0(y, 3, w, h)) / float64(w)
			want := float64(sagaDividerX0(int(f*cardPxH), 3, cardPxW, cardPxH)) / cardPxW
			if math.Abs(got-want) > 0.004 {
				t.Errorf("%dx%d f=%.2f: fraction %.4f, at 1500: %.4f", w, h, f, got, want)
			}
		}
	}
}

// In a rendered saga the divider touches the blade without covering it.
func TestSagaRenderedDividerTouchesBlade(t *testing.T) {
	r := New()
	img := mustRender(t, r, sagaHistory)
	bx, by := bleedPx(cardPxW, cardPxH)
	frame, err := r.a.frame("saga/w", cardPxW, cardPxH)
	if err != nil {
		t.Fatal(err)
	}
	body, plan := solveSaga(t, sagaHistory)
	_ = body
	th := max(1, int(math.Round(sagaDividerH*cardPxH)))
	lum := func(p []uint8) int { return int(p[0]) + int(p[1]) + int(p[2]) }
	for i, top := range plan.tops {
		y := int(math.Round(top)) - th/2 + th/2
		x0 := sagaDividerX0(int(math.Round(top))-th/2, th, cardPxW, cardPxH)
		out := func(x int) []uint8 { return img.Pix[img.PixOffset(x+bx, y+by):] }
		fr := func(x int) []uint8 { return frame.Pix[frame.PixOffset(x, y):] }
		for dx := -6; dx < 0; dx++ {
			a, b := out(x0+dx), fr(x0+dx)
			if lum(a) != lum(b) {
				t.Errorf("divider %d: blade pixel x=%d changed", i, x0+dx)
			}
		}
		if lum(out(x0+20)) >= lum(fr(x0+20)) {
			t.Errorf("divider %d: no divider at x=%d", i, x0+20)
		}
		if lum(out(x0)) >= lum(fr(x0)) {
			t.Errorf("divider %d: divider does not start at x0=%d", i, x0)
		}
	}
}

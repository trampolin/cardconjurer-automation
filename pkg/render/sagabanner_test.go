package render

import (
	"image"
	"math"
	"testing"
)

// bannerRightEdges measures the right edge of the sword banner per row from the saga
// frames: the rightmost pixel left of x 260 that is dark in at least 7 of the 9 frames
// (outline) or that all frames share with saga/w and that is golden (gold edge). The
// text box texture and the banner body differ per color, so they do not count. Above the
// banner's curve the result is the text box outline at x 119. The result is one x per
// row (pixels), 0 when the row has none.
func bannerRightEdges(t *testing.T) []int {
	t.Helper()
	a := newAssets()
	var frames []*image.RGBA
	for _, f := range []string{"w", "u", "b", "r", "g", "m", "l", "a", "c"} {
		m, err := a.frame("saga/"+f, cardPxW, cardPxH)
		if err != nil {
			t.Fatal(err)
		}
		frames = append(frames, m)
	}
	edges := make([]int, cardPxH)
	for y := 0; y < cardPxH; y++ {
		for x := 259; x >= 100; x-- {
			n := 0
			for _, f := range frames {
				if isDark(f, x, y) {
					n++
				}
			}
			shared := true
			for _, f := range frames[1:] {
				if !pxClose(frames[0], f, x, y, 2) {
					shared = false
					break
				}
			}
			if p := frames[0].Pix[frames[0].PixOffset(x, y):]; n >= 7 || (shared && int(p[0])-int(p[2]) >= 40) {
				edges[y] = x
				break
			}
		}
	}
	return edges
}

// The free boundary constant must match the measured banner: above it the banner stays
// clear of the reminder column, and the chapter column is clear of it everywhere.
func TestSagaBannerFreeY(t *testing.T) {
	e := bannerRightEdges(t)
	col := float64(sagaReminderBox.x * cardPxW)
	for y := 209; float64(y) < sagaBannerFreeY*cardPxH; y++ { // from the text box top
		if e[y] >= int(col) {
			t.Fatalf("row %d: banner edge %d reaches the reminder column %.0f", y, e[y], col)
		}
	}
	chap := sagaChapterX * cardPxW
	for y := 209; y < 1765; y++ { // text box rows
		if float64(e[y]) >= chap-10 {
			t.Fatalf("row %d: banner edge %d reaches the chapter column %.0f", y, e[y], chap)
		}
	}
}

// No reminder line box may overlap the banner, also when a long reminder grows the area.
func TestSagaReminderClearsBanner(t *testing.T) {
	edges := bannerRightEdges(t)
	long := sagaElderDragonWar
	long.OracleText += "\nFlying\nIndestructible\nWhenever this Saga becomes the target of a spell or ability an opponent controls, that player loses two life and you gain two life."
	for _, c := range []Card{sagaGreatestShow, sagaKnights, sagaHistory, sagaElderDragonWar, long} {
		t.Run(c.Name, func(t *testing.T) {
			body, plan := solveSaga(t, c)
			if len(body.reminder) == 0 {
				t.Fatal("no reminder")
			}
			for _, ln := range plan.remLay.Lines {
				if len(ln.Items) == 0 {
					continue
				}
				left := plan.remX + ln.Items[0].X
				top := plan.remY + ln.Y
				for y := int(top); y < int(top+plan.remSize) && y < cardPxH; y++ {
					if float64(edges[y]) >= left {
						t.Fatalf("line at y %.0f (x %.0f) overlaps the banner edge %d at row %d", top, left, edges[y], y)
					}
				}
			}
		})
	}
}

// All reminder lines share one left x: the reminder column when the block fits above the
// banner's curve, the chapter text column when it does not.
func TestSagaReminderOneColumn(t *testing.T) {
	tests := []struct {
		name string
		card Card
		want float64
	}{
		{"fits above the curve", sagaHistory, sagaReminderBox.x * cardPxW},
		{"too long for the wide column", sagaGreatestShow, sagaChapterX * cardPxW},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, plan := solveSaga(t, tc.card)
			if len(plan.remLay.Lines) < 2 {
				t.Fatalf("lines = %d, want several", len(plan.remLay.Lines))
			}
			if math.Abs(plan.remX-tc.want) > 1e-6 {
				t.Errorf("reminder x = %.2f, want %.2f", plan.remX, tc.want)
			}
			for _, ln := range plan.remLay.Lines {
				if len(ln.Items) > 0 && ln.Items[0].X != 0 {
					t.Errorf("line at %.0f starts at offset %.1f, want 0", ln.Y, ln.Items[0].X)
				}
			}
		})
	}
}

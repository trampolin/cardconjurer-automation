package render

import (
	"errors"
	"image"
	"math"
	"sync"
	"testing"
)

// markerScene renders c and returns the card image and the saga title offset in pixels.
func markerScene(t *testing.T, c Card) (*image.RGBA, int) {
	t.Helper()
	img, err := New().Render(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	dy := 0
	if IsSaga(c.TypeLine) {
		dy = int(math.Round((sagaTitleY - titleBox.y) * cardPxH))
	}
	return img, dy
}

// fillRows returns, per row, the count of marker fill pixels left of the title box.
func fillRows(img *image.RGBA, dy int) map[int]int {
	bx, by := bleedPx(cardPxW, cardPxH)
	rows := map[int]int{}
	y0 := int(titleBox.y*cardPxH) + dy
	y1 := int((titleBox.y+titleBox.h)*cardPxH) + dy
	for y := y0; y < y1; y++ {
		for x := int(markerFrameX * cardPxW); x < int(titleBox.x*cardPxW); x++ {
			c := img.RGBAAt(bx+x, by+y)
			if c.R == markerFill.R && c.G == markerFill.G && c.B == markerFill.B {
				rows[y]++
			}
		}
	}
	return rows
}

// The widest fill row is near the bottom of a front marker and near the top of a back one.
func TestMarkerWidestRowOrientation(t *testing.T) {
	for _, tc := range []struct {
		name string
		card Card
	}{
		{"transform front", dfcDelverFront}, {"transform back", dfcDelverBack},
		{"modal front", mdfcShatterskullFront}, {"modal back", mdfcShatterskullBack},
		{"saga front", sagaFableFront}, {"saga back", sagaFableBack},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img, dy := markerScene(t, tc.card)
			rows := fillRows(img, dy)
			if len(rows) == 0 {
				t.Fatal("no marker")
			}
			lo, hi := 1<<30, -1
			widest, wy := -1, 0
			for y, n := range rows {
				lo, hi = min(lo, y), max(hi, y)
				if n > widest || (n == widest && ((tc.card.Face.Back && y < wy) || (!tc.card.Face.Back && y > wy))) {
					widest, wy = n, y
				}
			}
			mid := (lo + hi) / 2
			if tc.card.Face.Back && wy >= mid {
				t.Errorf("back: widest row %d is not in the top half (%d..%d)", wy, lo, hi)
			}
			if !tc.card.Face.Back && wy <= mid {
				t.Errorf("front: widest row %d is not in the bottom half (%d..%d)", wy, lo, hi)
			}
			// Tip row is narrow: at most a third of the widest row.
			tip := hi
			if !tc.card.Face.Back {
				tip = lo
			}
			if rows[tip]*3 > widest {
				t.Errorf("tip row %d has %d fill px, widest %d", tip, rows[tip], widest)
			}
		})
	}
}

// Right of the marker (from the title box start) the title area is pixel-identical to the
// same card without face data, for a normal and a saga face.
func TestMarkerTitleAreaIdenticalToSingle(t *testing.T) {
	for _, tc := range []struct {
		name string
		card Card
	}{
		{"transform front", dfcDelverFront},
		{"transform back with cost", func() Card { c := dfcDelverBack; c.ManaCost = "{2}{U}"; return c }()},
		{"saga front", sagaFableFront},
		{"saga back", sagaFableBack},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, dy := markerScene(t, tc.card)
			single := tc.card
			single.Face = Face{}
			b, _ := markerScene(t, single)
			bx, by := bleedPx(cardPxW, cardPxH)
			y0 := int(titleBox.y*cardPxH) + dy - 20
			y1 := int((titleBox.y+titleBox.h)*cardPxH) + dy + 20
			x0 := int(titleBox.x*cardPxW) - 2
			for y := y0; y < y1; y++ {
				for x := x0; x < cardPxW-80; x++ {
					if a.RGBAAt(bx+x, by+y) != b.RGBAAt(bx+x, by+y) {
						t.Fatalf("pixel (%d,%d) differs: %v vs %v", x, y, a.RGBAAt(bx+x, by+y), b.RGBAAt(bx+x, by+y))
					}
				}
			}
		})
	}
}

// Split halves and single-faced cards never show marker pixels anywhere on the card.
func TestNoMarkerPixelsOnSplitAndSingle(t *testing.T) {
	cards := []Card{splitFixtures[0].card, splitFixtures[2].card, dfcDelverFront}
	cards[2].Face = Face{}
	for i, c := range cards {
		var img *image.RGBA
		var err error
		if len(c.Halves) > 0 {
			img, err = New().Render(c, nil, WithSplitArt(nil, nil))
		} else {
			img, err = New().Render(c, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				p := img.RGBAAt(x, y)
				if p.R == markerFill.R && p.G == markerFill.G && p.B == markerFill.B {
					n++
				}
			}
		}
		// A marker has hundreds of fill pixels; stray exact matches (frame texture) are rare.
		if n > 20 {
			t.Errorf("card %d: %d pixels of the marker fill color", i, n)
		}
	}
}

// Wide first letters and a title shrunk by a wide cost keep the marker clear of the ink.
func TestMarkerClearOfWideFirstLetters(t *testing.T) {
	for _, tc := range []struct {
		name, title, cost string
		back              bool
	}{
		{"W front", "Wwwww Wolf", "", false},
		{"M back", "Mmmmm Mage", "", true},
		{"shrunk by cost", "Wandering Mountain Mastermind of the Wide Western Marches", "{7}{W}{U}{B}{R}{G}", true},
		{"shrunk front", "Wandering Mountain Mastermind of the Wide Western Marches", "{7}{W}{U}{B}{R}{G}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := dfcDelverFront
			c.Name, c.ManaCost = tc.title, tc.cost
			c.Face = Face{Kind: FaceTransform, Back: tc.back}
			img, _ := markerScene(t, c)
			box, _, _, ok := markerFillBox(img, 0)
			if !ok {
				t.Fatal("no marker")
			}
			if box.Min.X <= int(markerFrameX*cardPxW) {
				t.Errorf("marker starts at %d, inside the frame edge %.0f", box.Min.X, markerFrameX*cardPxW)
			}
			ink := firstTitleInk(img, 0)
			if ink < 0 {
				t.Fatal("no title ink")
			}
			if ink <= box.Max.X {
				t.Errorf("title ink at %d overlaps marker ending at %d", ink, box.Max.X)
			}
		})
	}
}

// A long back title with a big cost keeps the 0.012 W gap (no marker limit).
func TestBackTitleGapWithBigCost(t *testing.T) {
	c := dfcDelverBack
	c.Name = "Wandering Mountain Mastermind of the Wide Western Marches"
	c.ManaCost = "{5}{W}{U}{B}{R}{G}"
	right, costLeft := titleRightEdge(t, c)
	if right > costLeft-titleCostGap*cardPxW+1e-6 {
		t.Errorf("title right %.1f, cost left %.1f", right, costLeft)
	}
	if want := costLeft - titleCostGap*cardPxW; math.Abs(right-want) > 1e-6 && right < (titleBox.x+titleBox.w)*cardPxW-1e-6 {
		t.Errorf("limited title right %.2f, want exactly %.2f (no extra marker limit)", right, want)
	}
}

func TestBackOnFaceNoneInvalid(t *testing.T) {
	c := dfcDelverBack
	c.Face = Face{Kind: FaceNone, Back: true}
	if _, err := New().Render(c, nil); !errors.Is(err, ErrInvalidCard) {
		t.Errorf("err = %v, want ErrInvalidCard", err)
	}
}

// Concurrent renders of DFC faces on one Renderer are deterministic.
func TestMarkerConcurrentDeterministic(t *testing.T) {
	cards := []Card{dfcDelverFront, dfcDelverBack, mdfcShatterskullFront, mdfcEsikaBack, sagaFableFront}
	r := New()
	want := make([]*image.RGBA, len(cards))
	for i, c := range cards {
		img, err := r.Render(c, nil)
		if err != nil {
			t.Fatal(err)
		}
		want[i] = img
	}
	var wg sync.WaitGroup
	errs := make(chan string, 64)
	for g := 0; g < 3; g++ {
		for i := range cards {
			wg.Add(1)
			go func() {
				defer wg.Done()
				img, err := r.Render(cards[i], nil)
				if err != nil {
					errs <- err.Error()
					return
				}
				if string(img.Pix) != string(want[i].Pix) {
					errs <- "nondeterministic render of " + cards[i].Name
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

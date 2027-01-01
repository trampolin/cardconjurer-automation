package render

import (
	"errors"
	"image"
	"math"
	"testing"
)

// markerFillBox returns the bounding box (pixels of the card, bleed removed) of the marker's
// exact fill color and the fill width of its top and bottom halves, searching the title bar
// left of the title box. ok is false when no fill pixel is found.
func markerFillBox(img *image.RGBA, dy int) (box image.Rectangle, topW, botW int, ok bool) {
	bx, by := bleedPx(cardPxW, cardPxH)
	y0 := int(titleBox.y*cardPxH) + dy
	y1 := int((titleBox.y+titleBox.h)*cardPxH) + dy
	x0, x1 := int(markerFrameX*cardPxW), int(titleBox.x*cardPxW)
	box = image.Rectangle{Min: image.Pt(1<<30, 1<<30), Max: image.Pt(-1, -1)}
	var fill [][2]int
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := img.RGBAAt(bx+x, by+y)
			if c.R == markerFill.R && c.G == markerFill.G && c.B == markerFill.B {
				fill = append(fill, [2]int{x, y})
				box.Min.X, box.Min.Y = min(box.Min.X, x), min(box.Min.Y, y)
				box.Max.X, box.Max.Y = max(box.Max.X, x+1), max(box.Max.Y, y+1)
			}
		}
	}
	if len(fill) == 0 {
		return box, 0, 0, false
	}
	mid := (box.Min.Y + box.Max.Y) / 2
	// Count fill pixels per half: a triangle has more of them in its wide half.
	for _, p := range fill {
		if p[1] < mid {
			topW++
		} else {
			botW++
		}
	}
	return box, topW, botW, true
}

// firstTitleInk returns the x of the leftmost white title pixel right of the frame edge, or
// -1.
func firstTitleInk(img *image.RGBA, dy int) int {
	bx, by := bleedPx(cardPxW, cardPxH)
	y0 := int(titleBox.y*cardPxH) + dy
	y1 := int((titleBox.y+titleBox.h)*cardPxH) + dy
	for x := int(markerFrameX * cardPxW); x < cardPxW/2; x++ {
		for y := y0; y < y1; y++ {
			c := img.RGBAAt(bx+x, by+y)
			if c.R > 250 && c.G > 250 && c.B > 250 {
				return x
			}
		}
	}
	return -1
}

// Every DFC face draws the same triangle left of the title: up on the front, down on the
// back, centered between the frame edge and the title box start, clear of both.
func TestMarkerUpFrontDownBack(t *testing.T) {
	tests := []struct {
		name string
		card Card
	}{
		{"transform front", dfcDelverFront},
		{"transform back", dfcDelverBack},
		{"werewolf-like front", dfcHuntmasterFront},
		{"werewolf-like back", dfcHuntmasterBack},
		{"modal front", mdfcShatterskullFront},
		{"modal back", mdfcShatterskullBack},
		{"modal back with cost", mdfcEsikaBack},
		{"saga front", sagaFableFront},
		{"saga back", sagaFableBack},
	}
	r := New()
	var sizes []image.Point
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			img, err := r.Render(tc.card, nil)
			if err != nil {
				t.Fatal(err)
			}
			dy := 0
			if IsSaga(tc.card.TypeLine) {
				dy = int(math.Round((sagaTitleY - titleBox.y) * cardPxH))
			}
			box, topW, botW, ok := markerFillBox(img, dy)
			if !ok {
				t.Fatal("no marker found")
			}
			sizes = append(sizes, box.Size())
			if tc.card.Face.Back {
				if botW >= topW {
					t.Errorf("back marker is not pointing down: fill top %d, bottom %d", topW, botW)
				}
			} else if topW >= botW {
				t.Errorf("front marker is not pointing up: fill top %d, bottom %d", topW, botW)
			}
			// Horizontal center: midway between the frame edge and the title box start.
			wantX := markerCenterX() * cardPxW
			outer := tc.card.Face.markerShape(wantX, 0, cardPxW)
			left, right := outer[7].x, outer[3].x
			if got := (left + right) / 2; math.Abs(got-wantX) > 1e-6 {
				t.Errorf("polygon is not centered: %.2f vs %.2f", got, wantX)
			}
			if got := float64(box.Min.X+box.Max.X) / 2; math.Abs(got-wantX) > 1.5 {
				t.Errorf("marker center x %.1f, want %.1f (midpoint of %.1f and %.1f)",
					got, wantX, markerFrameX*cardPxW, titleBox.x*cardPxW)
			}
			// Clear of the frame edge and of the first title letter.
			if left < markerFrameX*cardPxW+4 {
				t.Errorf("marker reaches the frame edge: left %.1f, frame %.1f", left, markerFrameX*cardPxW)
			}
			if right > titleBox.x*cardPxW {
				t.Errorf("marker right edge %.1f overlaps the title box at %.1f", right, titleBox.x*cardPxW)
			}
			if ink := firstTitleInk(img, dy); ink >= 0 && float64(ink) < right+4 {
				t.Errorf("title ink starts at %d, marker ends at %.1f", ink, right)
			}
		})
	}
	for i, s := range sizes {
		if abs(s.X-sizes[0].X) > 1 || abs(s.Y-sizes[0].Y) > 1 {
			t.Errorf("marker %d has size %v, want %v like the first", i, s, sizes[0])
		}
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// The title box of a DFC face is the one of a single-faced card (saga faces included), and
// the text is drawn at the same place.
func TestFaceTitleBoxUnchanged(t *testing.T) {
	titleStyle := func(c Card) fieldStyle {
		t.Helper()
		spec, err := selectFrame(c)
		if err != nil {
			t.Fatal(err)
		}
		text, err := buildTexts(c, options{}, spec, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, ft := range text {
			if ft.style.font == fontGoudy {
				return ft.style
			}
		}
		t.Fatal("no title")
		return fieldStyle{}
	}
	for name, c := range map[string]Card{
		"transform front": dfcDelverFront, "transform back": dfcDelverBack,
		"modal front": mdfcShatterskullFront, "modal back": mdfcEsikaBack,
		"saga front": sagaFableFront, "saga back": sagaFableBack,
	} {
		t.Run(name, func(t *testing.T) {
			single := c
			single.Face = Face{}
			if got, want := titleStyle(c).box, titleStyle(single).box; got != want {
				t.Errorf("title box %+v, single-faced %+v", got, want)
			}
		})
	}
	if titleStyle(dfcDelverFront).box != titleBox {
		t.Errorf("DFC title box is not titleBox")
	}
}

// Single-faced cards draw no marker.
func TestNoMarkerOnSingleFaced(t *testing.T) {
	c := dfcDelverFront
	c.Face = Face{}
	img, err := New().Render(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, ok := markerFillBox(img, 0); ok {
		t.Error("single-faced card has a marker")
	}
}

// A DFC back with a mana cost keeps the same title gap to the cost as a single-faced card.
func TestFaceTitleGapSameAsSingle(t *testing.T) {
	c := dfcDelverBack
	c.ManaCost = "{4}{W}{W}"
	c.Name = "A Very Long Transforming Back Face Name"
	single := c
	single.Face = Face{}
	r1, l1 := titleRightEdge(t, c)
	r2, l2 := titleRightEdge(t, single)
	if r1 != r2 || l1 != l2 {
		t.Errorf("face title right %.2f / cost %.2f, single-faced %.2f / %.2f", r1, l1, r2, l2)
	}
}

func TestMarkerPolygonConvexAndInset(t *testing.T) {
	p := (Face{Kind: FaceTransform}).markerShape(100, 100, cardPxW)
	in := insetConvex(p, 2)
	for i := range p {
		// Each inset vertex lies inside the outer polygon and the polygon shrank.
		if !pwInside(p, in[i].x, in[i].y) {
			t.Errorf("inset vertex %d %+v outside the outer polygon", i, in[i])
		}
	}
	// Up triangle: the tip is the topmost point, the base the bottom one.
	if p[0].y >= p[4].y {
		t.Errorf("tip y %.1f is not above the base y %.1f", p[0].y, p[4].y)
	}
	b := (Face{Kind: FaceTransform, Back: true}).markerShape(100, 100, cardPxW)
	if b[0].y <= b[4].y {
		t.Errorf("back tip y %.1f is not below the base y %.1f", b[0].y, b[4].y)
	}
}

func TestPlaneswalkerAboveHint(t *testing.T) {
	pc, err := buildPlaneswalker(mdfcValkiBack)
	if err != nil {
		t.Fatal(err)
	}
	if pc.bottom == 0 || pc.bottom > hintDividerY() {
		t.Errorf("ability area bottom %.4f, divider %.4f", pc.bottom, hintDividerY())
	}
	pc, err = buildPlaneswalker(dfcJaceBack)
	if err != nil || pc.bottom != 0 {
		t.Errorf("transform planeswalker bottom = %v, %v; want the default", pc.bottom, err)
	}
}

func TestFaceValidation(t *testing.T) {
	base := dfcDelverFront
	tests := []struct {
		name string
		face Face
		ok   bool
	}{
		{"zero", Face{}, true},
		{"transform front", Face{Kind: FaceTransform}, true},
		{"transform back", Face{Kind: FaceTransform, Back: true}, true},
		{"modal", Face{Kind: FaceModal, OtherTypeLine: "Land"}, true},
		{"modal without other type", Face{Kind: FaceModal}, false},
		{"back without kind", Face{Back: true}, false},
		{"other data without kind", Face{OtherTypeLine: "Land"}, false},
		{"unknown kind", Face{Kind: 9}, false},
	}
	r := New()
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := base
			c.Face = tc.face
			_, err := r.Render(c, nil)
			if tc.ok && err != nil {
				t.Fatal(err)
			}
			if !tc.ok && !errors.Is(err, ErrInvalidCard) {
				t.Errorf("err = %v, want ErrInvalidCard", err)
			}
		})
	}
}

// The marker and hint only change cards with face data.
func TestFaceChangesOutput(t *testing.T) {
	r := New()
	plain := mdfcShatterskullFront
	plain.Face = Face{}
	a, err := r.Render(plain, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.Render(mdfcShatterskullFront, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(a.Pix) == string(b.Pix) {
		t.Error("face data changed nothing")
	}
}

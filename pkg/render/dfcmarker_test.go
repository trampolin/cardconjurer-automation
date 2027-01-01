package render

import (
	"errors"
	"math"
	"testing"
)

func TestMarkerGeometry(t *testing.T) {
	W, H := float64(cardPxW), float64(cardPxH)
	tb := titleBox.px(cardPxW, cardPxH)
	faces := map[string]Face{
		"transform front": {Kind: FaceTransform},
		"daynight front":  {Kind: FaceTransform, DayNight: true},
		"daynight back":   {Kind: FaceTransform, Back: true, DayNight: true},
		"modal front":     {Kind: FaceModal, OtherTypeLine: "Land"},
		"modal back":      {Kind: FaceModal, Back: true, OtherTypeLine: "Land"},
	}
	for name, f := range faces {
		t.Run(name, func(t *testing.T) {
			cx, cy, bw := f.markerBox(cardPxW, cardPxH, 0)
			if cx-bw/2 < tb.x-1e-9 || cy-inrH*W/2 < tb.y || cy+inrH*W/2 > tb.y+tb.h+0.005*H {
				t.Errorf("marker outside the title bar: center %.1f,%.1f width %.1f, title box %+v", cx, cy, bw, tb)
			}
			nb := faceTitleBox(f).px(cardPxW, cardPxH)
			if gap := nb.x - (cx + bw/2); gap < 0.01*W {
				t.Errorf("gap between marker and title is %.1f px, want at least %.1f", gap, 0.01*W)
			}
			if d := nb.x + nb.w - (tb.x + tb.w); d > 1e-6 || d < -1e-6 {
				t.Errorf("title right edge moved by %.3f", d)
			}
		})
	}
}

// The INR back triangle sits at the right end of the title bar, the title keeps its
// start; with a mana cost the triangle is left of the cost.
func TestMarkerINRBack(t *testing.T) {
	W := float64(cardPxW)
	f := Face{Kind: FaceTransform, Back: true}
	if faceTitleBox(f) != titleBox {
		t.Errorf("title box moved: %+v", faceTitleBox(f))
	}
	for _, costW := range []float64{0, 150} {
		cx, _, bw := f.markerBox(cardPxW, cardPxH, costW)
		right := (manaBox.x + manaBox.w) * W
		if costW == 0 && cx+bw/2 != right {
			t.Errorf("triangle right edge %.1f, want the mana box edge %.1f", cx+bw/2, right)
		}
		if costW > 0 && cx+bw/2 > right-costW {
			t.Errorf("triangle overlaps the cost: right edge %.1f, cost starts at %.1f", cx+bw/2, right-costW)
		}
		limit, ok := f.titleLimit(cardPxW, cardPxH, costW)
		if !ok || limit > cx-bw/2 {
			t.Errorf("title limit %.1f (%v) overlaps the triangle at %.1f", limit, ok, cx-bw/2)
		}
	}
	// The other styles have no right-end marker.
	if _, ok := (Face{Kind: FaceTransform}).titleLimit(cardPxW, cardPxH, 0); ok {
		t.Error("front limits the title without a cost")
	}
}

// The modal triangle is equilateral with about the area of the INR up-triangle.
func TestModalTriangleShape(t *testing.T) {
	W := float64(cardPxW)
	area := func(p []pwPt) float64 {
		return abs64((p[1].x-p[0].x)*(p[2].y-p[0].y)-(p[2].x-p[0].x)*(p[1].y-p[0].y)) / 2
	}
	d := func(a, b pwPt) float64 { return math.Hypot(a.x-b.x, a.y-b.y) }
	inr := area((Face{Kind: FaceTransform}).inrTriangle(100, 100, W))
	for _, back := range []bool{false, true} {
		p := (Face{Kind: FaceModal, Back: back}).inrTriangle(100, 100, W)
		a, b, c := d(p[0], p[1]), d(p[1], p[2]), d(p[0], p[2])
		if abs64(a-b) > 0.01*a || abs64(b-c) > 0.01*a {
			t.Errorf("back=%v: sides %.2f %.2f %.2f are not equal", back, a, b, c)
		}
		if r := area(p) / inr; r < 0.97 || r > 1.03 {
			t.Errorf("back=%v: area is %.2f x the INR triangle's", back, r)
		}
		if (p[0].x > 100) != !back {
			t.Errorf("back=%v: apex at x=%.1f points the wrong way", back, p[0].x)
		}
	}
}

func abs64(v float64) float64 { return math.Abs(v) }

// The sun has eight thick rays, each wide enough to survive the outline.
func TestSunRays(t *testing.T) {
	s := sunSize * cardPxW
	sun := sunShape(0, 0, s)
	const n = 720
	r := 0.45 * s
	runs, prev := 0, sun(r, 0.0)
	var inRay float64
	for i := 1; i <= n; i++ {
		a := 2 * math.Pi * float64(i) / n
		cur := sun(r*math.Cos(a), r*math.Sin(a))
		if cur && !prev {
			runs++
		}
		if cur {
			inRay++
		}
		prev = cur
	}
	if runs != 8 {
		t.Errorf("%d rays, want 8", runs)
	}
	// Width of a ray at r: share of the circle times the circumference / 8.
	if w := inRay / n * 2 * math.Pi * r / 8; w < 0.1*s {
		t.Errorf("ray width %.1f px is thinner than %.1f", w, 0.1*s)
	}
}

func TestMarkerStyle(t *testing.T) {
	tests := []struct {
		face Face
		want markerStyle
	}{
		{Face{}, markerNone},
		{Face{Kind: FaceTransform}, markerINR},
		{Face{Kind: FaceTransform, Back: true}, markerINR},
		{Face{Kind: FaceTransform, DayNight: true}, markerDayNight},
		{Face{Kind: FaceModal, OtherTypeLine: "Land"}, markerINR},
	}
	for _, tc := range tests {
		if got := tc.face.markerStyle(); got != tc.want {
			t.Errorf("%+v: style %v, want %v", tc.face, got, tc.want)
		}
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
		{"day/night", Face{Kind: FaceTransform, DayNight: true}, true},
		{"day/night modal", Face{Kind: FaceModal, DayNight: true, OtherTypeLine: "Land"}, false},
		{"day/night single-faced", Face{DayNight: true}, false},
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

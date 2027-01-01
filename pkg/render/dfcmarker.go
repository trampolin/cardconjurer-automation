package render

import (
	"image"
	"image/color"
	"math"
)

// Marker of double-faced card faces (transform and modal alike): the Innistrad Remastered
// retro triangle, measured from Aberrant Researcher // Perfected Form (inr 454). Every
// face with Kind != FaceNone gets one: pointing up on the front, down on the back, left
// of the title. The title keeps the box of a single-faced card.
//
// The triangle is light grey with a thin dark outline and a three-step bevel band on its
// base (the flat side): dark, medium, light, from the fill towards the outline. The back
// is the front flipped vertically (the band sits at the top).

const (
	// markerU is one pixel of the 744 px wide INR 454 scan as a fraction of the card width;
	// the marker polygon below is measured in these units.
	markerU = 1.0 / 744
	// markerOutline is the outline width (1 scan pixel).
	markerOutline = 1 * markerU
	// markerFrameX is the outer left edge of the frame (first non-black pixel at the title
	// row: x = 80 of 1500), as a fraction of the card width. On the saga frames the outer
	// edge at the title row is x = 75, so saga-face markers sit about 2.5 px right of the
	// exact midpoint (below one scan pixel; accepted).
	markerFrameX = 80.0 / 1500
	// markerCenterY is the vertical center of the marker, fraction of the card height: the
	// middle of the capital letters of the title (ink rows 108-168 of 2100 for the 0.041 H
	// Goudy title, center 138.5 = 0.0660 H) lifted by 0.0005 H, as measured on the scan
	// (marker center 0.5 px above the cap center).
	markerCenterY = 0.0655
	// markerBandTop and markerBandStep place the bevel band: its first (dark) step starts
	// markerBandTop scan pixels below the center and each of the three steps is
	// markerBandStep tall (front; the back is mirrored).
	markerBandTop  = 6 * markerU
	markerBandStep = 1 * markerU
)

// markerPoly is the outer outline of the up triangle (center 0,0; y down) in card-width
// fractions: a 27 x 20 scan pixel shape with a flat 3 px tip, straight sides to the
// shoulders, a short vertical side and chamfered base corners.
var markerPoly = []pwPt{
	{-1.5 * markerU, -10 * markerU}, {1.5 * markerU, -10 * markerU},
	{13.5 * markerU, 5 * markerU}, {13.5 * markerU, 8.5 * markerU}, {12 * markerU, 10 * markerU},
	{-12 * markerU, 10 * markerU}, {-13.5 * markerU, 8.5 * markerU}, {-13.5 * markerU, 5 * markerU},
}

var (
	markerLine = color.NRGBA{0x26, 0x26, 0x28, 0xff}
	markerFill = color.NRGBA{0xb8, 0xbe, 0xc1, 0xff}
	// markerBand are the three steps of the bevel band, from the fill to the outline.
	markerBand = [3]color.NRGBA{{0x42, 0x46, 0x49, 0xff}, {0x76, 0x7a, 0x7d, 0xff}, {0x90, 0x94, 0x97, 0xff}}
)

// hasMarker reports whether the face draws a marker.
func (f Face) hasMarker() bool { return f.Kind != FaceNone }

// markerCenterX is the marker's horizontal center as a fraction of the card width: halfway
// between the frame's outer left edge and the start of the title box.
func markerCenterX() float64 { return (markerFrameX + titleBox.x) / 2 }

// markerShape returns the outer polygon of the face's marker centered on (cx, cy) on a card
// of width W: the up triangle on the front, mirrored vertically on the back.
func (f Face) markerShape(cx, cy, W float64) []pwPt {
	out := make([]pwPt, len(markerPoly))
	for i, p := range markerPoly {
		y := p.y
		if f.Back {
			y = -y
		}
		out[i] = pwPt{cx + p.x*W, cy + y*W}
	}
	return out
}

// insetConvex moves every edge of the convex polygon p inwards by d and returns the
// resulting polygon (the intersections of neighboring moved edges).
func insetConvex(p []pwPt, d float64) []pwPt {
	n := len(p)
	area := 0.0
	for i, a := range p {
		b := p[(i+1)%n]
		area += a.x*b.y - b.x*a.y
	}
	sign := 1.0 // inward normal of edge a->b is (-dy, dx) for counter-clockwise (y up) order
	if area < 0 {
		sign = -1
	}
	type line struct{ px, py, dx, dy float64 }
	lines := make([]line, n)
	for i, a := range p {
		b := p[(i+1)%n]
		dx, dy := b.x-a.x, b.y-a.y
		l := math.Hypot(dx, dy)
		nx, ny := -dy/l*sign, dx/l*sign
		lines[i] = line{a.x + nx*d, a.y + ny*d, dx, dy}
	}
	out := make([]pwPt, n)
	for i := range p {
		l1, l2 := lines[(i+n-1)%n], lines[i]
		den := l1.dx*l2.dy - l1.dy*l2.dx
		if math.Abs(den) < 1e-12 {
			out[i] = pwPt{l2.px, l2.py}
			continue
		}
		t := ((l2.px-l1.px)*l2.dy - (l2.py-l1.py)*l2.dx) / den
		out[i] = pwPt{l1.px + t*l1.dx, l1.py + t*l1.dy}
	}
	return out
}

// paintShape blends c with the given alpha over dst where inside is true, within r, with
// 4 x 4 supersampling.
func paintShape(dst *image.RGBA, r image.Rectangle, inside func(x, y float64) bool, c color.NRGBA, alpha float64) {
	r = r.Intersect(dst.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			n := 0
			for sy := 0; sy < 4; sy++ {
				for sx := 0; sx < 4; sx++ {
					if inside(float64(x)+(float64(sx)+0.5)/4, float64(y)+(float64(sy)+0.5)/4) {
						n++
					}
				}
			}
			if n == 0 {
				continue
			}
			a := alpha * float64(n) / 16
			d := dst.RGBAAt(x, y)
			mix := func(from, to uint8) uint8 {
				return uint8(float64(from) + (float64(to)-float64(from))*a + 0.5)
			}
			dst.SetRGBA(x, y, color.RGBA{mix(d.R, c.R), mix(d.G, c.G), mix(d.B, c.B), 255})
		}
	}
}

// titleMinW is the smallest width (fraction of the card width) limitTitle leaves the title.
const titleMinW = 0.2

// titleCostGap is the gap between the end of the title and the mana cost, fraction of the
// card width.
const titleCostGap = 0.012

// limitTitle shortens the title box of any card so that the title ends titleCostGap
// (0.012 W) left of the mana cost (the plain title box overlaps the cost area, so a long
// title would run into the symbols). A title without a cost keeps its box. The cost width
// is measured at the full manaSize, symbol spacing included, as the cost is drawn, so the
// real gap to the leftmost symbol can only be a little larger than 0.012 W. The limited
// title never gets narrower than titleMinW, however wide the cost is.
func limitTitle(e *env, text []fieldText, manaCost string) error {
	if manaCost == "" {
		return nil
	}
	segs, err := parseManaCost(manaCost)
	if err != nil {
		return err
	}
	m := e.measurer(fontPlantin)
	costW := 0.0
	for _, s := range segs {
		costW += m(s, manaSize*float64(e.h))
	}
	limit := (manaBox.x+manaBox.w)*float64(e.w) - costW - titleCostGap*float64(e.w)
	for i := range text {
		if text[i].style.font != fontGoudy {
			continue
		}
		b := &text[i].style.box
		if w := limit/float64(e.w) - b.x; w < b.w {
			b.w = max(w, titleMinW)
		}
	}
	return nil
}

// drawFaceMarker draws the marker of f into dst, moved down by dy pixels (sagas have their
// title slightly lower).
func drawFaceMarker(dst *image.RGBA, f Face, dy float64) {
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	W := float64(w)
	cx, cy := markerCenterX()*W, markerCenterY*float64(h)+dy
	// 16 scan pixels: half the 27 px polygon width (13.5) plus margin for the
	// anti-aliasing; +4 px more on top.
	pad := int(markerU*W*16) + 4
	rect := image.Rect(int(cx)-pad, int(cy)-pad, int(cx)+pad, int(cy)+pad)

	outer := f.markerShape(cx, cy, W)
	inner := insetConvex(outer, markerOutline*W)
	paintShape(dst, rect, func(x, y float64) bool { return pwInside(outer, x, y) }, markerLine, 1)
	paintShape(dst, rect, func(x, y float64) bool { return pwInside(inner, x, y) }, markerFill, 1)

	// Bevel band on the base: three steps below markerBandTop (above it when mirrored).
	sign := 1.0
	if f.Back {
		sign = -1
	}
	for i, c := range markerBand {
		y0 := cy + sign*(markerBandTop+float64(i)*markerBandStep)*W
		y1 := cy + sign*(markerBandTop+float64(i+1)*markerBandStep)*W
		lo, hi := min(y0, y1), max(y0, y1)
		paintShape(dst, rect, func(x, y float64) bool {
			return y >= lo && y < hi && pwInside(inner, x, y)
		}, c, 1)
	}
}

package render

import (
	"image"
	"image/color"
	"math"
)

// Markers for double-faced card faces.
//
//   - Day/night transform faces (werewolves): a sun on the front and a crescent moon on
//     the back, left of the title, in the INR style below.
//   - Every other transform face: the Innistrad Remastered retro marker, a small light
//     grey triangle with a thin dark outline. Front: pointing up, directly left of the
//     title. Back: pointing down at the right end of the title bar (left of the mana cost
//     if there is one); the title keeps its normal start.
//   - Modal faces: the same triangle style, pointing right on the front and left on the
//     back, left of the title.

type markerStyle int

const (
	markerNone     markerStyle = iota
	markerDayNight             // grey sun / moon, left of the title
	markerINR                  // grey outlined triangle
)

const (
	// INR marker (up/down triangle: inrW wide and inrH tall; sideways: rotated; sun and
	// moon: a square box of side inrW), from the INR scans (22 x 14 px on a 672 px wide
	// card).
	inrW       = 0.033
	inrH       = 0.021
	inrGap     = 0.012 // gap to the title / the mana cost, fraction of the card width
	inrCenterY = 0.0481 + 0.041/2 + 0.0015
	inrOutline = 0.0021 // outline width, fraction of the card width

	// Modal triangle: equilateral with the area of the inrW x inrH triangle
	// (side = sqrt(4/sqrt(3) * inrW*inrH/2), depth = side * sqrt(3)/2).
	modalSide  = 0.02830
	modalDepth = 0.02451
	// sunSize is the box of the day/night sun and moon: a little larger than the triangle.
	sunSize = 0.040
)

var (
	inrFill     = color.NRGBA{0xc8, 0xc8, 0xcc, 0xff}
	inrLineFill = color.NRGBA{0x2a, 0x2a, 0x2e, 0xff}
)

func (f Face) markerStyle() markerStyle {
	switch {
	case f.Kind == FaceNone:
		return markerNone
	case f.Kind == FaceTransform && f.DayNight:
		return markerDayNight
	}
	return markerINR
}

// hasMarker reports whether the face draws a marker.
func (f Face) hasMarker() bool { return f.Kind != FaceNone }

// inrBack reports whether the marker sits at the right end of the title bar.
func (f Face) inrBack() bool {
	return f.markerStyle() == markerINR && f.Kind == FaceTransform && f.Back
}

// markerW is the width of the marker's box as a fraction of the card width.
func (f Face) markerW() float64 {
	switch {
	case f.markerStyle() == markerDayNight:
		return sunSize
	case f.Kind == FaceModal:
		return modalDepth
	}
	return inrW
}

// leftWidth is the width (fraction of the card width) the marker takes left of the title,
// including the gap; 0 when the marker is not left of the title.
func (f Face) leftWidth() float64 {
	if f.markerStyle() != markerNone && !f.inrBack() {
		return f.markerW() + inrGap
	}
	return 0
}

// faceTitleBox is the title box moved right to start after a marker that sits left of it.
func faceTitleBox(f Face) fbox {
	b := titleBox
	d := f.leftWidth()
	b.x += d
	b.w -= d
	return b
}

// markerBox returns the marker's center and full width in pixels of a w x h card; costW
// is the pixel width of the face's mana cost (0 = none).
func (f Face) markerBox(w, h int, costW float64) (cx, cy, bw float64) {
	W, H := float64(w), float64(h)
	cy = inrCenterY * H
	bw = f.markerW() * W
	if f.inrBack() {
		right := (manaBox.x + manaBox.w) * W
		if costW > 0 {
			right -= costW + inrGap*W
		}
		return right - bw/2, cy, bw
	}
	return titleBox.x*W + bw/2, cy, bw
}

// titleLimit returns the right edge (pixels) the title must stay left of, or ok=false when
// the title keeps its normal box.
func (f Face) titleLimit(w, h int, costW float64) (limit float64, ok bool) {
	W := float64(w)
	if f.inrBack() {
		cx, _, bw := f.markerBox(w, h, costW)
		return cx - bw/2 - inrGap*W, true
	}
	if costW > 0 {
		return (manaBox.x+manaBox.w)*W - costW - inrGap*W, true
	}
	return 0, false
}

// glyphShape returns the inside test of the day/night glyph centered on (cx, cy) in a
// square box of side s.
func (f Face) glyphShape(cx, cy, s float64) func(x, y float64) bool {
	if !f.Back {
		return sunShape(cx, cy, s)
	}
	return moonShape(cx, cy, s)
}

// inrTriangle returns the triangle polygon of the face's marker centered on (cx, cy) on a
// card of width W: up/down triangles are inrW x inrH; modal triangles are equilateral
// pointing right (front) or left (back) with the same area.
func (f Face) inrTriangle(cx, cy, W float64) []pwPt {
	w, h := inrW*W, inrH*W
	switch {
	case f.Kind == FaceModal:
		l, d := modalSide*W, modalDepth*W
		if !f.Back { // right
			return []pwPt{{cx + d/2, cy}, {cx - d/2, cy + l/2}, {cx - d/2, cy - l/2}}
		}
		return []pwPt{{cx - d/2, cy}, {cx + d/2, cy - l/2}, {cx + d/2, cy + l/2}} // left
	case f.Back: // down
		return []pwPt{{cx, cy + h/2}, {cx - w/2, cy - h/2}, {cx + w/2, cy - h/2}}
	}
	return []pwPt{{cx, cy - h/2}, {cx + w/2, cy + h/2}, {cx - w/2, cy + h/2}} // up
}

// insetTriangle shrinks a triangle towards its incenter so that every edge moves in by d.
func insetTriangle(p []pwPt, d float64) []pwPt {
	dist := func(a, b pwPt) float64 { return math.Hypot(a.x-b.x, a.y-b.y) }
	a, b, c := dist(p[1], p[2]), dist(p[0], p[2]), dist(p[0], p[1])
	per := a + b + c
	ix := (a*p[0].x + b*p[1].x + c*p[2].x) / per
	iy := (a*p[0].y + b*p[1].y + c*p[2].y) / per
	area := math.Abs((p[1].x-p[0].x)*(p[2].y-p[0].y)-(p[2].x-p[0].x)*(p[1].y-p[0].y)) / 2
	r := 2 * area / per
	k := max(0, (r-d)/r)
	out := make([]pwPt, 3)
	for i, q := range p {
		out[i] = pwPt{ix + (q.x-ix)*k, iy + (q.y-iy)*k}
	}
	return out
}

// sunShape is a disc with eight short, thick wedge rays.
func sunShape(cx, cy, s float64) func(x, y float64) bool {
	return func(x, y float64) bool {
		dx, dy := x-cx, y-cy
		r := math.Hypot(dx, dy)
		if r <= sunDiscR*s {
			return true
		}
		if r < sunDiscR*s+0.02*s || r > 0.5*s {
			return false
		}
		a := math.Atan2(dy, dx)
		step := math.Pi / 4
		d := math.Abs(a - math.Round(a/step)*step)
		t := (r - (sunDiscR*s + 0.02*s)) / (0.5*s - sunDiscR*s - 0.02*s)
		return r*math.Sin(d) <= (sunRayBase-(sunRayBase-sunRayTip)*t)*s
	}
}

// Sun proportions (times the box side): disc radius and the half width of a ray at its
// base and tip.
const (
	sunDiscR   = 0.26
	sunRayBase = 0.10
	sunRayTip  = 0.065
)

// moonShape is a crescent open towards the upper right.
func moonShape(cx, cy, s float64) func(x, y float64) bool {
	return func(x, y float64) bool {
		dx, dy := x-cx, y-cy
		if math.Hypot(dx, dy) > 0.46*s {
			return false
		}
		return math.Hypot(dx-0.24*s, dy+0.16*s) > 0.38*s
	}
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

// limitTitle shortens the title box of any card so that the title ends inrGap (0.012 W)
// left of the right-end marker or the mana cost (the plain title box overlaps the cost
// area, and a marker pushes the title right, so a long title would run into the symbols).
// A title without a cost or marker keeps its box. It returns the pixel width of the mana
// cost. costW is measured at the full manaSize, symbol spacing included, as the cost is
// drawn, so the real gap to the leftmost symbol can only be a little larger than 0.012 W.
// The limited title never gets narrower than titleMinW, however wide the cost is.
func limitTitle(e *env, text []fieldText, f Face, manaCost string) (costW float64, err error) {
	if manaCost != "" {
		segs, err := parseManaCost(manaCost)
		if err != nil {
			return 0, err
		}
		m := e.measurer(fontPlantin)
		for _, s := range segs {
			costW += m(s, manaSize*float64(e.h))
		}
	}
	limit, ok := f.titleLimit(e.w, e.h, costW)
	if !ok {
		return costW, nil
	}
	for i := range text {
		if text[i].style.font != fontGoudy {
			continue
		}
		b := &text[i].style.box
		if w := limit/float64(e.w) - b.x; w < b.w {
			b.w = max(w, titleMinW)
		}
	}
	return costW, nil
}

// drawFaceMarker draws the marker of f into dst; costW is the width of the mana cost in
// pixels.
func drawFaceMarker(dst *image.RGBA, f Face, costW float64) {
	drawFaceMarkerDY(dst, f, costW, 0)
}

// drawFaceMarkerDY is drawFaceMarker with the marker moved down by dy pixels (sagas have
// their title slightly lower).
func drawFaceMarkerDY(dst *image.RGBA, f Face, costW, dy float64) {
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	W := float64(w)
	cx, cy, bw := f.markerBox(w, h, costW)
	cy += dy
	pad := int(bw/2) + 8
	rect := image.Rect(int(cx)-pad, int(cy)-pad, int(cx)+pad, int(cy)+pad)
	if f.markerStyle() == markerDayNight {
		g := f.glyphShape(cx, cy, bw)
		d := inrOutline * W
		eroded := func(x, y float64) bool {
			for k := 0; k < 8; k++ {
				a := float64(k) * math.Pi / 4
				if !g(x+d*math.Cos(a), y+d*math.Sin(a)) {
					return false
				}
			}
			return g(x, y)
		}
		paintShape(dst, rect, g, inrLineFill, 1)
		paintShape(dst, rect, eroded, inrFill, 1)
		return
	}
	outer := f.inrTriangle(cx, cy, W)
	inner := insetTriangle(outer, inrOutline*W)
	paintShape(dst, rect, func(x, y float64) bool { return pwInside(outer, x, y) }, inrLineFill, 1)
	paintShape(dst, rect, func(x, y float64) bool { return pwInside(inner, x, y) }, inrFill, 1)
}

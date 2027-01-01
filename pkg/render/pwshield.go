package render

import (
	"image"
	"image/color"
	"math"
	"strings"
)

// Vintage loyalty shields, drawn as vectors (no image assets): plus points up, minus
// points down, neutral ("0" and the starting loyalty) is flat. A shield is an opaque plate:
// it is filled with a patch of the card's rules box texture (the frame image of the first
// rules layer, patch around (0.5 W, 1560/2100 H), moved with each shield and multiplied by
// 0.92), so it does not continue the texture around it. It has a 4.5 px black outline, a
// 6 px raised bevel (light edge top/left, dark edge bottom/right) and a small drop
// shadow. There is no gloss or gradient.

// Sizes (fractions of the card width / height) and style values (pixels at 1500 wide).
const (
	// The shield column sits 0.0070 W right of CardConjurer's cost text x (0.1027): the
	// leftmost shield pixel is then about 11 px (at 1500 wide) from the outer left edge
	// of the frame at x = 80, and the right edge (with drop shadow) stays below x 0.18 W.
	pwCostX          = 0.1097
	pwCostShieldW    = 0.098 // ability shield size: about the body of CardConjurer's shields
	pwCostShieldH    = 0.048
	pwCostSize       = 0.030  // font size of the cost numbers
	pwLoyaltyShieldW = 0.1233 // starting loyalty shield (flat), centered on the P/T box
	pwLoyaltyShieldH = 0.058
	// The loyalty shield is raised by 0.0017 H (about 3.6 px at 2100 high) from the P/T box
	// center: its bottom incl. drop shadow is then about 11.6 px above the outer bottom
	// edge of the frame at y = 2017.
	pwLoyaltyRaise = 0.0017
	pwLoyaltySize  = 0.036
	pwShieldFill   = 0.62 // the number shrinks if its ink is wider than this share of the shield width

	pwOutlinePx = 4.5  // black outline width
	pwBevelPx   = 6.0  // bevel offset (width of the light and dark edge bands)
	pwDarken    = 0.92 // text box texture multiplier inside the shield (very light: the plate is separated by its edges)
	pwBevelLit  = 0.70 // alpha of the light bevel edge (white)
	pwBevelDark = 0.65 // alpha of the dark bevel edge (black)
	pwDropPx    = 4.0  // drop shadow offset down/right, outside the outline
	pwDropAlpha = 0.35 // drop shadow alpha

	// The shield fill is a patch of the rules box texture (the frame image of the rules
	// layer) taken from here (fractions of the card size; the patch is centered on this
	// point and moved with each shield), so every shield shows the same patch. The point
	// is the middle of the rules box (x 0.128-0.872, y 0.6067-0.8791 of the card), clear
	// of the shields.
	pwSrcX = 0.5
	pwSrcY = 1560.0 / 2100.0

	pwChamfer   = 0.22 // corner cut, times shield height
	pwShoulder  = 0.40 // drop of the shoulders below the apex of plus/minus, times height
	pwFaceShift = 0.06 // face center shift towards the flat side of plus/minus, times height
)

type pwShape int

const (
	pwShapeNeutral pwShape = iota // flat
	pwShapePlus                   // points up
	pwShapeMinus                  // points down
	pwShapeHex                    // pointy-top hexagon (saga chapter markers)
)

// pwShapeFor picks the shield shape for a cost: plus for "+N", minus for "-N" (U+2212,
// en dash or hyphen), neutral for everything else ("0").
func pwShapeFor(cost string) pwShape {
	switch {
	case strings.HasPrefix(cost, "+"):
		return pwShapePlus
	case strings.HasPrefix(cost, "\u2212"), strings.HasPrefix(cost, "\u2013"), strings.HasPrefix(cost, "-"):
		return pwShapeMinus
	}
	return pwShapeNeutral
}

type pwPt struct{ x, y float64 }

// pwPolygon returns the convex outline of a shield of w x h centered on (cx, cy).
func pwPolygon(shape pwShape, cx, cy, w, h float64) []pwPt {
	hw, hh := w/2, h/2
	c := pwChamfer * h
	var rel []pwPt
	switch shape {
	case pwShapePlus:
		ph := pwShoulder * h
		rel = []pwPt{{0, -hh}, {hw, -hh + ph}, {hw, hh - c}, {hw - c, hh}, {-hw + c, hh}, {-hw, hh - c}, {-hw, -hh + ph}}
	case pwShapeMinus:
		ph := pwShoulder * h
		rel = []pwPt{{0, hh}, {-hw, hh - ph}, {-hw, -hh + c}, {-hw + c, -hh}, {hw - c, -hh}, {hw, -hh + c}, {hw, hh - ph}}
	case pwShapeHex:
		// Flat left and right sides, points at the top and bottom; the corners sit a
		// quarter of the height in from the tips (regular when w = 0.866 h).
		q := h / 4
		rel = []pwPt{{0, -hh}, {hw, -hh + q}, {hw, hh - q}, {0, hh}, {-hw, hh - q}, {-hw, -hh + q}}
	default:
		rel = []pwPt{{-hw + c, -hh}, {hw - c, -hh}, {hw, -hh + c}, {hw, hh - c}, {hw - c, hh}, {-hw + c, hh}, {-hw, hh - c}, {-hw, -hh + c}}
	}
	out := make([]pwPt, len(rel))
	for i, p := range rel {
		out[i] = pwPt{cx + p.x, cy + p.y}
	}
	return out
}

// pwFaceCenter is the point the number is centered on: the middle of the shield's box,
// moved a little towards the flat side of the pointed shapes, where the face is wider.
func pwFaceCenter(shape pwShape, cx, cy, h float64) (fx, fy float64) {
	switch shape {
	case pwShapePlus:
		return cx, cy + pwFaceShift*h
	case pwShapeMinus:
		return cx, cy - pwFaceShift*h
	}
	return cx, cy
}

// pwInside reports whether (x, y) lies inside the convex polygon.
func pwInside(poly []pwPt, x, y float64) bool {
	pos, neg := false, false
	for i, a := range poly {
		b := poly[(i+1)%len(poly)]
		cr := (b.x-a.x)*(y-a.y) - (b.y-a.y)*(x-a.x)
		if cr > 0 {
			pos = true
		} else if cr < 0 {
			neg = true
		}
	}
	return !(pos && neg)
}

// pwCoverage returns the share (0-1) of the pixel at (x, y) covered by the polygon, from
// 4 x 4 samples. x and y may be shifted by fractions of a pixel.
func pwCoverage(poly []pwPt, x, y float64) float64 {
	n := 0
	for sy := 0; sy < 4; sy++ {
		for sx := 0; sx < 4; sx++ {
			if pwInside(poly, x+(float64(sx)+0.5)/4, y+(float64(sy)+0.5)/4) {
				n++
			}
		}
	}
	return float64(n) / 16
}

// pwSourcePoint maps a pixel (x, y) of a shield centered on (cx, cy) to the text box
// texture pixel that fills it: the patch around (pwSrcX, pwSrcY) of a texture of size
// texW x texH, moved with the shield.
func pwSourcePoint(x, y int, cx, cy, texW, texH float64) image.Point {
	return image.Pt(x+int(math.Round(pwSrcX*texW-cx)), y+int(math.Round(pwSrcY*texH-cy)))
}

// drawShield draws an opaque plate of w x h centered on (cx, cy) into dst: a drop
// shadow, a black outline, a fill taken from the text box texture tex at a different
// place (see pwSrcX), and a raised bevel (light edge top/left, dark edge bottom/right).
func drawShield(dst, tex *image.RGBA, shape pwShape, cx, cy, w, h float64) {
	drawShieldScaled(dst, tex, shape, cx, cy, w, h, 1)
}

// drawShieldScaled is drawShield with the outline, bevel and drop shadow widths multiplied
// by k (the shield size itself is given by w and h).
func drawShieldScaled(dst, tex *image.RGBA, shape pwShape, cx, cy, w, h, k float64) {
	outline, bevel, drop := pwOutlinePx*k, pwBevelPx*k, pwDropPx*k
	outer := pwPolygon(shape, cx, cy, w, h)
	inner := pwPolygon(shape, cx, cy, w-2*outline, h-2*outline)
	pad := int(pwDropPx) + 3
	r := image.Rect(int(cx-w/2)-3, int(cy-h/2)-3, int(math.Ceil(cx+w/2))+pad, int(math.Ceil(cy+h/2))+pad).
		Intersect(dst.Bounds())
	mix := func(c *[3]float64, to [3]float64, a float64) {
		for k := range c {
			c[k] += (to[k] - c[k]) * a
		}
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			fx, fy := float64(x), float64(y)
			s0 := pwCoverage(outer, fx, fy)
			shadow := pwCoverage(outer, fx-drop, fy-drop)
			if s0 == 0 && shadow == 0 {
				continue
			}
			d := dst.RGBAAt(x, y)
			c := [3]float64{float64(d.R), float64(d.G), float64(d.B)}
			mix(&c, [3]float64{0, 0, 0}, pwDropAlpha*shadow)
			if s0 > 0 {
				s1 := pwCoverage(inner, fx, fy)
				var lit, dark float64
				if s1 > 0 {
					lit = s1 * (1 - pwCoverage(inner, fx-bevel, fy-bevel))
					dark = s1 * (1 - pwCoverage(inner, fx+bevel, fy+bevel))
				}
				// Fallback: with no texture, or a source point outside it, the plate keeps
				// the existing background as its fill. Unreachable today: the texture is
				// always a full card-size frame image and the source point lies inside it.
				fill := c
				if tex != nil {
					tb := tex.Bounds()
					if sp := pwSourcePoint(x, y, cx, cy, float64(tb.Dx()), float64(tb.Dy())); sp.In(tb) {
						t := tex.RGBAAt(sp.X, sp.Y)
						fill = [3]float64{float64(t.R) * pwDarken, float64(t.G) * pwDarken, float64(t.B) * pwDarken}
					}
				}
				mix(&c, [3]float64{0, 0, 0}, s0)
				mix(&c, fill, s1)
				mix(&c, [3]float64{255, 255, 255}, pwBevelLit*lit)
				mix(&c, [3]float64{0, 0, 0}, pwBevelDark*dark)
			}
			dst.SetRGBA(x, y, color.RGBA{uint8(c[0] + 0.5), uint8(c[1] + 0.5), uint8(c[2] + 0.5), 255})
		}
	}
}

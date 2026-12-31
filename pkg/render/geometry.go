package render

import (
	"image"
	"math"
)

// MPC bleed: 0.12 in per side on a 2.5 x 3.5 in card.
const (
	BleedInches      = 0.12
	CardWidthInches  = 2.5
	CardHeightInches = 3.5
)

// bleedPx returns the bleed in pixels per side for a card of w x h pixels.
func bleedPx(w, h int) (bx, by int) {
	bx = int(math.Round(float64(w) * BleedInches / CardWidthInches))
	by = int(math.Round(float64(h) * BleedInches / CardHeightInches))
	return bx, by
}

// DPI returns the resolution of a card image of cardWidth pixels (without bleed).
func DPI(cardWidth int) float64 {
	return float64(cardWidth) / CardWidthInches
}

// coverRect returns the centered sub-rectangle of a sw x sh source that has the aspect
// ratio of a dw x dh destination, so that scaling it to the destination covers the whole
// destination without distortion.
func coverRect(sw, sh, dw, dh int) image.Rectangle {
	if sw <= 0 || sh <= 0 || dw <= 0 || dh <= 0 {
		return image.Rectangle{}
	}
	if int64(sw)*int64(dh) > int64(sh)*int64(dw) {
		// Source is wider: crop left and right.
		cw := int(math.Round(float64(sh) * float64(dw) / float64(dh)))
		x0 := (sw - cw) / 2
		return image.Rect(x0, 0, x0+cw, sh)
	}
	ch := int(math.Round(float64(sw) * float64(dh) / float64(dw)))
	y0 := (sh - ch) / 2
	return image.Rect(0, y0, sw, y0+ch)
}

// fbox is a rectangle in fractions of the card width (x, w) and height (y, h).
type fbox struct{ x, y, w, h float64 }

// pbox is a rectangle in pixels.
type pbox struct{ x, y, w, h float64 }

func (b fbox) px(cw, ch int) pbox {
	return pbox{b.x * float64(cw), b.y * float64(ch), b.w * float64(cw), b.h * float64(ch)}
}

func (b fbox) rect(cw, ch int) image.Rectangle {
	p := b.px(cw, ch)
	return image.Rect(int(math.Round(p.x)), int(math.Round(p.y)),
		int(math.Round(p.x+p.w)), int(math.Round(p.y+p.h)))
}

// Layout values from packSeventh.js (fractions of card width / height).
var (
	artBox   = fbox{0.12, 0.0991, 0.7667, 0.4429}
	manaBox  = fbox{0.1067, 0.0539, 0.8174, 72.0 / 2100}
	titleBox = fbox{0.1134, 0.0481, 0.7734, 0.041}
	typeBox  = fbox{0.1074, 0.5486, 0.7852, 0.0543}
	rulesBox = fbox{0.128, 0.6067, 0.744, 0.2724}
	ptBox    = fbox{0.8074, 0.9043, 0.1367, 0.0429}
	// CardConjurer puts the artist line at y=1908/2100 with size 0.0267, which overlaps
	// the second line (1933/2100) when drawn with its text metrics, so the artist line is
	// moved up and made slightly smaller.
	artistBox = fbox{0.1, 1888.0 / 2100, 0.8, 0.0230}
	bottomBox = fbox{0.1, 1933.0 / 2100, 0.8, 0.0172}
)

const (
	manaSize   = 72.0 / 1638
	titleSize  = 0.041
	typeSize   = 0.032
	rulesSize  = 0.0358
	ptSize     = 0.0429
	artistSize = 0.0230
	bottomSize = 0.0172

	// textFontHeightRatio is where the baseline sits inside a line (CardConjurer).
	textFontHeightRatio = 0.7
	// flavorUpFraction is CardConjurer's {up30} on its 2814 px high canvas.
	flavorUpFraction = 30.0 / 2814
)

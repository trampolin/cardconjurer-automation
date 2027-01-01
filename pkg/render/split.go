package render

import (
	"fmt"
	"image"
	"image/draw"
	"math"
	"strings"

	xdraw "golang.org/x/image/draw"
)

// Split cards (docs/design-renderer.md, "Split cards"): each half is a complete normal
// card, drawn at the normal size, turned 90 degrees counter-clockwise (its title bar ends
// up on the left, text reads bottom to top) and scaled into one half of a portrait card.
// The first half sits at the bottom, the second one at the top, like the printed
// Invasion/Apocalypse split cards.

// The outer frame edge of a normal card at 1500 x 2100 is 80 px from the left and
// 83 px from the top and bottom (measured at the left and bottom; the top and right are
// assumed to be symmetric), as fractions of the card size.
const (
	splitFrameInsetX = 80.0 / 1500
	splitFrameInsetY = 83.0 / 2100
	// splitBorder is the black border around both halves and splitGutter the black gap
	// between them, as fractions of the card width. Both equal the normal border (80 px),
	// like on the printed card.
	splitBorder = splitFrameInsetX
	splitGutter = splitFrameInsetX
)

// splitRect is a rectangle in pixels of the split card canvas.
type splitRect struct{ x0, y0, x1, y1 float64 }

// splitFrameRects returns, for a card canvas of w x h pixels, the rectangles the visible
// frames of the two halves (after turning) occupy: [0] is the first half (bottom), [1]
// the second half (top).
func splitFrameRects(w, h int) [2]splitRect {
	border := splitBorder * float64(w)
	gutter := splitGutter * float64(w)
	halfH := (float64(h) - 2*border - gutter) / 2
	return [2]splitRect{
		{border, border + halfH + gutter, float64(w) - border, float64(h) - border},
		{border, border, float64(w) - border, border + halfH},
	}
}

// splitDestRect returns where the whole turned mini card (h x w pixels, the card of
// w x h pixels turned) must be drawn so that its visible frame lands exactly on fr.
func splitDestRect(fr splitRect, w, h int) image.Rectangle {
	insX := splitFrameInsetY * float64(h) // horizontal inset of the turned frame
	insY := splitFrameInsetX * float64(w) // vertical inset of the turned frame
	sx := (fr.x1 - fr.x0) / (float64(h) - 2*insX)
	sy := (fr.y1 - fr.y0) / (float64(w) - 2*insY)
	x0 := fr.x0 - insX*sx
	y0 := fr.y0 - insY*sy
	return image.Rect(int(math.Round(x0)), int(math.Round(y0)),
		int(math.Round(x0+float64(h)*sx)), int(math.Round(y0+float64(w)*sy)))
}

// splitHalfColors returns the colors that decide the frame of a split half: the colored
// symbols (W, U, B, R, G) of its mana cost, including hybrid and Phyrexian symbols, in
// WUBRG order. Without a colored symbol it returns a copy of fallback (the card colors;
// user decision), so a colorless half of a two-color split card gets a gold frame.
func splitHalfColors(manaCost string, fallback []string) []string {
	found := map[string]bool{}
	rest := manaCost
	for {
		i := strings.IndexByte(rest, '{')
		if i < 0 {
			break
		}
		j := strings.IndexByte(rest[i:], '}')
		if j < 0 {
			break
		}
		for _, part := range strings.Split(rest[i+1:i+j], "/") {
			switch p := strings.ToUpper(strings.TrimSpace(part)); p {
			case "W", "U", "B", "R", "G":
				found[p] = true
			}
		}
		rest = rest[i+j+1:]
	}
	var out []string
	for _, c := range []string{"W", "U", "B", "R", "G"} {
		if found[c] {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return append([]string(nil), fallback...)
	}
	return out
}

// rotateCCW turns src by 90 degrees counter-clockwise: the top edge becomes the left
// edge.
func rotateCCW(src *image.RGBA) *image.RGBA {
	sb := src.Bounds()
	w, h := sb.Dx(), sb.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			si := src.PixOffset(sb.Min.X+x, sb.Min.Y+y)
			di := dst.PixOffset(y, w-1-x)
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
	return dst
}

// renderSplit draws a split card (cardPxW x cardPxH, no bleed).
func (r *Renderer) renderSplit(c Card, o options) (*image.RGBA, error) {
	switch {
	case len(c.Halves) > 2:
		return nil, fmt.Errorf("split card %q has %d halves, only two are supported: %w",
			c.Name, len(c.Halves), ErrUnsupported)
	case len(c.Halves) < 2:
		return nil, fmt.Errorf("split card %q has %d halves, want 2: %w", c.Name, len(c.Halves), ErrInvalidCard)
	}
	w, h := cardPxW, cardPxH
	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(canvas, canvas.Bounds(), image.Black, image.Point{}, draw.Src)
	rects := splitFrameRects(w, h)
	for i, half := range c.Halves {
		if half.Halves != nil || half.Face != (Face{}) {
			return nil, fmt.Errorf("half %d of split card %q has halves or face data: %w", i, c.Name, ErrInvalidCard)
		}
		half.Colors = splitHalfColors(half.ManaCost, half.Colors)
		ho := o
		// The bottom line is drawn once, on the second half, and always comes from the
		// outer card.
		ho.noBottomLine = o.noBottomLine || i == 0
		half.BottomLine = c.BottomLine
		mini, err := r.renderCard(half, o.splitArt[i], ho)
		if err != nil {
			return nil, fmt.Errorf("split card %q: %w", c.Name, err)
		}
		// Each half may only paint its own side of the gutter's middle line.
		dr := splitDestRect(rects[i], w, h)
		mid := int(math.Round((rects[0].y0 + rects[1].y1) / 2))
		clip := image.Rect(0, 0, w, mid)
		if i == 0 {
			clip = image.Rect(0, mid, w, h)
		}
		xdraw.CatmullRom.Scale(canvas.SubImage(clip).(*image.RGBA), dr, rotateCCW(mini),
			image.Rect(0, 0, h, w), xdraw.Src, nil)
	}
	return canvas, nil
}

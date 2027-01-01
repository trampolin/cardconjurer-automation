package render

import "math"

// overWhiteHalf reports whether a field sits over the white half of a hybrid frame
// (WithDarkTextOnWhite on a hybrid card with a white half). The field's anchor
// decides: its left edge for left-aligned text, its right edge for right-aligned, its
// middle for centered text. An anchor left of the card center lies over the left color,
// right of it over the right color; an anchor within 0.01 W of the center (the centered
// artist and bottom lines) belongs to neither half and stays white.
func overWhiteHalf(st fieldStyle, leftWhite, rightWhite bool) bool {
	anchor := st.box.x
	switch st.align {
	case alignCenter:
		anchor += st.box.w / 2
	case alignRight:
		anchor += st.box.w
	}
	switch {
	case math.Abs(anchor-0.5) < 0.01:
		return false
	case anchor < 0.5:
		return leftWhite
	default:
		return rightWhite
	}
}

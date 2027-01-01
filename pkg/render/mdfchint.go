package render

import (
	"fmt"
	"image"
	"image/color"
)

// Hint line at the bottom of the rules box of a modal DFC face: the other face's type
// line in italics, its mana cost right-aligned, below a thin divider.

const (
	hintSize     = 0.028 // type line font size, fraction of the card height
	hintCostSize = 0.034 // mana cost font size (symbols are 0.78 x this)
	hintZoneH    = 0.052 // height reserved at the bottom of the rules box (fraction of H)
	hintTextGap  = 0.012 // free space between the rules text area and the divider
	hintInset    = 0.030 // text inset from the rules box edges, fraction of the card width
	hintGapW     = 0.010 // minimum gap between type line and cost, fraction of the card width
	hintLineDY   = 0.004 // text zone starts this far below the divider
)

// hasHint reports whether the face draws the hint line.
func (f Face) hasHint() bool { return f.Kind == FaceModal }

// hintTextBottom is the bottom of the rules text area (fraction of H) of a face with a
// hint: above the divider, with hintTextGap of free space.
func hintTextBottom() float64 { return rulesBox.y + rulesBox.h - hintZoneH - hintTextGap }

// hintRulesBox is the rules box without the hint zone.
func hintRulesBox() fbox {
	b := rulesBox
	b.h = hintTextBottom() - b.y
	return b
}

// hintDividerY is the divider position in fractions of the card height.
func hintDividerY() float64 { return rulesBox.y + rulesBox.h - hintZoneH }

// hintZone is the box of the hint line (below the divider).
func hintZone() fbox {
	y := hintDividerY() + hintLineDY
	return fbox{rulesBox.x + hintInset, y, rulesBox.w - 2*hintInset, rulesBox.y + rulesBox.h - 0.004 - y}
}

func (e *env) drawFaceHint(dst *image.RGBA, f Face) error {
	typ, err := tokenizeInline(curlyQuotes(f.OtherTypeLine), true)
	if err != nil {
		return fmt.Errorf("hint: %w", err)
	}
	zone := hintZone()
	typeStyle := fieldStyle{box: zone, size: hintSize, font: fontPlantin, color: color.Black, oneLine: true}
	if cost := f.OtherManaCost; cost != "" {
		segs, err := parseManaCost(cost)
		if err != nil {
			return fmt.Errorf("hint: %w", err)
		}
		size := hintCostSize * float64(e.h)
		costW := 0.0
		m := e.measurer(fontPlantin)
		for _, s := range segs {
			costW += m(s, size)
		}
		costBox := zone
		costBox.w = (costW + 2) / float64(e.w)
		costBox.x = zone.x + zone.w - costBox.w
		if err := e.drawField(dst, fieldStyle{box: costBox, size: hintCostSize, font: fontPlantin,
			color: color.Black, align: alignRight, oneLine: true}, []paragraph{{Segs: segs}}); err != nil {
			return err
		}
		typeStyle.box.w = zone.w - costBox.w - hintGapW
	}
	if err := e.drawField(dst, typeStyle, []paragraph{{Segs: typ}}); err != nil {
		return err
	}
	drawDividers(dst, []float64{hintDividerY() * float64(e.h)}, float64(e.w), float64(e.h))
	return nil
}

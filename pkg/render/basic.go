package render

import (
	"image/color"
	"strings"
)

// basicLandSymbols maps basic land subtypes to the mana symbol file stem.
var basicLandSymbols = map[string]string{
	"Plains": "w", "Island": "u", "Swamp": "b", "Mountain": "r", "Forest": "g", "Wastes": "c",
}

// basicLandSymbol returns the mana symbol stem for a basic land type line such as
// "Basic Land — Forest" or "Basic Snow Land — Forest". It reports false unless the type
// line has Basic and Land and exactly one basic land subtype.
//
// The separator may be an em dash, " - " or " -- " (the drawn text is not changed). A
// line of only Basic, optional Snow and Land without subtype (Wastes) maps to "c".
func basicLandSymbol(typeLine string) (string, bool) {
	left, right, ok := typeLine, "", false
	for _, sep := range []string{"\u2014", " -- ", " - "} {
		if l, r, found := strings.Cut(typeLine, sep); found {
			left, right, ok = l, r, true
			break
		}
	}
	var basic, land bool
	for _, w := range strings.Fields(left) {
		switch w {
		case "Basic":
			basic = true
		case "Land":
			land = true
		case "Snow":
		default:
			if !ok {
				return "", false
			}
		}
	}
	if !basic || !land {
		return "", false
	}
	if !ok {
		return "c", true
	}
	sym := ""
	n := 0
	for _, w := range strings.Fields(right) {
		if s, ok := basicLandSymbols[w]; ok {
			sym = s
			n++
		}
	}
	if n != 1 {
		return "", false
	}
	return sym, true
}

// Fill colors of the big basic land glyphs. They start from the pinline (the border
// around the rules box) of the land frames wl/ul/bl/rl/gl/l, sampled at x=750 just above
// the rules box (y=1262..1268 of 2100), and are darkened like the real 7th edition
// glyphs, which are darker than the border. Forest follows the reference scan
// (Scryfall 7ed/328, about #2f7a45; the gl pinline is #058145). The white pinline of wl
// (#f3f5ef) is replaced by a tan, as it would vanish on the cream rules box.
var basicGlyphColors = map[string]color.NRGBA{
	"w": {0xb3, 0xa0, 0x70, 0xff}, // wl pinline #f3f5ef, rules box #e6d0a2
	"u": {0x3b, 0x70, 0x90, 0xff}, // ul pinline #4681a3, rules box #adccd4
	"b": {0x3b, 0x3a, 0x33, 0xff}, // bl pinline #2b2921, rules box #919e9a
	"r": {0xc0, 0x4a, 0x35, 0xff}, // rl pinline #df5d43, rules box #f9c2af
	"g": {0x2f, 0x7a, 0x45, 0xff}, // gl pinline #058145, rules box #bad290
	"c": {0xb0, 0x7a, 0x2c, 0xff}, // l pinline #f3ad20, rules box #dc9c5a
}

// Basic glyph emboss: shadow and highlight are the glyph shifted by this fraction of the
// card width, drawn with these alphas (0-255) under the filled glyph.
const (
	basicEmbossOffset   = 0.004
	basicShadowAlpha    = 120
	basicHighlightAlpha = 110
	basicGlyphFitW      = 0.28 // glyph bounding box fits this fraction of the card width...
	basicGlyphFitH      = 0.20 // ...and of the card height, keeping its aspect ratio
)

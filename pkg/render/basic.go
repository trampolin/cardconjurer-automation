package render

import "strings"

// basicLandSymbols maps basic land subtypes to the mana symbol file stem.
var basicLandSymbols = map[string]string{
	"Plains": "w", "Island": "u", "Swamp": "b", "Mountain": "r", "Forest": "g", "Wastes": "c",
}

// basicWatermarkBox is where CardConjurer puts the big symbol of basic lands
// (packSeventh.js).
var basicWatermarkBox = fbox{0.3354, 0.6239, 0.33, 0.2386}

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

// basicSymbolFile returns the embedded symbol file stem for a basic land color symbol.
func basicSymbolFile(sym string, old bool) string {
	if old && sym != "c" {
		return "old/old" + sym
	}
	return sym
}

package render

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// frameSpec names the frame PNG (file stem, e.g. "g", "wl") used for each layer.
// It mirrors the result of CardConjurer's cardFrameProperties(..., 'Seventh')
// (creator-23.js:577).
type frameSpec struct {
	Frame      string // frame and border layers
	Pinline    string // pinline and textbox trim layers
	Rules      string // rules box layer
	RulesRight string // rules box layer for the right half (two-color lands), or ""

	// FrameRight is the stone (border and frame layers) of the right half of a
	// two-color hybrid card, blended in over the soft ramp; "" for every other card.
	FrameRight string
	// PinlineRight does the same for the pinline and trim layers (always set with
	// FrameRight).
	PinlineRight string
}

// layer is one masked frame PNG.
type layer struct {
	File      string // frame PNG stem
	Mask      string // mask SVG stem: border, trim, frame, rules, pinline
	RightHalf bool   // restrict the layer to the right half (soft transition)
}

// layers returns the layers from bottom to top, following autoSeventhEditionFrame
// (creator-23.js:1465): border, textbox pinline, frame, rules (left), rules (right),
// pinline.
func (s frameSpec) layers() []layer {
	ls := []layer{{File: s.Frame, Mask: "border"}}
	if s.FrameRight != "" {
		ls = append(ls, layer{File: s.FrameRight, Mask: "border", RightHalf: true})
	}
	ls = append(ls, layer{File: s.Pinline, Mask: "trim"})
	if s.PinlineRight != "" {
		ls = append(ls, layer{File: s.PinlineRight, Mask: "trim", RightHalf: true})
	}
	ls = append(ls, layer{File: s.Frame, Mask: "frame"})
	if s.FrameRight != "" {
		ls = append(ls, layer{File: s.FrameRight, Mask: "frame", RightHalf: true})
	}
	ls = append(ls, layer{File: s.Rules, Mask: "rules"})
	if s.RulesRight != "" {
		ls = append(ls, layer{File: s.RulesRight, Mask: "rules", RightHalf: true})
	}
	ls = append(ls, layer{File: s.Pinline, Mask: "pinline"})
	if s.PinlineRight != "" {
		ls = append(ls, layer{File: s.PinlineRight, Mask: "pinline", RightHalf: true})
	}
	return ls
}

// hybridSymbolRe matches a two-color hybrid mana symbol {A/B} or {A/B/P}.
var hybridSymbolRe = regexp.MustCompile(`\{([WUBRG])/([WUBRG])(?:/P)?\}`)

// hasHybridPair reports whether the mana cost has a two-color hybrid symbol (two
// distinct WUBRG letters, optionally Phyrexian) made of exactly the two given colors.
// Mono-hybrid {2/W} and Phyrexian {W/P} do not match.
func hasHybridPair(manaCost string, colors []string) bool {
	if len(colors) != 2 {
		return false
	}
	for _, m := range hybridSymbolRe.FindAllStringSubmatch(manaCost, -1) {
		a, b := m[1], m[2]
		if a != b && (a == colors[0] && b == colors[1] || a == colors[1] && b == colors[0]) {
			return true
		}
	}
	return false
}

// pairsToSwap lists the two-color orders CardConjurer reverses (creator-23.js:579-592).
var pairsToSwap = map[string]bool{
	"UW": true, "BW": true, "RB": true, "GB": true, "BU": true,
	"RU": true, "GR": true, "WR": true, "WG": true, "UG": true,
}

// selectFrame picks the frame layers for a card.
func selectFrame(c Card) (frameSpec, error) {
	if IsSaga(c.TypeLine) {
		return selectSagaFrame(c)
	}
	isLand := strings.Contains(c.TypeLine, "Land")
	src := c.Colors
	if isLand {
		src = c.ColorIdentity
	}
	colors, err := normalizeColors(src)
	if err != nil {
		return frameSpec{}, err
	}
	if len(colors) == 2 && pairsToSwap[colors[0]+colors[1]] {
		colors[0], colors[1] = colors[1], colors[0]
	}

	var rules string
	if isLand {
		if len(colors) == 0 || len(colors) > 2 {
			rules = "l"
		} else {
			rules = strings.ToLower(colors[0]) + "l"
		}
	} else {
		switch {
		case len(colors) == 1:
			rules = strings.ToLower(colors[0])
		case len(colors) >= 2:
			rules = "m"
		case strings.Contains(c.TypeLine, "Artifact"):
			rules = "a"
		default:
			rules = "c"
		}
	}

	spec := frameSpec{Rules: rules, Pinline: rules, Frame: rules}
	if !isLand && len(colors) == 2 && hasHybridPair(strings.ToUpper(c.ManaCost), colors) {
		// Retro hybrid look: the stone, pinline, trim and rules box all blend from the
		// first to the second color (like a two-color land's rules box).
		spec.Frame = strings.ToLower(colors[0])
		spec.FrameRight = strings.ToLower(colors[1])
		spec.Pinline, spec.PinlineRight = spec.Frame, spec.FrameRight
		spec.Rules, spec.RulesRight = spec.Frame, spec.FrameRight
	}
	if isLand {
		spec.Frame = "l"
		if len(colors) == 2 {
			spec.RulesRight = strings.ToLower(colors[1]) + "l"
			spec.Pinline = "l"
		} else if len(colors) > 2 {
			spec.Pinline = "l"
		}
	}
	return spec, nil
}

// normalizeColors upper-cases, validates and de-duplicates WUBRG color letters.
func normalizeColors(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, c := range in {
		c = strings.ToUpper(strings.TrimSpace(c))
		if c == "" {
			continue
		}
		if len(c) != 1 || !strings.Contains("WUBRG", c) {
			return nil, fmt.Errorf("color %q: %w", c, ErrUnsupported)
		}
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b string) int {
		return strings.Index("WUBRG", a) - strings.Index("WUBRG", b)
	})
	return out, nil
}

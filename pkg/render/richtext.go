package render

import (
	"fmt"
	"io/fs"
	"strings"
	"unicode"
)

// curlyQuotes turns straight quotes into typographic ones (CardConjurer does the same
// on import).
func curlyQuotes(s string) string {
	var b strings.Builder
	var prev rune
	for i, r := range s {
		opening := i == 0 || strings.ContainsRune(" \t\n([{\u2014", prev)
		switch {
		case r == '\'' && opening:
			b.WriteRune('\u2018')
		case r == '\'':
			b.WriteRune('\u2019')
		case r == '"' && opening:
			b.WriteRune('\u201c')
		case r == '"':
			b.WriteRune('\u201d')
		default:
			b.WriteRune(r)
		}
		prev = r
	}
	return b.String()
}

// hybridSymbols are drawn 1.2x as large by CardConjurer (creator-23.js:327-329).
var hybridSymbols = map[string]bool{}

func init() {
	for _, k := range []string{
		"wu", "wb", "ub", "ur", "br", "bg", "rg", "rw", "gw", "gu",
		"2w", "2u", "2b", "2r", "2g", "wp", "up", "bp", "rp", "gp", "p",
		"wup", "wbp", "ubp", "urp", "brp", "bgp", "rgp", "rwp", "gwp", "gup",
		"purplew", "purpleu", "purpleb", "purpler", "purpleg", "2purple", "purplep",
		"cw", "cu", "cb", "cr", "cg",
	} {
		hybridSymbols[k] = true
	}
}

// symbolScale returns the width and height factors of a symbol relative to a normal one.
func symbolScale(key string) (w, h float64) {
	switch {
	case hybridSymbols[key]:
		return 1.2, 1.2
	case key == "chaos":
		return 1.2, 1
	case key == "tk":
		return 0.8, 1
	}
	return 1, 1
}

func symbolExists(key string) bool {
	if key == "" || strings.ContainsAny(key, "/\\") {
		return false
	}
	_, err := fs.Stat(assetFS, "assets/symbols/"+key+".svg")
	return err == nil
}

func reverseString(s string) string {
	r := []rune(s)
	for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
		r[i], r[j] = r[j], r[i]
	}
	return string(r)
}

// symbolKey maps a Scryfall symbol code ("T", "W/U", "2/W") to the embedded symbol file
// stem. Unknown symbols return ErrUnsupported.
func symbolKey(code string) (string, error) {
	k := strings.ToLower(strings.ReplaceAll(code, "/", ""))
	switch k {
	case "q":
		k = "untap"
	case "\u221e":
		k = "inf"
	}
	if symbolExists(k) {
		return k, nil
	}
	if rev := reverseString(k); symbolExists(rev) {
		return rev, nil
	}
	return "", fmt.Errorf("mana symbol {%s}: %w", code, ErrUnsupported)
}

// tokenizeInline splits text into words, spaces and {symbols}. "\r" is dropped and every
// other whitespace rune (tab, newline, no-break space, ...) becomes a space; callers
// split paragraphs on "\n" before calling, so a newline here (one-line fields) is a
// space.
func tokenizeInline(text string, italic bool) ([]segment, error) {
	var segs []segment
	var word strings.Builder
	flushWord := func() {
		if word.Len() > 0 {
			segs = append(segs, segment{Kind: segWord, Text: word.String(), Italic: italic})
			word.Reset()
		}
	}
	rs := []rune(text)
	for i := 0; i < len(rs); i++ {
		switch r := rs[i]; {
		case r == '\r':
		case unicode.IsSpace(r):
			flushWord()
			segs = append(segs, segment{Kind: segSpace, Text: " ", Italic: italic})
		case r == '{':
			end := -1
			for j := i + 1; j < len(rs); j++ {
				if rs[j] == '}' {
					end = j
					break
				}
			}
			if end < 0 {
				return nil, fmt.Errorf("unclosed '{' in %q: %w", text, ErrUnsupported)
			}
			flushWord()
			key, err := symbolKey(string(rs[i+1 : end]))
			if err != nil {
				return nil, err
			}
			segs = append(segs, segment{Kind: segSymbol, Symbol: key, Italic: italic})
			i = end
		default:
			word.WriteRune(r)
		}
	}
	flushWord()
	return segs, nil
}

// parseManaCost converts a Scryfall mana cost like "{3}{W}{W}" into symbol segments.
func parseManaCost(cost string) ([]segment, error) {
	segs, err := tokenizeInline(strings.TrimSpace(cost), false)
	if err != nil {
		return nil, fmt.Errorf("mana cost %q: %w", cost, err)
	}
	out := segs[:0]
	for _, s := range segs {
		switch s.Kind {
		case segSymbol:
			out = append(out, s)
		case segWord:
			return nil, fmt.Errorf("mana cost %q: unexpected %q: %w", cost, s.Text, ErrUnsupported)
		}
	}
	return out, nil
}

// abilityWordExemptions are prefixes before " — " that are not italic ability words.
var abilityWordExemptions = map[string]bool{
	"Boast": true, "Cycling": true, "Equip": true, "Escape": true, "Prize": true,
	"Prototype": true, "Companion": true, "I": true, "II": true, "III": true, "IV": true,
}

// italicMask marks the bytes of a rules paragraph that are italic: reminder text in
// parentheses and an ability word before " — " (CardConjurer, creator-23.js:4802).
// An unclosed "(" does not start italics (the text after it stays roman).
// On a modal bullet line (leading "•" plus spaces/tabs) the ability/flavor-word rule
// applies to the text after the bullet.
func italicMask(p string) []bool {
	mask := make([]bool, len(p))
	// A modal bullet line: the bullet and following spaces stay roman, the rule
	// applies to the text after them.
	base := 0
	if strings.HasPrefix(p, "\u2022") {
		base = len("\u2022")
		for base < len(p) && (p[base] == ' ' || p[base] == '\t') {
			base++
		}
	}
	if idx := strings.Index(p, " \u2014 "); idx > base {
		prefix := p[base:idx]
		// The bullet check only matters for a doubled bullet "•• X — ", which stays roman.
		if !strings.ContainsAny(prefix, "\"(\u201c{") && !abilityWordExemptions[prefix] &&
			!strings.HasPrefix(prefix, "Choose") && !strings.HasPrefix(prefix, "\u2022") {
			for i := base; i < idx; i++ {
				mask[i] = true
			}
		}
	}
	for i := 0; i < len(p); i++ {
		if p[i] != '(' {
			continue
		}
		end := strings.IndexByte(p[i:], ')')
		if end < 0 {
			break
		}
		for j := i; j <= i+end; j++ {
			mask[j] = true
		}
		i += end
	}
	return mask
}

// tokenizeRulesParagraph tokenizes one Oracle paragraph with italic reminder text.
func tokenizeRulesParagraph(p string) ([]segment, error) {
	p = curlyQuotes(p)
	mask := italicMask(p)
	var segs []segment
	for start := 0; start < len(p); {
		end := start
		for end < len(p) && mask[end] == mask[start] {
			end++
		}
		part, err := tokenizeInline(p[start:end], mask[start])
		if err != nil {
			return nil, err
		}
		segs = append(segs, part...)
		start = end
	}
	return segs, nil
}

// buildRulesParagraphs turns Oracle text and flavor text into paragraphs: one per
// Oracle line, then the italic flavor text after a small gap (no flavor bar in the
// 7th edition frame). In flavor text "*" toggles italics: text is italic by default and
// each "*" switches to roman and back, per line (an odd number of "*" leaves the rest of
// that line roman). Reminder text in oracle text is only italic between "(" and ")";
// an unclosed "(" is left roman.
func buildRulesParagraphs(oracle, flavor string) ([]paragraph, error) {
	var paras []paragraph
	if strings.TrimSpace(oracle) != "" {
		for _, line := range strings.Split(oracle, "\n") {
			segs, err := tokenizeRulesParagraph(line)
			if err != nil {
				return nil, err
			}
			paras = append(paras, paragraph{Segs: segs, Gap: gapParagraph})
		}
	}
	if strings.TrimSpace(flavor) != "" {
		if n := len(paras); n > 0 {
			paras[n-1].Gap = gapFlavor
		}
		// In flavor text "*" toggles roman (emphasis) inside the italic text.
		for _, line := range strings.Split(curlyQuotes(flavor), "\n") {
			var segs []segment
			for i, part := range strings.Split(line, "*") {
				ss, err := tokenizeInline(part, i%2 == 0)
				if err != nil {
					return nil, err
				}
				segs = append(segs, ss...)
			}
			paras = append(paras, paragraph{Segs: segs, Gap: gapNone})
		}
	}
	if n := len(paras); n > 0 {
		paras[n-1].Gap = gapNone
	}
	return paras, nil
}

package common

import (
	"strings"
)

// This file is the single source of truth for rendered card file names and
// MPC Autofill ids. Both pkg/cardconjurer (download target, skip-existing
// check) and pkg/mpc (<id>, <name>) call these functions.

// translit maps lowercase Latin letters with diacritics (and a few ligatures)
// to their ASCII spelling.
var translit = buildTranslit(map[string]string{
	"àáâãäåāăą":  "a",
	"æ":          "ae",
	"çćĉċč":      "c",
	"ďđð":        "d",
	"èéêëēĕėęě":  "e",
	"ĝğġģ":       "g",
	"ĥħ":         "h",
	"ìíîïĩīĭįı":  "i",
	"ĳ":          "ij",
	"ĵ":          "j",
	"ķ":          "k",
	"ĺļľŀł":      "l",
	"ñńņňŉ":      "n",
	"òóôõöøōŏő":  "o",
	"œ":          "oe",
	"ŕŗř":        "r",
	"śŝşš":       "s",
	"ß":          "ss",
	"ţťŧ":        "t",
	"þ":          "th",
	"ùúûüũūŭůűų": "u",
	"ŵ":          "w",
	"ýÿŷ":        "y",
	"źżž":        "z",
})

func buildTranslit(groups map[string]string) map[rune]string {
	m := make(map[rune]string)
	for letters, ascii := range groups {
		for _, r := range letters {
			m[r] = ascii
		}
	}
	return m
}

// SanitizeName turns a card name into a lowercase ASCII file name part: letters
// with diacritics are transliterated, spaces become underscores, every other
// character except [a-z0-9_] (apostrophes, hyphens, punctuation) is dropped.
// Runs of underscores collapse to one and leading/trailing ones are trimmed.
// Names in non-Latin scripts (Cyrillic, CJK, ...) have no mapping and sanitize
// to the empty string (or just the Latin parts).
func SanitizeName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('_')
		default:
			if s, ok := translit[r]; ok {
				b.WriteString(s)
			}
		}
	}
	return collapseUnderscores(b.String())
}

// collapseUnderscores merges runs of "_" and trims them from both ends.
func collapseUnderscores(s string) string {
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '_' })
	return strings.Join(parts, "_")
}

// SanitizeToken sanitizes a set code or collector number: lowercase, only
// [a-z0-9], and "★" becomes "star" so "263" and "263★" stay distinct.
func SanitizeToken(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '★':
			b.WriteString("star")
		}
	}
	return b.String()
}

// CardStem returns "<name>_<set>_<collector>", e.g. "sol_ring_c21_263". It is
// the MPC <id> and the file name without project prefix and extension. Empty
// parts are skipped, so the stem never has leading, trailing or double
// underscores. A name in a non-Latin script sanitizes to empty, and the stem
// then falls back to "<set>_<collector>".
func CardStem(c CardInfo) string {
	parts := make([]string, 0, 3)
	for _, p := range []string{SanitizeName(c.GetNameFront()), SanitizeToken(c.GetSet()), SanitizeToken(c.GetCollectorNumber())} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "_")
}

// CardFileName returns "<project>_<stem>.png", the rendered card file name and
// the MPC <name>.
func CardFileName(project string, c CardInfo) string {
	return project + "_" + CardStem(c) + ".png"
}

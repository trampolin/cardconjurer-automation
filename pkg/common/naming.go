package common

import (
	"strings"
)

// This file is the single source of truth for rendered card file names and
// MPC Autofill ids. Both pkg/pipeline (output file name,
// skip-existing check) and pkg/mpc (<id>, <name>) call these functions.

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
// the file name without project prefix and extension (pkg/mpc writes the
// absolute PNG path as the MPC <id>, not the stem). Empty
// parts are skipped, so the stem never has leading, trailing or double
// underscores. A name in a non-Latin script sanitizes to empty, and the stem
// then falls back to "<set>_<collector>".
func CardStem(c CardInfo) string {
	return faceStem(c.GetNameFront(), c)
}

// faceStem joins the sanitized face name with the printing, skipping empty parts.
func faceStem(faceName string, c CardInfo) string {
	parts := make([]string, 0, 3)
	for _, p := range []string{SanitizeName(faceName), SanitizeToken(c.GetSet()), SanitizeToken(c.GetCollectorNumber())} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "_")
}

// CardStemBack is the stem of the back face image: the same rules as CardStem
// applied to the back face name. If it would equal the front stem (identical or
// non-Latin face names), "_back" is appended so the two files never collide.
func CardStemBack(c CardInfo) string {
	return CardStemBackFace(c, c.GetNameBack())
}

// CardStemBackFace is CardStemBack for an explicit back face name. Scryfall's back
// face name is the source of truth for double-faced cards (a decklist row may name
// only the front), so the pipeline, pkg/mpc and pkg/api pass it here. An empty
// backName falls back to the decklist's back name.
func CardStemBackFace(c CardInfo, backName string) string {
	if backName == "" {
		backName = c.GetNameBack()
	}
	stem := faceStem(backName, c)
	if stem == CardStem(c) {
		stem += "_back"
	}
	return stem
}

// SanitizeProjectName turns a project name (usually the decklist file name
// without extension) into a safe file name prefix. It applies SanitizeName, so
// the result never contains a path separator, and falls back to "project" if
// nothing is left. It is idempotent.
func SanitizeProjectName(name string) string {
	if s := SanitizeName(name); s != "" {
		return s
	}
	return fallbackProjectName
}

// fallbackProjectName is used when a project name sanitizes to nothing.
const fallbackProjectName = "project"

// IsFallbackProjectName reports whether name sanitizes to empty, i.e.
// SanitizeProjectName would return the fallback for it.
func IsFallbackProjectName(name string) bool {
	return SanitizeName(name) == ""
}

// CardFileName returns "<project>_<stem>.png", the rendered card file name and
// the MPC <name>. The project is passed through SanitizeProjectName.
func CardFileName(project string, c CardInfo) string {
	return SanitizeProjectName(project) + "_" + CardStem(c) + ".png"
}

// CardFileNameBack returns "<project>_<back stem>.png", the file name of the
// back face of a double-faced card.
func CardFileNameBack(project string, c CardInfo) string {
	return SanitizeProjectName(project) + "_" + CardStemBack(c) + ".png"
}

// CardFileNameBackFace is CardFileNameBack for an explicit back face name (see
// CardStemBackFace).
func CardFileNameBackFace(project string, c CardInfo, backName string) string {
	return SanitizeProjectName(project) + "_" + CardStemBackFace(c, backName) + ".png"
}

// doubleFacedLayouts are the Scryfall layouts whose faces are two physical
// sides of one card. Split, adventure, flip and aftermath cards also have
// card_faces but are printed on one side.
var doubleFacedLayouts = map[string]struct{}{
	"transform":          {},
	"modal_dfc":          {},
	"double_faced_token": {},
	"reversible_card":    {},
	"battle":             {},
}

// IsDoubleFacedLayout reports whether a card with this Scryfall layout has a
// separate back face image.
func IsDoubleFacedLayout(layout string) bool {
	_, ok := doubleFacedLayouts[strings.ToLower(strings.TrimSpace(layout))]
	return ok
}

package scryfall

import (
	"image"
	"slices"
	"strings"

	"cardconjurer-automation/pkg/render"
)

// Scryfall's art_crop of a creature saga (the Final Fantasy "Summon" frame) is a tall
// 312 x 752 image that still contains printed parts of the card: a full-width reminder
// text strip and its dark rule at the top, and the type line bar at the bottom. The
// fractions below were measured on the real crops in testdata/artcrop (fin 36, fin 77,
// fin 133 back, fic 60, fin 359 borderless; see TestCreatureSagaArtRealCrops, which
// logs the rows): the top rule ends at y 97-98 of 752 (13%) on the four regular crops,
// so 0.14 (105 px) leaves a margin. Borderless crops have no top strip (art starts at
// y 0): no top trim. All crops: the type line bar starts at about y 667 of 752 (88.7%),
// so keeping rows up to 0.875 (658 px) cuts it with a margin.
const (
	creatureSagaTopTrim     = 0.14
	creatureSagaBottomStart = 0.875
)

// IsCreatureSaga reports whether the type line is a creature saga: the Saga subtype
// (same rule as the renderer) and the Creature type before the em dash.
func IsCreatureSaga(typeLine string) bool {
	if !render.IsSaga(typeLine) {
		return false
	}
	types, _, _ := strings.Cut(typeLine, "\u2014")
	return slices.Contains(strings.Fields(types), "Creature")
}

// CreatureSagaArt trims the printed text strips off the Scryfall art_crop of a
// creature saga face: the type line bar at the bottom always, the reminder text strip
// at the top unless the printing is borderless (its crop has no top strip). Use it
// only for the Scryfall fallback art, never for custom artwork. An image too small to
// trim is returned unchanged.
func CreatureSagaArt(img image.Image, borderless bool) image.Image {
	b := img.Bounds()
	top := b.Min.Y
	if !borderless {
		top += int(float64(b.Dy()) * creatureSagaTopTrim)
	}
	bottom := b.Min.Y + int(float64(b.Dy())*creatureSagaBottomStart)
	if bottom-top < 8 {
		return img
	}
	return subImage(img, image.Rect(b.Min.X, top, b.Max.X, bottom))
}

package scryfall

import (
	"image"
	"testing"
)

func TestSplitArtHalvesEdgeSizes(t *testing.T) {
	tests := []struct {
		name       string
		w, h       int
		wantW1, w2 int
	}{
		{"even", 4, 2, 2, 2},
		{"odd", 5, 2, 2, 3},
		{"width 2", 2, 3, 1, 1},
		{"width 1", 1, 3, 0, 1},
		{"zero size", 0, 0, 0, 0},
		{"zero height", 6, 0, 0, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			img := image.NewRGBA(image.Rect(0, 0, tc.w, tc.h))
			a, b := SplitArtHalves(img)
			if a.Bounds().Dx() != tc.wantW1 || b.Bounds().Dx() != tc.w2 {
				t.Errorf("widths = %d, %d; want %d, %d", a.Bounds().Dx(), b.Bounds().Dx(), tc.wantW1, tc.w2)
			}
			// image.Rect collapses an empty rectangle to zero size.
			if a.Bounds().Dx() > 0 && b.Bounds().Dx() > 0 &&
				(a.Bounds().Dy() != tc.h || b.Bounds().Dy() != tc.h) {
				t.Errorf("heights = %d, %d; want %d", a.Bounds().Dy(), b.Bounds().Dy(), tc.h)
			}
		})
	}
}

func TestSplitArtHalvesNonZeroOriginAndNonSubImager(t *testing.T) {
	src := image.NewRGBA(image.Rect(10, 5, 14, 7))
	a, b := SplitArtHalves(src)
	if a.Bounds() != image.Rect(10, 5, 12, 7) || b.Bounds() != image.Rect(12, 5, 14, 7) {
		t.Errorf("bounds = %v, %v", a.Bounds(), b.Bounds())
	}
	// image.Uniform has no SubImage and infinite bounds; must not panic.
	u := image.NewNRGBA64(image.Rect(0, 0, 4, 2))
	SplitArtHalves(u)
}

func TestToRenderSplitColorFallbacks(t *testing.T) {
	c := Card{Layout: "split", Name: "A // B", Colors: []string{"W"}, Artist: "Top",
		CardFaces: []CardFace{
			{Name: "A", ManaCost: "{R/G}"},
			{Name: "B", ManaCost: "{3}", Colors: []string{"U"}, Artist: "Own"},
		}}
	rc, err := toRenderSplit(c)
	if err != nil {
		t.Fatal(err)
	}
	if len(rc.Halves) != 2 || rc.Halves[0].Colors[0] != "W" || rc.Halves[1].Colors[0] != "U" ||
		rc.Halves[0].Artist != "Top" || rc.Halves[1].Artist != "Own" {
		t.Errorf("halves = %+v", rc.Halves)
	}
	// Mutating a half's colors must not alias the card's.
	rc.Halves[0].Colors[0] = "X"
	if c.Colors[0] != "W" {
		t.Error("colors aliased")
	}
}

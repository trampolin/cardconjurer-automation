package scryfall

import (
	"image"
	"image/color"
	_ "image/jpeg" // decoder for the testdata crops
	"os"
	"path/filepath"
	"testing"
)

type sagaCrop struct {
	file       string
	borderless bool
}

var sagaCrops = []sagaCrop{
	{"fin-36-knights-of-round.jpg", false},
	{"fin-77-leviathan.jpg", false},
	{"fin-133-ifrit-back.jpg", false},
	{"fic-60-esper-valigarmanda.jpg", false},
	{"fin-359-knights-of-round-borderless.jpg", true},
}

func loadCrop(t *testing.T, name string) image.Image {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "artcrop", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() // read only
	img, _, err := image.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// rowLuma returns the mean luma (0-255) of row y of img.
func rowLuma(img image.Image, y int) float64 {
	b := img.Bounds()
	sum := 0.0
	for x := b.Min.X; x < b.Max.X; x++ {
		c := color.GrayModel.Convert(img.At(x, y)).(color.Gray)
		sum += float64(c.Y)
	}
	return sum / float64(b.Dx())
}

func TestIsCreatureSaga(t *testing.T) {
	for _, tc := range []struct {
		typeLine string
		want     bool
	}{
		{"Enchantment Creature — Saga Knight", true},
		{"Enchantment Creature — Saga Dragon", true},
		{"Enchantment — Saga", false},
		{"Creature — Elf", false},
		{"Enchantment Creature — Knight", false},
		{"Creature Saga", false}, // no subtype separator
		{"", false},
	} {
		if got := IsCreatureSaga(tc.typeLine); got != tc.want {
			t.Errorf("IsCreatureSaga(%q) = %v, want %v", tc.typeLine, got, tc.want)
		}
	}
}

// Measured rows of the 745x? art_crop fixtures (first line of each comment is the
// luma detector result; the detector is a full-width dark row next to light rows).
// topRuleEnd is the last row of the rule under the top text strip; barRuleStart is the
// first row of the dark rule above the type line bar. The two fin-133/fic-60 top values
// are the detector's, within the eyeballed 97-101 range; the larger one is used so the
// assertion is the stricter.
var sagaCropRows = map[string]struct{ topRuleEnd, barRuleStart int }{
	"fin-36-knights-of-round.jpg":             {98, 670},
	"fin-77-leviathan.jpg":                    {98, 670},
	"fin-133-ifrit-back.jpg":                  {101, 664},
	"fic-60-esper-valigarmanda.jpg":           {101, 670},
	"fin-359-knights-of-round-borderless.jpg": {0, 690}, // borderless: no top strip
}

func TestCreatureSagaArtRealCrops(t *testing.T) {
	for _, tc := range sagaCrops {
		t.Run(tc.file, func(t *testing.T) {
			src := loadCrop(t, tc.file)
			sb := src.Bounds()
			got := CreatureSagaArt(src, tc.borderless)
			gb := got.Bounds()
			rows := sagaCropRows[tc.file]
			if gb.Dx() != sb.Dx() {
				t.Fatalf("width %d, want %d", gb.Dx(), sb.Dx())
			}
			// The trim must start clear of the top rule and end clear of the bar rule,
			// checked against the measured constants, not the trim formula.
			if tc.borderless {
				if gb.Min.Y != sb.Min.Y {
					t.Errorf("borderless crop lost its top rows: starts at %d", gb.Min.Y)
				}
			} else if gb.Min.Y < rows.topRuleEnd+3 {
				t.Errorf("trim starts at y=%d, want at least 3 px after the top rule end %d", gb.Min.Y, rows.topRuleEnd)
			}
			if gb.Max.Y > rows.barRuleStart-4 {
				t.Errorf("trim ends at y=%d, want at least 4 px before the bar rule start %d", gb.Max.Y, rows.barRuleStart)
			}
			if gb.Dy() < sb.Dy()*7/10 {
				t.Errorf("art too small: %v from %v", gb, sb)
			}
		})
	}
}

func TestCreatureSagaArtSynthetic(t *testing.T) {
	src := image.NewRGBA(image.Rect(10, 20, 110, 220)) // 100 x 200, non-zero origin
	for _, borderless := range []bool{false, true} {
		got := CreatureSagaArt(src, borderless)
		top := 20
		if !borderless {
			top += int(200 * creatureSagaTopTrim)
		}
		if b := got.Bounds(); b.Min.Y != top || b.Max.Y != 20+int(200*creatureSagaBottomStart) || b.Min.X != 10 || b.Max.X != 110 {
			t.Errorf("borderless=%v: bounds %v", borderless, b)
		}
	}
	// Degenerate sizes never produce an empty image.
	tiny := image.NewRGBA(image.Rect(0, 0, 4, 4))
	if got := CreatureSagaArt(tiny, false); got.Bounds() != tiny.Bounds() {
		t.Errorf("tiny image changed: %v", got.Bounds())
	}
}

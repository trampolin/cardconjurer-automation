package scryfall

import (
	"errors"
	"image"
	"image/color"
	"testing"

	"cardconjurer-automation/pkg/render"
)

func splitTestCard() Card {
	return Card{
		Name: "Fire // Ice", Layout: "split", Set: "apc", CollectorNumber: "128",
		Colors: []string{"R", "U"}, ColorIdentity: []string{"R", "U"}, Artist: "Franz Vohwinkel",
		CardFaces: []CardFace{
			{Name: "Fire", ManaCost: "{1}{R}", TypeLine: "Instant", OracleText: "Fire deals 2 damage.", Artist: "David Martin"},
			{Name: "Ice", ManaCost: "{1}{U}", TypeLine: "Instant", OracleText: "Tap target permanent.\nDraw a card."},
		},
	}
}

func TestToRenderFacesSplit(t *testing.T) {
	faces, err := ToRenderFaces(splitTestCard())
	if err != nil {
		t.Fatal(err)
	}
	if len(faces) != 1 {
		t.Fatalf("got %d renders, want 1", len(faces))
	}
	c := faces[0]
	if c.Name != "Fire // Ice" || len(c.Halves) != 2 {
		t.Fatalf("card = %+v", c)
	}
	fire, ice := c.Halves[0], c.Halves[1]
	if fire.Name != "Fire" || fire.ManaCost != "{1}{R}" || fire.TypeLine != "Instant" || fire.OracleText != "Fire deals 2 damage." {
		t.Errorf("fire = %+v", fire)
	}
	if fire.Artist != "David Martin" || ice.Artist != "Franz Vohwinkel" {
		t.Errorf("artists = %q, %q (face artist, else card artist)", fire.Artist, ice.Artist)
	}
	if len(fire.Colors) != 2 || len(ice.ColorIdentity) != 2 {
		t.Errorf("card colors must be the fallback of each half: %v %v", fire.Colors, ice.ColorIdentity)
	}
	if fire.Face != (render.Face{}) || ice.Face != (render.Face{}) {
		t.Error("halves must not be double-faced")
	}
}

func TestToRenderFacesSplitErrors(t *testing.T) {
	tests := []struct {
		name        string
		mod         func(*Card)
		unsupported bool
	}{
		{"aftermath", func(c *Card) { c.Keywords = []string{"Aftermath"} }, true},
		{"three faces", func(c *Card) { c.CardFaces = append(c.CardFaces, CardFace{Name: "C"}) }, true},
		{"one face", func(c *Card) { c.CardFaces = c.CardFaces[:1] }, false},
		{"no faces", func(c *Card) { c.CardFaces = nil }, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := splitTestCard()
			tc.mod(&c)
			_, err := ToRenderFaces(c)
			if err == nil {
				t.Fatal("want an error")
			}
			if got := errors.Is(err, render.ErrUnsupported); got != tc.unsupported {
				t.Errorf("ErrUnsupported = %v, want %v (%v)", got, tc.unsupported, err)
			}
		})
	}
}

func TestSplitArtHalves(t *testing.T) {
	red := color.RGBA{255, 0, 0, 255}
	blue := color.RGBA{0, 0, 255, 255}
	for _, w := range []int{754, 860, 7} {
		img := image.NewRGBA(image.Rect(0, 0, w, 10))
		for y := 0; y < 10; y++ {
			for x := 0; x < w; x++ {
				if x < w/2 {
					img.SetRGBA(x, y, red)
				} else {
					img.SetRGBA(x, y, blue)
				}
			}
		}
		first, second := SplitArtHalves(img)
		fb, sb := first.Bounds(), second.Bounds()
		if fb.Dx()+sb.Dx() != w || fb.Dy() != 10 || sb.Dy() != 10 {
			t.Errorf("w=%d: halves %v and %v", w, fb, sb)
		}
		if first.At(fb.Min.X, 0) != red || first.At(fb.Max.X-1, 9) != red {
			t.Errorf("w=%d: first half is not the left part", w)
		}
		if second.At(sb.Min.X, 0) != blue || second.At(sb.Max.X-1, 9) != blue {
			t.Errorf("w=%d: second half is not the right part", w)
		}
	}
}

// A type without SubImage is copied.
type plainImage struct{ image.Image }

func TestSplitArtHalvesPlainImage(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 2))
	src.SetRGBA(3, 1, color.RGBA{9, 9, 9, 255})
	first, second := SplitArtHalves(plainImage{src})
	if first.Bounds().Dx() != 2 || second.Bounds().Dx() != 2 {
		t.Fatalf("bounds %v %v", first.Bounds(), second.Bounds())
	}
	if got := second.At(1, 1); got != (color.RGBA{9, 9, 9, 255}) {
		t.Errorf("pixel = %v", got)
	}
}

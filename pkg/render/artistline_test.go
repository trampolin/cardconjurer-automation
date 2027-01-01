package render

import (
	"bytes"
	"testing"
)

// withArtist returns a copy of c with the artist set on the card and on its halves.
func withArtist(c Card, artist string) Card {
	c.Artist = artist
	if len(c.Halves) > 0 {
		halves := make([]Card, len(c.Halves))
		copy(halves, c.Halves)
		for i := range halves {
			halves[i].Artist = artist
		}
		c.Halves = halves
	}
	return c
}

func TestWithoutArtistLineEmptyArtistIsNoOp(t *testing.T) {
	r := New()
	for _, artist := range []string{"", "   "} {
		c := withArtist(variantFixtures[0].card, artist)
		a, err := r.Render(c, nil)
		if err != nil {
			t.Fatal(err)
		}
		b, err := r.Render(c, nil, WithoutArtistLine())
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(a.Pix, b.Pix) {
			t.Errorf("artist %q: WithoutArtistLine changed the image", artist)
		}
	}
}

func TestWithoutArtistLineAndBottomLine(t *testing.T) {
	r := New()
	withArt := withArtist(variantFixtures[0].card, "Someone")
	noArt := withArtist(variantFixtures[0].card, "")
	both, err := r.Render(withArt, nil, WithoutArtistLine(), WithoutBottomLine())
	if err != nil {
		t.Fatal(err)
	}
	want, err := r.Render(noArt, nil, WithoutBottomLine())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(both.Pix, want.Pix) {
		t.Error("both options differ from a card without artist and bottom line")
	}
	onlyBottom, err := r.Render(withArt, nil, WithoutBottomLine())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(both.Pix, onlyBottom.Pix) {
		t.Error("WithoutArtistLine had no effect next to WithoutBottomLine")
	}
}

func TestWithoutArtistLineSplitBothHalves(t *testing.T) {
	r := New()
	card := withArtist(splitFixtures[0].card, "Someone")
	with, err := r.Render(card, nil)
	if err != nil {
		t.Fatal(err)
	}
	without, err := r.Render(card, nil, WithoutArtistLine())
	if err != nil {
		t.Fatal(err)
	}
	topFooter, bottomFooter, _, _ := splitRegions()
	if regionDiff(with, without, topFooter) == 0 {
		t.Error("top half kept its artist line")
	}
	if regionDiff(with, without, bottomFooter) == 0 {
		t.Error("second (bottom) half kept its artist line")
	}
}

func TestWithoutArtistLine(t *testing.T) {
	cases := []struct {
		name string
		card Card
	}{
		{"normal", variantFixtures[0].card},
		{"planeswalker with loyalty", planeswalkerFixtures[0].card},
		{"saga", sagaHistory},
		{"creature saga", sagaBahamut},
		{"split", splitFixtures[0].card},
		{"dfc face", dfcDelverFront},
		{"dfc planeswalker face", dfcJaceFront},
	}
	r := New()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			with, err := r.Render(withArtist(tc.card, "Someone"), nil)
			if err != nil {
				t.Fatal(err)
			}
			off, err := r.Render(withArtist(tc.card, "Someone"), nil, WithoutArtistLine())
			if err != nil {
				t.Fatal(err)
			}
			none, err := r.Render(withArtist(tc.card, ""), nil)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(off.Pix, none.Pix) {
				t.Error("WithoutArtistLine differs from a card without artist")
			}
			if bytes.Equal(off.Pix, with.Pix) {
				t.Error("WithoutArtistLine did not change the image")
			}
		})
	}
}

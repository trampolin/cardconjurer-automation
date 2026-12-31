package render

import (
	"image"
	"testing"
)

// diffBox returns the bounding box (card pixels) of the pixels that differ between a and b
// inside area (card pixel coordinates); ok is false when nothing differs.
func diffBox(a, b *image.RGBA, area image.Rectangle) (box image.Rectangle, ok bool) {
	bx, by := bleedPx(cardPxW, cardPxH)
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			if a.RGBAAt(bx+x, by+y) == b.RGBAAt(bx+x, by+y) {
				continue
			}
			p := image.Rect(x, y, x+1, y+1)
			if !ok {
				box, ok = p, true
			} else {
				box = box.Union(p)
			}
		}
	}
	return box, ok
}

// darkFrameEdges is frameEdges with a low threshold, so that the dark black frame is found
// too (the card border is pure black).
func darkFrameEdges(img *image.RGBA) (left, bottom int) {
	bx, by := bleedPx(cardPxW, cardPxH)
	lit := func(x, y int) bool {
		c := img.RGBAAt(bx+x, by+y)
		return max(c.R, c.G, c.B) > 6
	}
	left, bottom = -1, -1
	for x := 0; x < cardPxW; x++ {
		if lit(x, 600) {
			left = x
			break
		}
	}
	for y := cardPxH - 1; y >= 0; y-- {
		if lit(1000, y) {
			bottom = y + 1
			break
		}
	}
	return left, bottom
}

// The 8-15 px gaps hold for every frame color, for four abilities (left gap) and for long
// loyalty values (bottom gap, measured on the pixels the loyalty shield really changes).
func TestShieldGapsAllFramesAndLoyalty(t *testing.T) {
	r := New()
	colors := map[string][]string{
		"W": {"W"}, "U": {"U"}, "B": {"B"}, "R": {"R"}, "G": {"G"},
		"gold": {"W", "B"}, "colorless": nil,
	}
	for name, cols := range colors {
		for _, loyalty := range []string{"3", "100", "X"} {
			t.Run(name+"/"+loyalty, func(t *testing.T) {
				c := pwJace // four abilities
				c.Colors, c.ColorIdentity, c.Loyalty = cols, cols, loyalty
				img, err := r.Render(c, nil)
				if err != nil {
					t.Fatal(err)
				}
				noLoy := c
				noLoy.Loyalty = ""
				base, err := r.Render(noLoy, nil)
				if err != nil {
					t.Fatal(err)
				}
				left, bottom := darkFrameEdges(base)
				if left < 0 || bottom < 0 {
					t.Fatalf("frame edges not found: %d %d", left, bottom)
				}
				leftGap := pwCostX*cardPxW - pwCostShieldW*cardPxW/2 - float64(left)
				if leftGap < 8 || leftGap > 15 {
					t.Errorf("left gap %.1f, want 8-15 (frame edge %d)", leftGap, left)
				}
				if right := (pwCostX+pwCostShieldW/2)*cardPxW + pwDropPx; right >= 0.18*cardPxW {
					t.Errorf("ability shields reach x %.1f, want < 0.18 W", right)
				}
				// Loyalty shield pixels: everything that differs in the lower right.
				area := image.Rect(cardPxW/2, cardPxH*8/10, cardPxW, cardPxH)
				box, ok := diffBox(img, base, area)
				if !ok {
					t.Fatal("loyalty shield not drawn")
				}
				if gap := bottom - box.Max.Y; gap < 8 || gap > 15 {
					t.Errorf("bottom gap %d, want 8-15 (frame bottom %d, shield bottom %d)", gap, bottom, box.Max.Y)
				}
			})
		}
	}
}

// The loyalty shield (with its drop shadow) does not touch the artist or bottom line text,
// also with long artist names that make the line wide.
func TestLoyaltyShieldClearOfFooterText(t *testing.T) {
	r := New()
	artists := []string{"Jason Chan", "Eric Deschamps", "Christopher Moeller and Some Very Long Collaborator Name"}
	for _, artist := range artists {
		t.Run(artist, func(t *testing.T) {
			c := pwJace
			c.Artist = artist
			full, err := r.Render(c, nil)
			if err != nil {
				t.Fatal(err)
			}
			c.Artist = ""
			noArtist, err := r.Render(c, nil, WithoutBottomLine())
			if err != nil {
				t.Fatal(err)
			}
			c.Artist = artist
			noBottom, err := r.Render(c, nil, WithoutBottomLine())
			if err != nil {
				t.Fatal(err)
			}
			cx, cy := pwLoyaltyCenter(cardPxW, cardPxH)
			shield := image.Rect(
				int(cx-pwLoyaltyShieldW*cardPxW/2), int(cy-pwLoyaltyShieldH*cardPxH/2),
				int(cx+pwLoyaltyShieldW*cardPxW/2+pwDropPx)+1, int(cy+pwLoyaltyShieldH*cardPxH/2+pwDropPx)+1)
			footer := image.Rect(0, int(artistBox.y*cardPxH)-4, cardPxW, cardPxH)
			// Text ink: pixels changed by the artist line and by the bottom line.
			for name, pair := range map[string][2]*image.RGBA{
				"artist": {noBottom, noArtist},
				"bottom": {full, noBottom},
			} {
				box, ok := diffBox(pair[0], pair[1], footer)
				if !ok {
					t.Fatalf("%s line not drawn", name)
				}
				if box.Overlaps(shield) {
					t.Errorf("%s text %v overlaps the loyalty shield %v", name, box, shield)
				}
			}
		})
	}
}

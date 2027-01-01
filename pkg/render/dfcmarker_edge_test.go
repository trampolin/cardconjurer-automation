package render

import (
	"strings"
	"testing"
)

// A transform back with a mana cost: the triangle sits left of the cost, the title is
// limited left of the triangle, and the card renders differently from one without cost.
func TestTransformBackWithManaCost(t *testing.T) {
	c := dfcDelverBack
	c.ManaCost = "{2}{U}{U}"
	c.Name = "Insectile Aberration With A Rather Long Name Indeed"
	img, err := New().Render(c, nil)
	if err != nil {
		t.Fatal(err)
	}
	noCost := c
	noCost.ManaCost = ""
	img2, err := New().Render(noCost, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(img.Pix) == string(img2.Pix) {
		t.Error("mana cost changed nothing")
	}
	W := float64(cardPxW)
	costW := 3 * 0.05 * W
	cx, _, bw := c.Face.markerBox(cardPxW, cardPxH, costW)
	if right := (manaBox.x+manaBox.w)*W - costW; cx+bw/2 > right {
		t.Errorf("triangle right edge %.1f overlaps the cost starting at %.1f", cx+bw/2, right)
	}
	limit, ok := c.Face.titleLimit(cardPxW, cardPxH, costW)
	if !ok || limit > cx-bw/2 {
		t.Errorf("title limit %.1f (%v) reaches the triangle at %.1f", limit, ok, cx-bw/2)
	}
	if limit <= titleBox.x*W {
		t.Errorf("title limit %.1f leaves no room for the title", limit)
	}
}

// A very long title still renders on every marker style (the title shrinks to fit).
func TestMarkerLongTitleRenders(t *testing.T) {
	long := strings.Repeat("Extraordinarily Lengthy Name ", 3)
	for _, tc := range []struct {
		name string
		card Card
	}{
		{"modal front", mdfcShatterskullFront},
		{"modal back", mdfcShatterskullBack},
		{"modal back with cost", mdfcEsikaBack},
		{"transform front", dfcDelverFront},
		{"transform back", dfcDelverBack},
		{"day/night front", dfcHuntmasterFront},
		{"day/night back", dfcHuntmasterBack},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := tc.card
			c.Name = long
			if _, err := New().Render(c, nil); err != nil {
				t.Fatalf("long title: %v", err)
			}
			short := tc.card
			a, _ := New().Render(c, nil)
			b, _ := New().Render(short, nil)
			if string(a.Pix) == string(b.Pix) {
				t.Error("long title rendered identically to the short one")
			}
		})
	}
}

// The modal marker leaves the title box start after the marker for any title length.
func TestModalTitleBoxClearOfMarker(t *testing.T) {
	W := float64(cardPxW)
	for _, back := range []bool{false, true} {
		f := Face{Kind: FaceModal, Back: back, OtherTypeLine: "Land"}
		cx, _, bw := f.markerBox(cardPxW, cardPxH, 0)
		if nb := faceTitleBox(f).px(cardPxW, cardPxH); nb.x < cx+bw/2 {
			t.Errorf("back=%v: title starts at %.1f, marker ends at %.1f (card %.0f)", back, nb.x, cx+bw/2, W)
		}
	}
}

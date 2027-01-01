package render

import (
	"strings"
	"testing"
)

// A transform back with a mana cost: the title is limited left of the cost exactly as on
// a single-faced card, and the card renders differently from one without cost.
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
	right, costLeft := titleRightEdge(t, c)
	if gap := titleCostGap * cardPxW; right > costLeft-gap+1e-6 {
		t.Errorf("title ends at %.1f, cost starts at %.1f", right, costLeft)
	}
	if right <= titleBox.x*cardPxW {
		t.Errorf("title right edge %.1f leaves no room for the title", right)
	}
}

// A very long title still renders on every face (the title shrinks to fit).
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
		{"werewolf-like front", dfcHuntmasterFront},
		{"werewolf-like back", dfcHuntmasterBack},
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

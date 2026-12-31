package scryfall

import (
	"errors"
	"testing"

	"cardconjurer-automation/pkg/render"
)

func TestToRenderCardLoyaltyValues(t *testing.T) {
	for _, l := range []string{"", "X", "*", "100"} {
		rc, err := ToRenderCard(Card{Name: "P", Layout: "normal", TypeLine: "Planeswalker \u2014 P", Loyalty: l})
		if err != nil {
			t.Fatal(err)
		}
		if rc.Loyalty != l {
			t.Errorf("Loyalty = %q, want %q", rc.Loyalty, l)
		}
	}
}

func TestToRenderCardTransformPlaneswalkerUnsupported(t *testing.T) {
	c := Card{
		Name: "Jace, Vryn's Prodigy // Jace, Telepath Unbound", Layout: "transform",
		CardFaces: []CardFace{
			{Name: "Jace, Vryn's Prodigy", TypeLine: "Legendary Creature \u2014 Human Wizard"},
			{Name: "Jace, Telepath Unbound", TypeLine: "Legendary Planeswalker \u2014 Jace", Loyalty: "5"},
		},
	}
	if _, err := ToRenderCard(c); !errors.Is(err, render.ErrUnsupported) {
		t.Errorf("err = %v, want ErrUnsupported", err)
	}
	c.Layout = "modal_dfc"
	if _, err := ToRenderCard(c); !errors.Is(err, render.ErrUnsupported) {
		t.Errorf("modal_dfc err = %v, want ErrUnsupported", err)
	}
}

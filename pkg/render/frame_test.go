package render

import (
	"errors"
	"reflect"
	"testing"
)

func TestSelectFrame(t *testing.T) {
	tests := []struct {
		name string
		card Card
		want frameSpec
	}{
		{"mono green", fixtures[0].card, frameSpec{Frame: "g", Pinline: "g", Rules: "g"}},
		{"mono white", fixtures[1].card, frameSpec{Frame: "w", Pinline: "w", Rules: "w"}},
		{"mono blue", fixtures[3].card, frameSpec{Frame: "u", Pinline: "u", Rules: "u"}},
		{"gold", fixtures[4].card, frameSpec{Frame: "m", Pinline: "m", Rules: "m"}},
		{"dual land (colors swapped like CardConjurer)", fixtures[5].card,
			frameSpec{Frame: "l", Pinline: "l", Rules: "wl", RulesRight: "ul"}},
		{"basic land", fixtures[6].card, frameSpec{Frame: "l", Pinline: "gl", Rules: "gl"}},
		{"colorless artifact", Card{TypeLine: "Artifact"}, frameSpec{Frame: "a", Pinline: "a", Rules: "a"}},
		{"colorless creature", Card{TypeLine: "Artifact Creature \u2014 Golem"},
			frameSpec{Frame: "a", Pinline: "a", Rules: "a"}},
		{"colorless", Card{TypeLine: "Creature \u2014 Eldrazi"}, frameSpec{Frame: "c", Pinline: "c", Rules: "c"}},
		{"colorless land", Card{TypeLine: "Land"}, frameSpec{Frame: "l", Pinline: "l", Rules: "l"}},
		{"three color land", Card{TypeLine: "Land", ColorIdentity: []string{"W", "U", "B"}},
			frameSpec{Frame: "l", Pinline: "l", Rules: "l"}},
		{"R/W order kept", Card{TypeLine: "Land", ColorIdentity: []string{"R", "W"}},
			frameSpec{Frame: "l", Pinline: "l", Rules: "rl", RulesRight: "wl"}},
		{"lowercase colors", Card{TypeLine: "Instant", Colors: []string{"b"}},
			frameSpec{Frame: "b", Pinline: "b", Rules: "b"}},
		{"land uses identity not colors", Card{TypeLine: "Land", Colors: []string{"G"}}, frameSpec{Frame: "l", Pinline: "l", Rules: "l"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := selectFrame(tc.card)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("selectFrame = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestSelectFrameUnknownColor(t *testing.T) {
	_, err := selectFrame(Card{TypeLine: "Instant", Colors: []string{"X"}})
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("err = %v, want ErrUnsupported", err)
	}
}

func TestFrameLayers(t *testing.T) {
	got := frameSpec{Frame: "l", Pinline: "l", Rules: "wl", RulesRight: "ul"}.layers()
	want := []layer{
		{File: "l", Mask: "border"},
		{File: "l", Mask: "trim"},
		{File: "l", Mask: "frame"},
		{File: "wl", Mask: "rules"},
		{File: "ul", Mask: "rules", RightHalf: true},
		{File: "l", Mask: "pinline"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("layers = %+v, want %+v", got, want)
	}
	if n := len(frameSpec{Frame: "g", Pinline: "g", Rules: "g"}.layers()); n != 5 {
		t.Errorf("single-color layers = %d, want 5", n)
	}
}

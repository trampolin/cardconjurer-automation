package scryfall

import (
	"reflect"
	"testing"

	"cardconjurer-automation/pkg/render"
)

// Werewolves (Daybound/Nightbound, Werewolf subtype) are plain transform faces: no
// day/night data exists any more.
func TestToRenderFacesWerewolfIsPlainTransform(t *testing.T) {
	card := Card{
		Name: "Huntmaster of the Fells // Ravager of the Fells", Layout: "transform",
		Keywords: []string{"Daybound", "Nightbound"}, ColorIdentity: []string{"R", "G"},
		CardFaces: []CardFace{
			{Name: "Huntmaster of the Fells", ManaCost: "{2}{R}{G}", TypeLine: "Creature — Human Werewolf",
				OracleText: "Daybound", Power: "2", Toughness: "2", Colors: []string{"R", "G"}, Artist: "A"},
			{Name: "Ravager of the Fells", TypeLine: "Creature — Werewolf", OracleText: "Nightbound",
				Power: "4", Toughness: "4", Colors: []string{"R", "G"}, Artist: "A"},
		},
	}
	got, err := ToRenderFaces(card)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d faces, want 2", len(got))
	}
	for i, want := range []render.Face{{Kind: render.FaceTransform}, {Kind: render.FaceTransform, Back: true}} {
		if !reflect.DeepEqual(got[i].Face, want) {
			t.Errorf("face %d = %+v, want %+v", i, got[i].Face, want)
		}
	}
}

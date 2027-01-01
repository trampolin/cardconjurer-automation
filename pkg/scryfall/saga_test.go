package scryfall

import (
	"errors"
	"reflect"
	"testing"

	"cardconjurer-automation/pkg/render"
)

// Scryfall data fetched 2027-01-01, reduced to the fields we read.
func historyOfBenaliaFixture() Card {
	return Card{
		Name: "History of Benalia", Layout: "saga", Set: "dom", CollectorNumber: "21",
		ManaCost: "{1}{W}{W}", TypeLine: "Enchantment \u2014 Saga",
		OracleText: "(As this Saga enters and after your draw step, add a lore counter. Sacrifice after III.)\n" +
			"I, II \u2014 Create a 2/2 white Knight creature token with vigilance.\n" +
			"III \u2014 Knights you control get +2/+1 until end of turn.",
		Colors: []string{"W"}, ColorIdentity: []string{"W"}, Artist: "Noah Bradley",
		ImageURIs: &ImageURIs{ArtCrop: "https://cards.scryfall.io/art_crop/front/history.jpg"},
	}
}

func fableFixture() Card {
	return Card{
		Name: "Fable of the Mirror-Breaker // Reflection of Kiki-Jiki", Layout: "transform", Set: "neo", CollectorNumber: "141",
		ColorIdentity: []string{"R"}, Artist: "Joseph Meehan",
		CardFaces: []CardFace{
			{Name: "Fable of the Mirror-Breaker", ManaCost: "{2}{R}", TypeLine: "Enchantment \u2014 Saga",
				OracleText: "(As this Saga enters and after your draw step, add a lore counter.)\nI \u2014 Create a 2/2 red Goblin Shaman creature token.",
				Colors:     []string{"R"}, Artist: "Joseph Meehan"},
			{Name: "Reflection of Kiki-Jiki", TypeLine: "Enchantment Creature \u2014 Goblin Shaman",
				OracleText: "{1}, {T}: Create a token that's a copy of another target nonlegendary creature you control.",
				FlavorText: "Blessed by Keiga.", Power: "2", Toughness: "2", Colors: []string{"R"}, Artist: "Joseph Meehan"},
		},
	}
}

func TestToRenderFacesSaga(t *testing.T) {
	c := historyOfBenaliaFixture()
	got, err := ToRenderFaces(c)
	if err != nil {
		t.Fatal(err)
	}
	want := []render.Card{{
		Name: "History of Benalia", ManaCost: "{1}{W}{W}", TypeLine: "Enchantment \u2014 Saga",
		OracleText: c.OracleText, Colors: []string{"W"}, ColorIdentity: []string{"W"}, Artist: "Noah Bradley",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("saga = %+v\nwant %+v", got, want)
	}
	if one, err := ToRenderCard(c); err != nil || !reflect.DeepEqual([]render.Card{one}, want) {
		t.Errorf("ToRenderCard = %+v, %v", one, err)
	}
}

func TestToRenderFacesSagaFace(t *testing.T) {
	got, err := ToRenderFaces(fableFixture())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("faces = %d, want 2", len(got))
	}
	if got[0].TypeLine != "Enchantment \u2014 Saga" || got[0].Face != (render.Face{Kind: render.FaceTransform}) {
		t.Errorf("front = %+v", got[0])
	}
	if got[1].Name != "Reflection of Kiki-Jiki" || got[1].Face != (render.Face{Kind: render.FaceTransform, Back: true}) {
		t.Errorf("back = %+v", got[1])
	}
}

// Battle, Class and Case faces stay unsupported next to a Saga face.
func TestToRenderFacesSagaDoesNotUnblockOthers(t *testing.T) {
	for _, tl := range []string{"Battle \u2014 Siege", "Enchantment \u2014 Class", "Enchantment \u2014 Case"} {
		c := fableFixture()
		c.CardFaces[1].TypeLine = tl
		if _, err := ToRenderFaces(c); !errors.Is(err, render.ErrUnsupported) {
			t.Errorf("%s: err = %v, want ErrUnsupported", tl, err)
		}
	}
}

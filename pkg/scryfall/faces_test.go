package scryfall

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"cardconjurer-automation/pkg/render"
)

// Fixtures copied from Scryfall (2026-12-31), reduced to the fields we read.
func delverFixture() Card {
	return Card{
		Name: "Delver of Secrets // Insectile Aberration", Layout: "transform", Set: "isd", CollectorNumber: "51",
		ColorIdentity: []string{"U"},
		CardFaces: []CardFace{
			{Name: "Delver of Secrets", ManaCost: "{U}", TypeLine: "Creature — Human Wizard",
				OracleText: "At the beginning of your upkeep, look at the top card of your library.", FlavorText: "Front flavor",
				Power: "1", Toughness: "1", Colors: []string{"U"}, Artist: "Nils Hamm",
				ImageURIs: &ImageURIs{ArtCrop: "https://cards.scryfall.io/art_crop/front/delver.jpg"}},
			{Name: "Insectile Aberration", TypeLine: "Creature — Human Insect", OracleText: "Flying",
				Power: "3", Toughness: "2", Colors: []string{"U"}, Artist: "Nils Hamm",
				ImageURIs: &ImageURIs{ArtCrop: "https://cards.scryfall.io/art_crop/back/delver.jpg"}},
		},
	}
}

func jaceFixture() Card {
	return Card{
		Name: "Jace, Vryn's Prodigy // Jace, Telepath Unbound", Layout: "transform", Set: "ori", CollectorNumber: "60",
		ColorIdentity: []string{"U"},
		CardFaces: []CardFace{
			{Name: "Jace, Vryn's Prodigy", ManaCost: "{1}{U}", TypeLine: "Legendary Creature — Human Wizard",
				Power: "0", Toughness: "2", Colors: []string{"U"}, Artist: "A"},
			{Name: "Jace, Telepath Unbound", TypeLine: "Legendary Planeswalker — Jace",
				OracleText: "+1: Up to one target creature gets -2/-0 until your next turn.", Loyalty: "5",
				Colors: []string{"U"}, Artist: "A"},
		},
	}
}

func shatterskullFixture() Card {
	return Card{
		Name: "Shatterskull Smashing // Shatterskull, the Hammer Pass", Layout: "modal_dfc", Set: "znr", CollectorNumber: "161",
		ColorIdentity: []string{"R"},
		CardFaces: []CardFace{
			{Name: "Shatterskull Smashing", ManaCost: "{X}{R}{R}", TypeLine: "Sorcery", Colors: []string{"R"}, Artist: "Z"},
			{Name: "Shatterskull, the Hammer Pass", TypeLine: "Land", Colors: []string{}, Artist: "Z"},
		},
	}
}

func TestToRenderFaces(t *testing.T) {
	normal := Card{Name: "Llanowar Elves", Layout: "normal", ManaCost: "{G}", TypeLine: "Creature — Elf Druid",
		Power: "1", Toughness: "1", Colors: []string{"G"}, ColorIdentity: []string{"G"}, Artist: "J"}
	noArtist := delverFixture()
	noArtist.Artist = "Card Artist"
	noArtist.CardFaces[1].Artist = ""

	tests := []struct {
		name string
		card Card
		want []render.Card
	}{
		{"normal unchanged", normal, []render.Card{{Name: "Llanowar Elves", ManaCost: "{G}", TypeLine: "Creature — Elf Druid",
			Power: "1", Toughness: "1", Colors: []string{"G"}, ColorIdentity: []string{"G"}, Artist: "J"}}},
		{"transform", delverFixture(), []render.Card{
			{Name: "Delver of Secrets", ManaCost: "{U}", TypeLine: "Creature — Human Wizard",
				OracleText: "At the beginning of your upkeep, look at the top card of your library.", FlavorText: "Front flavor",
				Power: "1", Toughness: "1", Colors: []string{"U"}, ColorIdentity: []string{"U"}, Artist: "Nils Hamm",
				Face: render.Face{Kind: render.FaceTransform}},
			{Name: "Insectile Aberration", TypeLine: "Creature — Human Insect", OracleText: "Flying",
				Power: "3", Toughness: "2", Colors: []string{"U"}, ColorIdentity: []string{"U"}, Artist: "Nils Hamm",
				Face: render.Face{Kind: render.FaceTransform, Back: true}},
		}},
		{"modal_dfc land back gets the card color identity", shatterskullFixture(), []render.Card{
			{Name: "Shatterskull Smashing", ManaCost: "{X}{R}{R}", TypeLine: "Sorcery", Colors: []string{"R"}, ColorIdentity: []string{"R"}, Artist: "Z",
				Face: render.Face{Kind: render.FaceModal, OtherTypeLine: "Land"}},
			{Name: "Shatterskull, the Hammer Pass", TypeLine: "Land", Colors: []string{}, ColorIdentity: []string{"R"}, Artist: "Z",
				Face: render.Face{Kind: render.FaceModal, Back: true, OtherTypeLine: "Sorcery", OtherManaCost: "{X}{R}{R}"}},
		}},
		{"planeswalker back has loyalty", jaceFixture(), []render.Card{
			{Name: "Jace, Vryn's Prodigy", ManaCost: "{1}{U}", TypeLine: "Legendary Creature — Human Wizard",
				Power: "0", Toughness: "2", Colors: []string{"U"}, ColorIdentity: []string{"U"}, Artist: "A",
				Face: render.Face{Kind: render.FaceTransform}},
			{Name: "Jace, Telepath Unbound", TypeLine: "Legendary Planeswalker — Jace",
				OracleText: "+1: Up to one target creature gets -2/-0 until your next turn.", Loyalty: "5",
				Colors: []string{"U"}, ColorIdentity: []string{"U"}, Artist: "A",
				Face: render.Face{Kind: render.FaceTransform, Back: true}},
		}},
		{"face artist falls back to the card's", noArtist, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ToRenderFaces(tc.card)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == nil {
				if got[1].Artist != "Card Artist" {
					t.Errorf("artist = %q", got[1].Artist)
				}
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestToRenderFacesFaceData(t *testing.T) {
	werewolf := delverFixture()
	werewolf.CardFaces[0].TypeLine = "Creature — Human Werewolf"
	daybound := delverFixture()
	daybound.Keywords = []string{"Transform", "Daybound"}
	nightbound := delverFixture()
	nightbound.Keywords = []string{"Nightbound"}
	keywordsOnly := delverFixture()
	keywordsOnly.Keywords = []string{"Transform", "Trample"}
	// "Werewolf" before the dash is not a subtype.
	notSub := delverFixture()
	notSub.CardFaces[0].TypeLine = "Werewolf Creature"
	modal := shatterskullFixture()
	modal.Keywords = []string{"Daybound"}
	// "Werewolf" only in rules text or the name is not a subtype.
	inText := delverFixture()
	inText.CardFaces[0].OracleText = "Target Werewolf gets +1/+1. Daybound"
	inText.CardFaces[1].Name = "Werewolf Aberration"
	// The subtype is found on the back face too.
	backOnly := delverFixture()
	backOnly.CardFaces[1].TypeLine = "Creature \u2014 Werewolf"

	tests := []struct {
		name     string
		card     Card
		dayNight bool
	}{
		{"werewolf subtype", werewolf, true},
		{"daybound keyword", daybound, true},
		{"nightbound keyword", nightbound, true},
		{"other keywords", keywordsOnly, false},
		{"werewolf outside the subtypes", notSub, false},
		{"plain transform", delverFixture(), false},
		{"modal never day/night", modal, false},
		{"werewolf only in rules text or name", inText, false},
		{"werewolf subtype on the back only", backOnly, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ToRenderFaces(tc.card)
			if err != nil {
				t.Fatal(err)
			}
			for i, f := range got {
				if f.Face.DayNight != tc.dayNight || f.Face.Back != (i == 1) {
					t.Errorf("face %d = %+v, want DayNight %v", i, f.Face, tc.dayNight)
				}
			}
		})
	}
}

func TestToRenderFacesErrors(t *testing.T) {
	invasion := delverFixture()
	invasion.Name = "Invasion of Ravnica // Guildpact Paragon"
	invasion.CardFaces[0] = CardFace{Name: "Invasion of Ravnica", TypeLine: "Battle — Siege"}
	saga := delverFixture()
	saga.CardFaces[1].TypeLine = "Enchantment — Saga"
	class := delverFixture()
	class.CardFaces[0].TypeLine = "Enchantment — Class"
	cse := delverFixture()
	cse.CardFaces[1].TypeLine = "Enchantment — Case"
	one := delverFixture()
	one.CardFaces = one.CardFaces[:1]
	three := delverFixture()
	three.CardFaces = append(three.CardFaces, CardFace{Name: "Third"})
	// "Showcase" or "Classic" must not match as words.
	notWord := delverFixture()
	notWord.CardFaces[0].TypeLine = "Creature — Classic Showcase Battlefield"

	tests := []struct {
		name        string
		card        Card
		unsupported bool
		contains    string
	}{
		{"battle face", invasion, true, "Invasion of Ravnica"},
		{"saga face", saga, true, "Insectile Aberration"},
		{"class face", class, true, "Class"},
		{"case face", cse, true, "Case"},
		{"one face", one, false, "1 card_faces"},
		{"three faces", three, false, "3 card_faces"},
		{"split", Card{Name: "Fire // Ice", Layout: "split", Set: "apc", CollectorNumber: "128"}, true, "split"},
		{"adventure", Card{Name: "A // B", Layout: "adventure"}, true, "adventure"},
		{"meld", Card{Name: "M", Layout: "meld"}, true, "meld"},
		{"battle layout", Card{Name: "B", Layout: "battle"}, true, "battle"},
		{"double_faced_token", Card{Name: "T", Layout: "double_faced_token"}, true, "double_faced_token"},
		{"reversible_card", Card{Name: "R", Layout: "reversible_card"}, true, "reversible_card"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ToRenderFaces(tc.card)
			if err == nil {
				t.Fatal("want error")
			}
			if errors.Is(err, render.ErrUnsupported) != tc.unsupported {
				t.Errorf("ErrUnsupported = %v, want %v (%v)", errors.Is(err, render.ErrUnsupported), tc.unsupported, err)
			}
			if !strings.Contains(err.Error(), tc.contains) {
				t.Errorf("err = %v, want it to contain %q", err, tc.contains)
			}
		})
	}
	if _, err := ToRenderFaces(notWord); err != nil {
		t.Errorf("type line words must match whole words only: %v", err)
	}
}

func TestFaceArtCard(t *testing.T) {
	c := delverFixture()
	front, err := FaceArtCard(c, 0)
	if err != nil || front.ImageURIs.ArtCrop != "https://cards.scryfall.io/art_crop/front/delver.jpg" || front.Name != "Delver of Secrets" {
		t.Errorf("front = %+v, %v", front, err)
	}
	back, err := FaceArtCard(c, 1)
	if err != nil || !strings.Contains(back.ImageURIs.ArtCrop, "/back/") || back.Name != "Insectile Aberration" {
		t.Errorf("back = %+v, %v", back, err)
	}
	if c.ImageURIs != nil || c.Name != "Delver of Secrets // Insectile Aberration" {
		t.Error("input card was modified")
	}
	if _, err := FaceArtCard(c, 2); err == nil {
		t.Error("want error for a missing face")
	}
	if _, err := FaceArtCard(jaceFixture(), 0); err == nil || !strings.Contains(err.Error(), "art_crop") {
		t.Errorf("face without art_crop: %v", err)
	}
}

// Each face's art_crop is fetched, cached and URL-checked like a single-faced card's.
func TestArtCropPerFace(t *testing.T) {
	var hits atomic.Int32
	body := testJPEG(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	c := newTestClient(t, "http://unused")

	card := delverFixture()
	card.CardFaces[0].ImageURIs.ArtCrop = srv.URL + "/art_crop/front/d.jpg?1"
	card.CardFaces[1].ImageURIs.ArtCrop = srv.URL + "/art_crop/back/d.jpg?1"
	var paths []string
	for i := range card.CardFaces {
		fc, err := FaceArtCard(card, i)
		if err != nil {
			t.Fatal(err)
		}
		if _, p, err := c.ArtCrop(context.Background(), fc); err != nil {
			t.Fatal(err)
		} else {
			paths = append(paths, p)
		}
	}
	if paths[0] == paths[1] || hits.Load() != 2 {
		t.Errorf("paths %v hits %d, want two distinct cached files", paths, hits.Load())
	}
	fc, _ := FaceArtCard(card, 1)
	if _, _, err := c.ArtCrop(context.Background(), fc); err != nil || hits.Load() != 2 {
		t.Errorf("second fetch should hit the cache: %v hits=%d", err, hits.Load())
	}

	// A non-scryfall.io face URL is refused.
	evil := delverFixture()
	evil.CardFaces[1].ImageURIs.ArtCrop = "http://evil.example/x.jpg"
	fc, _ = FaceArtCard(evil, 1)
	if _, _, err := c.ArtCrop(context.Background(), fc); err == nil {
		t.Error("evil host accepted")
	}
}

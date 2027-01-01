package render

import (
	"image"
	"image/color"
)

// portraitArt returns a deterministic 320x760 image (like the art_crop of History of
// Benalia, 312 x 752): the gradient, 100 px grid, red border and diagonal of syntheticArt,
// so the cover-fit of the tall saga art box is visible.
func portraitArt() image.Image {
	const w, h = 320, 760
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{
				R: uint8(40 + 150*x/w),
				G: uint8(60 + 140*y/h),
				B: uint8(200 - 120*x/w),
				A: 255,
			}
			switch {
			case x%100 < 3 || y%100 < 3:
				c = color.NRGBA{255, 255, 255, 255}
			case x < 6 || y < 6 || x >= w-6 || y >= h-6:
				c = color.NRGBA{255, 0, 0, 255}
			case x*h/w == y || x*h/w == y+1:
				c = color.NRGBA{0, 0, 0, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

// Scryfall data fetched 2027-01-01.
var (
	sagaHistory = Card{
		Name: "History of Benalia", ManaCost: "{1}{W}{W}", TypeLine: "Enchantment \u2014 Saga",
		OracleText: "(As this Saga enters and after your draw step, add a lore counter. Sacrifice after III.)\nI, II \u2014 Create a 2/2 white Knight creature token with vigilance.\nIII \u2014 Knights you control get +2/+1 until end of turn.",
		Colors:     []string{"W"}, ColorIdentity: []string{"W"}, Artist: "Noah Bradley",
	}
	sagaFlux = Card{
		Name: "The Flux", ManaCost: "{2}{R}{R}", TypeLine: "Enchantment \u2014 Saga",
		OracleText: "(As this Saga enters and after your draw step, add a lore counter. Sacrifice after VI.)\nI \u2014 This Saga deals 4 damage to target creature an opponent controls.\nII, III, IV, V \u2014 Exile the top card of your library. You may play that card this turn.\nVI \u2014 Add six {R}.",
		Colors:     []string{"R"}, ColorIdentity: []string{"R"}, Artist: "Alexander Gering",
	}
	sagaEnts = Card{
		Name: "Long List of the Ents", ManaCost: "{G}", TypeLine: "Enchantment \u2014 Saga",
		OracleText: "(As this Saga enters and after your draw step, add a lore counter. Sacrifice after VI.)\nI, II, III, IV, V, VI \u2014 Note a creature type that hasn't been noted for this Saga. When you next cast a creature spell of that type this turn, that creature enters with an additional +1/+1 counter on it.",
		Colors:     []string{"G"}, ColorIdentity: []string{"G"}, Artist: "Logan Feliciano",
	}
	sagaBlink = Card{
		Name: "Blink", ManaCost: "{2}{U}{B}", TypeLine: "Enchantment \u2014 Saga",
		OracleText: "(As this Saga enters and after your draw step, add a lore counter. Sacrifice after IV.)\nI, III \u2014 Choose target creature. Its owner shuffles it into their library, then investigates. (They create a Clue token.)\nII, IV \u2014 Create a 2/2 black Alien Angel artifact creature token with first strike, vigilance, and \"Whenever an opponent casts a creature spell, this token isn't a creature until end of turn.\"",
		Colors:     []string{"B", "U"}, ColorIdentity: []string{"B", "U"}, Artist: "Colin Boyer",
	}
	sagaUrza = Card{
		Name: "Urza's Saga", TypeLine: "Enchantment Land \u2014 Urza's Saga",
		OracleText: "(As this Saga enters and after your draw step, add a lore counter. Sacrifice after III.)\nI \u2014 This Saga gains \"{T}: Add {C}.\"\nII \u2014 This Saga gains \"{2}, {T}: Create a 0/0 colorless Construct artifact creature token with 'This token gets +1/+1 for each artifact you control.'\"\nIII \u2014 Search your library for an artifact card with mana cost {0} or {1}, put it onto the battlefield, then shuffle.",
		Colors:     []string{}, ColorIdentity: []string{}, Artist: "Titus Lunter",
	}
	sagaElderDragonWar = Card{
		Name: "The Elder Dragon War", ManaCost: "{2}{R}{R}", TypeLine: "Enchantment \u2014 Saga",
		OracleText: "Read ahead (Choose a chapter and start with that many lore counters. Add one after your draw step. Skipped chapters don't trigger. Sacrifice after III.)\nI \u2014 This Saga deals 2 damage to each creature and each opponent.\nII \u2014 Discard any number of cards, then draw that many cards.\nIII \u2014 Create a 4/4 red Dragon creature token with flying.",
		Colors:     []string{"R"}, ColorIdentity: []string{"R"}, Artist: "Filip Burburan",
	}
	sagaKnights = Card{
		Name: "Summon: Knights of Round", ManaCost: "{6}{W}{W}", TypeLine: "Enchantment Creature \u2014 Saga Knight",
		OracleText: "(As this Saga enters and after your draw step, add a lore counter. Sacrifice after V.)\nI, II, III, IV \u2014 Create three 2/2 white Knight creature tokens.\nV \u2014 Ultimate End \u2014 Other creatures you control get +2/+2 until end of turn. Put an indestructible counter on each of them.\nIndestructible",
		Power:      "3", Toughness: "3", Colors: []string{"W"}, ColorIdentity: []string{"W"}, Artist: "Takayama Toshiaki",
	}
	sagaBahamut = Card{
		Name: "Summon: Bahamut", ManaCost: "{9}", TypeLine: "Enchantment Creature \u2014 Saga Dragon",
		OracleText: "(As this Saga enters and after your draw step, add a lore counter. Sacrifice after IV.)\nI, II \u2014 Destroy up to one target nonland permanent.\nIII \u2014 Draw two cards.\nIV \u2014 Mega Flare \u2014 This creature deals damage equal to the total mana value of other permanents you control to each opponent.\nFlying",
		Power:      "9", Toughness: "9", Colors: []string{}, ColorIdentity: []string{}, Artist: "Arif Wijaya",
	}
	sagaGreatestShow = Card{
		Name: "Greatest Show in the Multiverse", ManaCost: "{7}", TypeLine: "Artifact Enchantment \u2014 Saga",
		OracleText: "(As this Saga enters and after your draw step, add a lore counter. Sacrifice after III.)\nAs an additional cost to cast this spell, exile five instant and/or sorcery cards you own with the same artist and different names from outside the game.\nI, II, III \u2014 Choose one of the exiled cards at random. You may cast it without paying its mana cost.",
		Colors:     []string{}, ColorIdentity: []string{}, Artist: "Alix Branwyn",
	}
	sagaFableFront = Card{
		Name: "Fable of the Mirror-Breaker", ManaCost: "{2}{R}", TypeLine: "Enchantment \u2014 Saga",
		OracleText: "(As this Saga enters and after your draw step, add a lore counter.)\nI \u2014 Create a 2/2 red Goblin Shaman creature token with \"Whenever this token attacks, create a Treasure token.\"\nII \u2014 You may discard up to two cards. If you do, draw that many cards.\nIII \u2014 Exile this Saga, then return it to the battlefield transformed under your control.",
		Colors:     []string{"R"}, ColorIdentity: []string{"R"}, Artist: "Joseph Meehan",
		Face: Face{Kind: FaceTransform},
	}
	sagaFableBack = Card{
		Name: "Reflection of Kiki-Jiki", TypeLine: "Enchantment Creature \u2014 Goblin Shaman",
		OracleText: "{1}, {T}: Create a token that's a copy of another target nonlegendary creature you control, except it has haste. Sacrifice it at the beginning of the next end step.",
		FlavorText: "Blessed by Keiga, the Tide Star, Kiki-Jiki would one day master the art of duplication.",
		Power:      "2", Toughness: "2", Colors: []string{"R"}, ColorIdentity: []string{"R"}, Artist: "Joseph Meehan",
		Face: Face{Kind: FaceTransform, Back: true},
	}
)

// sagaFixtures are the saga goldens; portrait selects the tall synthetic art (the Fable
// back is a normal creature and uses the landscape art).
var sagaFixtures = []struct {
	file     string
	card     Card
	opts     []Option
	portrait bool
}{
	{"saga-history-of-benalia", sagaHistory, nil, true},
	{"saga-history-of-benalia-dark", sagaHistory, []Option{WithDarkTextOnWhite()}, true},
	{"saga-the-flux", sagaFlux, nil, true},
	{"saga-long-list-of-the-ents", sagaEnts, nil, true},
	{"saga-blink", sagaBlink, nil, true},
	{"saga-urzas-saga", sagaUrza, nil, true},
	{"saga-elder-dragon-war", sagaElderDragonWar, nil, true},
	{"saga-knights-of-round", sagaKnights, nil, true},
	{"saga-greatest-show", sagaGreatestShow, nil, true},
	{"saga-bahamut", sagaBahamut, nil, true},
	{"saga-bahamut-dark", sagaBahamut, []Option{WithDarkTextOnWhite()}, true},
	{"dfc-fable-front", sagaFableFront, nil, true},
	{"dfc-fable-back", sagaFableBack, nil, false},
}

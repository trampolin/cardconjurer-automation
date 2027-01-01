package render

// Double-faced card faces: Scryfall data fetched 2026-12-31. Each face is rendered as
// its own normal card.
var (
	dfcDelverFront = Card{
		Name: "Delver of Secrets", ManaCost: "{U}", TypeLine: "Creature \u2014 Human Wizard",
		OracleText: "At the beginning of your upkeep, look at the top card of your library. You may reveal that card. If an instant or sorcery card is revealed this way, transform this creature.",
		Power:      "1", Toughness: "1", Colors: []string{"U"}, ColorIdentity: []string{"U"}, Artist: "Nils Hamm",
		Face: Face{Kind: FaceTransform},
	}
	dfcDelverBack = Card{
		Name: "Insectile Aberration", TypeLine: "Creature \u2014 Human Insect",
		OracleText: "Flying",
		FlavorText: "\"Unfortunately, all my test animals have died or escaped, so I shall be the final subject. I feel no fear. This is a momentous night.\"\n\u2014Laboratory notes, final entry",
		Power:      "3", Toughness: "2", Colors: []string{"U"}, ColorIdentity: []string{"U"}, Artist: "Nils Hamm",
		Face: Face{Kind: FaceTransform, Back: true},
	}
	dfcJaceFront = Card{
		Name: "Jace, Vryn's Prodigy", ManaCost: "{1}{U}", TypeLine: "Legendary Creature \u2014 Human Wizard",
		OracleText: "{T}: Draw a card, then discard a card. If there are five or more cards in your graveyard, exile Jace, then return him to the battlefield transformed under his owner's control.",
		FlavorText: "\"People's thoughts just come to me. Sometimes I don't know if it's them or me thinking.\"",
		Power:      "0", Toughness: "2", Colors: []string{"U"}, ColorIdentity: []string{"U"}, Artist: "Jaime Jones",
		Face: Face{Kind: FaceTransform},
	}
	dfcJaceBack = Card{
		Name: "Jace, Telepath Unbound", TypeLine: "Legendary Planeswalker \u2014 Jace",
		OracleText: "+1: Up to one target creature gets -2/-0 until your next turn.\n\u22123: You may cast target instant or sorcery card from your graveyard this turn. If that spell would be put into your graveyard, exile it instead.\n\u22129: You get an emblem with \"Whenever you cast a spell, target opponent mills five cards.\"",
		Loyalty:    "5", Colors: []string{"U"}, ColorIdentity: []string{"U"}, Artist: "Jaime Jones",
		Face: Face{Kind: FaceTransform, Back: true},
	}
	mdfcShatterskullFront = Card{
		Name: "Shatterskull Smashing", ManaCost: "{X}{R}{R}", TypeLine: "Sorcery",
		OracleText: "Shatterskull Smashing deals X damage divided as you choose among up to two target creatures and/or planeswalkers. If X is 6 or more, Shatterskull Smashing deals twice X damage divided as you choose among them instead.",
		Colors:     []string{"R"}, ColorIdentity: []string{"R"}, Artist: "Adam Paquette",
		Face: Face{Kind: FaceModal, OtherTypeLine: "Land"},
	}
	mdfcShatterskullBack = Card{
		Name: "Shatterskull, the Hammer Pass", TypeLine: "Land",
		OracleText: "As this land enters, you may pay 3 life. If you don't, it enters tapped.\n{T}: Add {R}.",
		FlavorText: "\"The safest way across the Skyfangs is to fly. Shatterskull Pass is a pretty distant second.\"\n\u2014Samila, Murasa Expeditionary House",
		Colors:     []string{}, ColorIdentity: []string{"R"}, Artist: "Adam Paquette",
		Face: Face{Kind: FaceModal, Back: true, OtherTypeLine: "Sorcery", OtherManaCost: "{X}{R}{R}"},
	}
	mdfcEsikaFront = Card{
		Name: "Esika, God of the Tree", ManaCost: "{1}{G}{G}", TypeLine: "Legendary Creature \u2014 God",
		OracleText: "Vigilance\n{T}: Add one mana of any color.\nOther legendary creatures you control have vigilance and \"{T}: Add one mana of any color.\"",
		FlavorText: "\"I know this world, from canopy to roots.\"",
		Power:      "1", Toughness: "4", Colors: []string{"G"}, ColorIdentity: []string{"W", "U", "B", "R", "G"}, Artist: "Johannes Voss",
		Face: Face{Kind: FaceModal, OtherTypeLine: "Legendary Enchantment", OtherManaCost: "{W}{U}{B}{R}{G}"},
	}
	mdfcEsikaBack = Card{
		Name: "The Prismatic Bridge", ManaCost: "{W}{U}{B}{R}{G}", TypeLine: "Legendary Enchantment",
		OracleText: "At the beginning of your upkeep, reveal cards from the top of your library until you reveal a creature or planeswalker card. Put that card onto the battlefield and the rest on the bottom of your library in a random order.",
		FlavorText: "Starnheim awaits.",
		Colors:     []string{"B", "G", "R", "U", "W"}, ColorIdentity: []string{"W", "U", "B", "R", "G"}, Artist: "Johannes Voss",
		Face: Face{Kind: FaceModal, Back: true, OtherTypeLine: "Legendary Creature \u2014 God", OtherManaCost: "{1}{G}{G}"},
	}
	dfcHuntmasterFront = Card{
		Name: "Huntmaster of the Fells", ManaCost: "{2}{R}{G}", TypeLine: "Creature \u2014 Human Werewolf",
		OracleText: "Whenever this creature enters or transforms into Huntmaster of the Fells, create a 2/2 green Wolf creature token and you gain 2 life.\nAt the beginning of each upkeep, if no spells were cast last turn, transform this creature.",
		Power:      "2", Toughness: "2", Colors: []string{"G", "R"}, ColorIdentity: []string{"G", "R"}, Artist: "Chris Rahn",
		Face: Face{Kind: FaceTransform, DayNight: true},
	}
	dfcHuntmasterBack = Card{
		Name: "Ravager of the Fells", TypeLine: "Creature \u2014 Werewolf",
		OracleText: "Trample\nWhenever this creature transforms into Ravager of the Fells, it deals 2 damage to target opponent or planeswalker and 2 damage to up to one target creature that player or that planeswalker's controller controls.\nAt the beginning of each upkeep, if a player cast two or more spells last turn, transform this creature.",
		Power:      "4", Toughness: "4", Colors: []string{"G", "R"}, ColorIdentity: []string{"G", "R"}, Artist: "Chris Rahn",
		Face: Face{Kind: FaceTransform, Back: true, DayNight: true},
	}
	mdfcValkiFront = Card{
		Name: "Valki, God of Lies", ManaCost: "{1}{B}", TypeLine: "Legendary Creature \u2014 God",
		OracleText: "When Valki enters, each opponent reveals their hand. For each opponent, exile a creature card they revealed this way until Valki leaves the battlefield.\n{X}: Choose a creature card exiled with Valki with mana value X. Valki becomes a copy of that card.",
		Power:      "2", Toughness: "1", Colors: []string{"B"}, ColorIdentity: []string{"B", "R"}, Artist: "Yongjae Choi",
		Face: Face{Kind: FaceModal, OtherTypeLine: "Legendary Planeswalker \u2014 Tibalt", OtherManaCost: "{5}{B}{R}"},
	}
	mdfcValkiBack = Card{
		Name: "Tibalt, Cosmic Impostor", ManaCost: "{5}{B}{R}", TypeLine: "Legendary Planeswalker \u2014 Tibalt",
		OracleText: "As Tibalt enters, you get an emblem with \"You may play cards exiled with Tibalt, Cosmic Impostor, and you may spend mana as though it were mana of any color to cast those spells.\"\n+2: Exile the top card of each player's library.\n\u22123: Exile target artifact or creature.\n\u22128: Exile all graveyards. Add {R}{R}{R}.",
		Loyalty:    "5", Colors: []string{"B", "R"}, ColorIdentity: []string{"B", "R"}, Artist: "Yongjae Choi",
		Face: Face{Kind: FaceModal, Back: true, OtherTypeLine: "Legendary Creature \u2014 God", OtherManaCost: "{1}{B}"},
	}
)

// dfcFixtures are the double-faced card faces.
var dfcFixtures = []struct {
	file string
	card Card
}{
	{"dfc-delver-front", dfcDelverFront},
	{"dfc-delver-back", dfcDelverBack},
	{"dfc-jace-front", dfcJaceFront},
	{"dfc-jace-back", dfcJaceBack},
	{"dfc-huntmaster-front", dfcHuntmasterFront},
	{"dfc-huntmaster-back", dfcHuntmasterBack},
	{"mdfc-shatterskull-front", mdfcShatterskullFront},
	{"mdfc-shatterskull-back", mdfcShatterskullBack},
	{"mdfc-esika-front", mdfcEsikaFront},
	{"mdfc-esika-back", mdfcEsikaBack},
	{"mdfc-valki-front", mdfcValkiFront},
	{"mdfc-valki-back", mdfcValkiBack},
}

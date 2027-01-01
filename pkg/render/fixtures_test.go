package render

// variantFixtures are comparison goldens rendered with non-default options.
var variantFixtures = []struct {
	file string
	card Card
	opts []Option
}{
	{"serra-angel-dark", fixtures[1].card, []Option{WithDarkTextOnWhite()}},
	{"wrath-of-god-dark", fixtures[2].card, []Option{WithDarkTextOnWhite()}},
	{"planeswalker-elspeth-dark", planeswalkerFixtures[5].card, []Option{WithDarkTextOnWhite()}},
	{"planeswalker-ugin-dark", planeswalkerFixtures[2].card, []Option{WithDarkTextOnWhite()}},
	{"hybrid-lavinia-dark", hybridFixtures[2].card, []Option{WithDarkTextOnWhite()}},
	{"hybrid-kitchen-finks-dark", hybridFixtures[1].card, []Option{WithDarkTextOnWhite()}},
}

var pwJace = Card{
	Name: "Jace, the Mind Sculptor", ManaCost: "{2}{U}{U}", TypeLine: "Legendary Planeswalker \u2014 Jace",
	OracleText: "+2: Look at the top card of target player's library. You may put that card on the bottom of that player's library.\n0: Draw three cards, then put two cards from your hand on top of your library in any order.\n\u22121: Return target creature to its owner's hand.\n\u221212: Exile all cards from target player's library, then that player shuffles their hand into their library.",
	Loyalty:    "3", Colors: []string{"U"}, ColorIdentity: []string{"U"}, Artist: "Jason Chan",
}

// planeswalkerFixtures are Scryfall data fetched 2026-12-31.
var planeswalkerFixtures = []struct {
	file string
	card Card
}{
	{"planeswalker-liliana", Card{
		Name: "Liliana of the Veil", ManaCost: "{1}{B}{B}", TypeLine: "Legendary Planeswalker \u2014 Liliana",
		OracleText: "+1: Each player discards a card.\n\u22122: Target player sacrifices a creature.\n\u22126: Separate all permanents target player controls into two piles. That player sacrifices all permanents in the pile of their choice.",
		Loyalty:    "3", Colors: []string{"B"}, ColorIdentity: []string{"B"}, Artist: "Steve Argyle",
	}},
	{"planeswalker-kaito", Card{
		Name: "Kaito Shizuki", ManaCost: "{1}{U}{B}", TypeLine: "Legendary Planeswalker \u2014 Kaito",
		OracleText: "At the beginning of your end step, if Kaito entered this turn, he phases out.\n+1: Draw a card. Then discard a card unless you attacked this turn.\n\u22122: Create a 1/1 blue Ninja creature token with \"This token can't be blocked.\"\n\u22127: You get an emblem with \"Whenever a creature you control deals combat damage to a player, search your library for a blue or black creature card, put it onto the battlefield, then shuffle.\"",
		Loyalty:    "3", Colors: []string{"B", "U"}, ColorIdentity: []string{"B", "U"}, Artist: "Yongjae Choi",
	}},
	{"planeswalker-ugin", Card{
		Name: "Ugin, the Spirit Dragon", ManaCost: "{8}", TypeLine: "Legendary Planeswalker \u2014 Ugin",
		OracleText: "+2: Ugin deals 3 damage to any target.\n\u2212X: Exile each permanent with mana value X or less that's one or more colors.\n\u221210: You gain 7 life, draw seven cards, then put up to seven permanent cards from your hand onto the battlefield.",
		Loyalty:    "7", Colors: []string{}, ColorIdentity: []string{}, Artist: "Raymond Swanland",
	}},
	{"planeswalker-jace", pwJace},
	{"planeswalker-teferi", Card{
		Name: "Teferi, Hero of Dominaria", ManaCost: "{3}{W}{U}", TypeLine: "Legendary Planeswalker \u2014 Teferi",
		OracleText: "+1: Draw a card. At the beginning of the next end step, untap up to two lands.\n\u22123: Put target nonland permanent into its owner's library third from the top.\n\u22128: You get an emblem with \"Whenever you draw a card, exile target permanent an opponent controls.\"",
		Loyalty:    "4", Colors: []string{"U", "W"}, ColorIdentity: []string{"U", "W"}, Artist: "Chris Rallis",
	}},
	{"planeswalker-elspeth", Card{
		Name: "Elspeth, Sun's Champion", ManaCost: "{4}{W}{W}", TypeLine: "Legendary Planeswalker \u2014 Elspeth",
		OracleText: "+1: Create three 1/1 white Soldier creature tokens.\n\u22123: Destroy all creatures with power 4 or greater.\n\u22127: You get an emblem with \"Creatures you control get +2/+2 and have flying.\"",
		Loyalty:    "4", Colors: []string{"W"}, ColorIdentity: []string{"W"}, Artist: "Eric Deschamps",
	}},
}

// fixtures are the spike cards (Scryfall data, fetched 2026-12-31).
var fixtures = []struct {
	file string
	card Card
}{
	{"llanowar-elves", Card{
		Name: "Llanowar Elves", ManaCost: "{G}", TypeLine: "Creature \u2014 Elf Druid",
		OracleText: "{T}: Add {G}.",
		FlavorText: "Llanowar covers a million square miles, yet nobody enters the forest without the elves knowing it.",
		Power:      "1", Toughness: "1", Colors: []string{"G"}, ColorIdentity: []string{"G"},
		Artist: "Jerry Tiritilli",
	}},
	{"serra-angel", Card{
		Name: "Serra Angel", ManaCost: "{3}{W}{W}", TypeLine: "Creature \u2014 Angel",
		OracleText: "Flying\nVigilance (Attacking doesn't cause this creature to tap.)",
		FlavorText: "Her sword sings more beautifully than any choir.",
		Power:      "4", Toughness: "4", Colors: []string{"W"}, ColorIdentity: []string{"W"},
		Artist: "Mark Zug",
	}},
	{"wrath-of-god", Card{
		Name: "Wrath of God", ManaCost: "{2}{W}{W}", TypeLine: "Sorcery",
		OracleText: "Destroy all creatures. They can't be regenerated.",
		Colors:     []string{"W"}, ColorIdentity: []string{"W"}, Artist: "Kev Walker",
	}},
	{"prodigal-sorcerer", Card{
		Name: "Prodigal Sorcerer", ManaCost: "{2}{U}", TypeLine: "Creature \u2014 Human Wizard Sorcerer",
		OracleText: "{T}: This creature deals 1 damage to any target.",
		FlavorText: "He wastes his amazing talents on proving how amazing he really is.",
		Power:      "1", Toughness: "1", Colors: []string{"U"}, ColorIdentity: []string{"U"},
		Artist: "Tony Szczudlo",
	}},
	{"lightning-helix", Card{
		Name: "Lightning Helix", ManaCost: "{R}{W}", TypeLine: "Instant",
		OracleText: "Lightning Helix deals 3 damage to any target and you gain 3 life.",
		FlavorText: "Though less well-known than its army of soldiers, the Boros Legion's mage-priests are as respected by the innocent as they are hated by the ghosts of the guilty.",
		Colors:     []string{"R", "W"}, ColorIdentity: []string{"R", "W"}, Artist: "Kev Walker",
	}},
	{"adarkar-wastes", Card{
		Name: "Adarkar Wastes", TypeLine: "Land",
		OracleText:    "{T}: Add {C}.\n{T}: Add {W} or {U}. This land deals 1 damage to you.",
		ColorIdentity: []string{"U", "W"}, Artist: "John Avon",
	}},
	{"forest", Card{
		Name: "Forest", TypeLine: "Basic Land \u2014 Forest",
		OracleText:    "({T}: Add {G}.)",
		ColorIdentity: []string{"G"}, Artist: "D. J. Cleland-Hura",
	}},
	{"island", Card{
		Name: "Island", TypeLine: "Basic Land \u2014 Island",
		OracleText:    "({T}: Add {U}.)",
		ColorIdentity: []string{"U"}, Artist: "Eric Peterson",
	}},
	{"wastes", Card{
		Name: "Wastes", TypeLine: "Basic Land",
		OracleText:    "{T}: Add {C}.",
		ColorIdentity: []string{}, Artist: "Raoul Vitale",
	}},
	{"choose-your-weapon", Card{
		Name: "Choose Your Weapon", ManaCost: "{2}{G}", TypeLine: "Instant",
		OracleText: "Choose one \u2014\n\u2022 Two-Weapon Fighting \u2014 Double target creature's power and toughness until end of turn.\n\u2022 Archery \u2014 This spell deals 5 damage to target creature with flying.",
		FlavorText: "\"Move it, Varis, or I'll pick one for you!\"\n\u2014Ellywick Tumblestrum",
		Colors:     []string{"G"}, ColorIdentity: []string{"G"}, Artist: "Olivier Bernard",
	}},
}

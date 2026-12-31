package render

// variantFixtures are comparison goldens rendered with non-default options.
var variantFixtures = []struct {
	file string
	card Card
	opts []Option
}{
	{"serra-angel-dark", fixtures[1].card, []Option{WithDarkTextOnWhite()}},
	{"wrath-of-god-dark", fixtures[2].card, []Option{WithDarkTextOnWhite()}},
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

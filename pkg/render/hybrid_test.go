package render

import (
	"image"
	"image/color"
	"testing"
)

// hybridFixtures are Scryfall data fetched 2027-01-01 (two-color hybrid cards).
var hybridFixtures = []struct {
	file string
	card Card
}{
	{"hybrid-deathrite-shaman", Card{
		Name: "Deathrite Shaman", ManaCost: "{B/G}", TypeLine: "Creature \u2014 Elf Shaman",
		OracleText: "{T}: Exile target land card from a graveyard. Add one mana of any color. (Activate only as an instant.)\n{B}, {T}: Exile target instant or sorcery card from a graveyard. Each opponent loses 2 life.\n{G}, {T}: Exile target creature card from a graveyard. You gain 2 life.",
		Power:      "1", Toughness: "2", Colors: []string{"B", "G"}, ColorIdentity: []string{"B", "G"},
		Artist: "Steve Argyle",
	}},
	{"hybrid-kitchen-finks", Card{
		Name: "Kitchen Finks", ManaCost: "{1}{G/W}{G/W}", TypeLine: "Creature \u2014 Ouphe",
		OracleText: "When this creature enters, you gain 2 life.\nPersist (When this creature dies, if it had no -1/-1 counters on it, return it to the battlefield under its owner's control with a -1/-1 counter on it.)",
		FlavorText: "Accept one favor from an ouphe, and you're doomed to accept another.",
		Power:      "3", Toughness: "2", Colors: []string{"G", "W"}, ColorIdentity: []string{"G", "W"},
		Artist: "Kev Walker",
	}},
	{"hybrid-lavinia", Card{
		Name: "Lavinia, Foil to Conspiracy", ManaCost: "{1}{W/U}{W/U}", TypeLine: "Legendary Creature \u2014 Human Detective",
		OracleText: "Vigilance\nWhenever you cast your second spell each turn, investigate. (Create a Clue token. It's an artifact with \"{2}, Sacrifice this token: Draw a card.\")\n{T}: Add {C}{C}. Activate only during an opponent's turn.",
		Power:      "2", Toughness: "3", Colors: []string{"U", "W"}, ColorIdentity: []string{"U", "W"},
		Artist: "Chris Rahn",
	}},
	{"hybrid-planeswalker-ajani", Card{
		Name: "Ajani, Sleeper Agent", ManaCost: "{1}{G}{G/W/P}{W}", TypeLine: "Legendary Planeswalker \u2014 Ajani",
		OracleText: "Compleated ({G/W/P} can be paid with {G}, {W}, or 2 life. If life was paid, this planeswalker enters with two fewer loyalty counters.)\n+1: Reveal the top card of your library. If it's a creature or planeswalker card, put it into your hand. Otherwise, you may put it on the bottom of your library.\n\u22123: Distribute three +1/+1 counters among up to three target creatures. They gain vigilance until end of turn.\n\u22126: You get an emblem with \"Whenever you cast a creature or planeswalker spell, target opponent gets two poison counters.\"",
		Loyalty:    "4", Colors: []string{"G", "W"}, ColorIdentity: []string{"G", "W"}, Artist: "Matt Stewart",
	}},
}

// hyb is the expected spec of a hybrid card: stone, pinline and rules box all blend
// from the left to the right color.
func hyb(left, right string) frameSpec {
	return frameSpec{Frame: left, FrameRight: right, Pinline: left, PinlineRight: right,
		Rules: left, RulesRight: right}
}

func TestSelectFrameHybrid(t *testing.T) {
	gw := []string{"G", "W"}
	gold := frameSpec{Frame: "m", Pinline: "m", Rules: "m"}
	tests := []struct {
		name string
		card Card
		want frameSpec
	}{
		{"BG black left", Card{TypeLine: "Creature", ManaCost: "{B/G}", Colors: []string{"B", "G"}}, hyb("b", "g")},
		{"GW green left (Scryfall order)", Card{TypeLine: "Creature", ManaCost: "{G/W}", Colors: gw}, hyb("g", "w")},
		{"GW input reversed", Card{TypeLine: "Creature", ManaCost: "{G/W}", Colors: []string{"W", "G"}}, hyb("g", "w")},
		{"WU white left", Card{TypeLine: "Creature", ManaCost: "{1}{W/U}{W/U}", Colors: []string{"U", "W"}}, hyb("w", "u")},
		{"RW red left", Card{TypeLine: "Creature", ManaCost: "{R/W}", Colors: []string{"R", "W"}}, hyb("r", "w")},
		{"UB", Card{TypeLine: "Creature", ManaCost: "{U/B}", Colors: []string{"U", "B"}}, hyb("u", "b")},
		{"BR", Card{TypeLine: "Creature", ManaCost: "{B/R}", Colors: []string{"B", "R"}}, hyb("b", "r")},
		{"RG", Card{TypeLine: "Creature", ManaCost: "{R/G}", Colors: []string{"R", "G"}}, hyb("r", "g")},
		{"WB", Card{TypeLine: "Creature", ManaCost: "{W/B}", Colors: []string{"W", "B"}}, hyb("w", "b")},
		{"UR", Card{TypeLine: "Creature", ManaCost: "{U/R}", Colors: []string{"U", "R"}}, hyb("u", "r")},
		{"GU", Card{TypeLine: "Creature", ManaCost: "{G/U}", Colors: []string{"G", "U"}}, hyb("g", "u")},
		{"Phyrexian hybrid mixed with plain", Card{TypeLine: "Legendary Planeswalker \u2014 Ajani",
			ManaCost: "{1}{G}{G/W/P}{W}", Colors: gw}, hyb("g", "w")},
		{"plain plus hybrid", Card{TypeLine: "Instant", ManaCost: "{2}{G}{G/W}", Colors: gw}, hyb("g", "w")},
		{"mono-hybrid is mono", Card{TypeLine: "Instant", ManaCost: "{2/W}{2/W}", Colors: []string{"W"}},
			frameSpec{Frame: "w", Pinline: "w", Rules: "w"}},
		{"Phyrexian is mono", Card{TypeLine: "Instant", ManaCost: "{W/P}", Colors: []string{"W"}},
			frameSpec{Frame: "w", Pinline: "w", Rules: "w"}},
		{"three colors with hybrid stay gold", Card{TypeLine: "Instant", ManaCost: "{G/W}{U}",
			Colors: []string{"G", "W", "U"}}, gold},
		{"two colors without hybrid stay gold", Card{TypeLine: "Instant", ManaCost: "{G}{W}", Colors: gw}, gold},
		{"colors do not match cost", Card{TypeLine: "Instant", ManaCost: "{G/W}", Colors: []string{"G"}},
			frameSpec{Frame: "g", Pinline: "g", Rules: "g"}},
		{"hybrid of other colors is gold", Card{TypeLine: "Instant", ManaCost: "{U/B}{G}{W}", Colors: gw}, gold},
		{"land unchanged", Card{TypeLine: "Land", ManaCost: "{G/W}", ColorIdentity: gw, Colors: gw},
			frameSpec{Frame: "l", Pinline: "l", Rules: "gl", RulesRight: "wl"}},
		{"saga with hybrid cost stays gold saga", Card{TypeLine: "Enchantment \u2014 Saga",
			ManaCost: "{G/W}{G/W}", Colors: gw}, gold},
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

func TestHybridFrameLayers(t *testing.T) {
	spec, err := selectFrame(hybridFixtures[1].card)
	if err != nil {
		t.Fatal(err)
	}
	want := []layer{
		{File: "g", Mask: "border"},
		{File: "w", Mask: "border", RightHalf: true},
		{File: "g", Mask: "trim"},
		{File: "w", Mask: "trim", RightHalf: true},
		{File: "g", Mask: "frame"},
		{File: "w", Mask: "frame", RightHalf: true},
		{File: "g", Mask: "rules"},
		{File: "w", Mask: "rules", RightHalf: true},
		{File: "g", Mask: "pinline"},
		{File: "w", Mask: "pinline", RightHalf: true},
	}
	if got := spec.layers(); !equalLayers(got, want) {
		t.Errorf("layers = %+v, want %+v", got, want)
	}
}

func equalLayers(a, b []layer) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// fieldInk reports for each one-line field of a card ("title", "type", "pt", "artist",
// "bottom") whether it is drawn black without shadow.
func fieldInk(t *testing.T, c Card, o options) map[string]bool {
	t.Helper()
	spec, err := selectFrame(c)
	if err != nil {
		t.Fatal(err)
	}
	texts, err := buildTexts(c, o, spec, false)
	if err != nil {
		t.Fatal(err)
	}
	names := map[fbox]string{titleBox: "title", typeBox: "type", ptBox: "pt", artistBox: "artist", bottomBox: "bottom"}
	out := map[string]bool{}
	for _, ft := range texts {
		n, ok := names[ft.style.box]
		if !ok {
			continue
		}
		out[n] = ft.style.color == color.Color(black) && ft.style.shadowX == 0 && ft.style.shadowY == 0
	}
	return out
}

// TestHybridDarkText: WithDarkTextOnWhite on a hybrid with a white half turns only the
// fields over the white half black (see overWhiteHalf); the centered artist and bottom
// lines stay white; without the option or without a white half nothing changes.
func TestHybridDarkText(t *testing.T) {
	ink := func(title, typ, pt, artist, bottom bool) map[string]bool {
		return map[string]bool{"title": title, "type": typ, "pt": pt, "artist": artist, "bottom": bottom}
	}
	monoWhite := hybridFixtures[2].card
	monoWhite.Colors = []string{"W"}
	monoWhite.ManaCost = "{1}{W}{W}"
	tests := []struct {
		name string
		card Card
		opts options
		want map[string]bool
	}{
		{"W/U with option: title and type black", hybridFixtures[2].card, options{darkTextOnWhite: true},
			ink(true, true, false, false, false)},
		{"G/W with option: only P/T black", hybridFixtures[1].card, options{darkTextOnWhite: true},
			ink(false, false, true, false, false)},
		{"B/G with option: unchanged", hybridFixtures[0].card, options{darkTextOnWhite: true},
			ink(false, false, false, false, false)},
		{"W/U without option", hybridFixtures[2].card, options{}, ink(false, false, false, false, false)},
		{"G/W without option", hybridFixtures[1].card, options{}, ink(false, false, false, false, false)},
		{"mono white with option: all black", monoWhite, options{darkTextOnWhite: true},
			ink(true, true, true, true, true)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := fieldInk(t, tc.card, tc.opts)
			for k, w := range tc.want {
				if got[k] != w {
					t.Errorf("field %s black = %v, want %v", k, got[k], w)
				}
			}
		})
	}
}

func TestOverWhiteHalf(t *testing.T) {
	tests := []struct {
		name        string
		st          fieldStyle
		left, right bool
		want        bool
	}{
		{"left-aligned, white left", fieldStyle{box: fbox{x: 0.11, w: 0.77}}, true, false, true},
		{"left-aligned, white right", fieldStyle{box: fbox{x: 0.11, w: 0.77}}, false, true, false},
		{"centered right box, white right", fieldStyle{box: ptBox, align: alignCenter}, false, true, true},
		{"centered right box, white left", fieldStyle{box: ptBox, align: alignCenter}, true, false, false},
		{"right-aligned, white right", fieldStyle{box: fbox{x: 0.1, w: 0.82}, align: alignRight}, false, true, true},
		{"centered on the card", fieldStyle{box: artistBox, align: alignCenter}, true, true, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := overWhiteHalf(tc.st, tc.left, tc.right); got != tc.want {
				t.Errorf("overWhiteHalf = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestHybridPixels: the whole frame, rules box included, is the left color on the far
// left and the right color on the far right (the ramp only runs over the middle).
func TestHybridPixels(t *testing.T) {
	r := New()
	bx, by := bleedPx(cardPxW, cardPxH)
	near := func(a, b image.Image, x, y int) bool {
		r1, g1, b1, _ := a.At(x, y).RGBA()
		r2, g2, b2, _ := b.At(x, y).RGBA()
		return absDiff(r1, r2) <= 8 && absDiff(g1, g2) <= 8 && absDiff(b1, b2) <= 8
	}
	// share counts the samples where img matches want in x0..x1 (card pixels); rows
	// cover stone, type bar and the rules box.
	share := func(img, want *image.RGBA, x0, x1 int) float64 {
		match, total := 0, 0
		for x := x0; x < x1; x += 5 {
			for y := 300; y < 1900; y += 13 {
				total++
				if near(img, want, bx+x, by+y) {
					match++
				}
			}
		}
		return float64(match) / float64(total)
	}
	tests := []struct {
		name          string
		card          Card
		left, right   string
		leftX, rightX [2]int
	}{
		{"B/G", hybridFixtures[0].card, "B", "G", [2]int{100, 300}, [2]int{1200, 1400}},
		{"G/W", hybridFixtures[1].card, "G", "W", [2]int{100, 300}, [2]int{1200, 1400}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mono := func(c string) *image.RGBA {
				card := tc.card
				card.Colors = []string{c}
				return mustRender(t, r, card)
			}
			got := mustRender(t, r, tc.card)
			l, rt := mono(tc.left), mono(tc.right)
			if s := share(got, l, tc.leftX[0], tc.leftX[1]); s < 0.95 {
				t.Errorf("far left matches the %s frame in only %.0f%% of samples", tc.left, s*100)
			}
			if s := share(got, rt, tc.rightX[0], tc.rightX[1]); s < 0.95 {
				t.Errorf("far right matches the %s frame in only %.0f%% of samples", tc.right, s*100)
			}
			// The test must be able to fail: the two mono frames differ in both areas.
			if share(l, rt, tc.leftX[0], tc.leftX[1]) > 0.5 || share(l, rt, tc.rightX[0], tc.rightX[1]) > 0.5 {
				t.Errorf("the %s and %s frames do not differ, the test measures nothing", tc.left, tc.right)
			}
		})
	}
}

func TestHybridSplitHalves(t *testing.T) {
	assure := Card{Name: "Assure", ManaCost: "{G/W}{G/W}", TypeLine: "Instant", Colors: []string{"G", "W"}}
	assemble := Card{Name: "Assemble", ManaCost: "{4}{G}{W}", TypeLine: "Instant", Colors: []string{"G", "W"}}
	for _, tc := range []struct {
		half Card
		want frameSpec
	}{
		{assure, hyb("g", "w")},
		{assemble, frameSpec{Frame: "m", Pinline: "m", Rules: "m"}},
	} {
		h := tc.half
		h.Colors = splitHalfColors(h.ManaCost, h.Colors)
		got, err := selectFrame(h)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("%s: %+v, want %+v", h.Name, got, tc.want)
		}
	}
}

package render

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestParsePWAbilitiesEdge(t *testing.T) {
	tests := []struct {
		name, in string
		want     []pwAbility
	}{
		{"empty", "", nil},
		{"plus X", "+X: Do.", []pwAbility{{"+X", "Do."}}},
		{"minus X", "\u2212X: Do.", []pwAbility{{"\u2212X", "Do."}}},
		{"minus 10", "\u221210: Do.", []pwAbility{{"\u221210", "Do."}}},
		{"plus 10", "+10: Do.", []pwAbility{{"+10", "Do."}}},
		{"hyphen", "-3: Do.", []pwAbility{{"\u22123", "Do."}}},
		{"en dash", "\u20132: Do.", []pwAbility{{"\u22122", "Do."}}},
		{"space before colon", "\u22122 : text", []pwAbility{{"\u22122", "text"}}},
		{"no space after colon", "+1:Draw.", []pwAbility{{"+1", "Draw."}}},
		{"empty text", "+1:", []pwAbility{{"+1", ""}}},
		{"choose one", "Choose one: A or B.", []pwAbility{{"", "Choose one: A or B."}}},
		{"middle static", "Static.\n+1: A.\nOther static: x.\n0: B.",
			[]pwAbility{{"", "Static."}, {"+1", "A."}, {"", "Other static: x."}, {"0", "B."}}},
		{"blank lines and CRLF", "+1: A.\r\n\r\n0: B.", []pwAbility{{"+1", "A."}, {"0", "B."}}},
		{"bare number is static", "1: no.", []pwAbility{{"", "1: no."}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parsePWAbilities(tt.in); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestIsPlaneswalkerEdge(t *testing.T) {
	tests := map[string]bool{
		"Legendary Planeswalker \u2014 Jace":      true,
		"Planeswalker":                            true,
		"Creature \u2014 Planeswalker":            false,
		"Battle \u2014 Siege":                     false,
		"Legendary Creature \u2014 Elf Wizard":    false,
		"Planeswalker Creature \u2014 Weird":      true,
		"Planeswalkers":                           false,
		"Legendary Planeswalker - Jace (ascii -)": true,
	}
	for in, want := range tests {
		if got := isPlaneswalker(in); got != want {
			t.Errorf("isPlaneswalker(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestPlaneswalkerRenderEdgeCases(t *testing.T) {
	r := New()
	long := "+1: " + strings.Repeat("Draw a card. ", 25)
	base := pwJace
	tests := []struct {
		name   string
		mod    func(c *Card)
		opts   []Option
		wantIs error // nil = must succeed
	}{
		{"static only", func(c *Card) { c.OracleText = "Static ability text only." }, nil, nil},
		{"empty oracle", func(c *Card) { c.OracleText = "" }, nil, nil},
		{"no loyalty", func(c *Card) { c.Loyalty = "" }, nil, nil},
		{"loyalty X", func(c *Card) { c.Loyalty = "X" }, nil, nil},
		{"loyalty star", func(c *Card) { c.Loyalty = "*" }, nil, nil},
		{"loyalty 100", func(c *Card) { c.Loyalty = "100" }, nil, nil},
		{"loyalty spaces", func(c *Card) { c.Loyalty = "  4 " }, nil, nil},
		{"six abilities", func(c *Card) {
			c.OracleText = "+1: A.\n+2: B.\n0: C.\n\u22121: D.\n\u22122: E.\n\u22123: F."
		}, nil, nil},
		{"X and 10 costs", func(c *Card) {
			c.OracleText = "+X: A.\n\u2212X: B.\n\u221210: C.\n+10: D.\n-1: E.\n\u20132: F."
		}, nil, nil},
		{"static in the middle", func(c *Card) {
			c.OracleText = "+1: A.\nChoose one: x.\n\u22122: B."
		}, nil, nil},
		{"long text", func(c *Card) { c.OracleText = long }, nil, nil},
		{"huge text", func(c *Card) { c.OracleText = strings.Repeat(long+"\n", 400) }, nil, ErrTextOverflow},
		{"unknown symbol", func(c *Card) { c.OracleText = "0: {QQ}" }, nil, ErrUnsupported},
		{"mana symbols", func(c *Card) { c.OracleText = "+1: Add {W}{U}{B}{R}{G}{C}{T}." }, nil, nil},
		{"dark on white", func(c *Card) { c.Colors = []string{"W"} }, []Option{WithDarkTextOnWhite()}, nil},
		{"no bottom line", func(c *Card) {}, []Option{WithoutBottomLine()}, nil},
		{"colorless", func(c *Card) { c.Colors, c.ColorIdentity = nil, nil }, nil, nil},
		{"flavor only", func(c *Card) { c.OracleText = ""; c.FlavorText = "Quiet." }, nil, nil},
		{"non-ascii", func(c *Card) { c.Name = "Ætherling Ünïcode"; c.OracleText = "+1: Ångström’s “quote”." }, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := base
			tt.mod(&c)
			img, err := r.Render(c, nil, tt.opts...)
			if tt.wantIs != nil {
				if !errors.Is(err, tt.wantIs) {
					t.Fatalf("err = %v, want %v", err, tt.wantIs)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if b := img.Bounds(); b.Dx() != 1644 || b.Dy() != 2244 {
				t.Errorf("size = %v", b)
			}
		})
	}
}

// A non-planeswalker is unaffected by Loyalty and "+1:" lines.
func TestNonPlaneswalkersWithLoyalty(t *testing.T) {
	r := New()
	cards := []Card{
		{Name: "A", TypeLine: "Legendary Creature \u2014 Elf", OracleText: "+1: Not loyalty.", Power: "2", Toughness: "2", Loyalty: "4", Colors: []string{"G"}},
		{Name: "B", TypeLine: "Creature \u2014 Planeswalker", OracleText: "+1: x", Power: "1", Toughness: "1", Colors: []string{"G"}},
		{Name: "C", TypeLine: "Battle \u2014 Siege", OracleText: "text", Loyalty: "5", Colors: []string{"R"}},
	}
	for _, c := range cards {
		if _, err := r.Render(c, nil); err != nil {
			t.Errorf("%s: %v", c.Name, err)
		}
	}
	// The loyalty must not change a creature's output.
	a, b := cards[0], cards[0]
	b.Loyalty = ""
	ia, err := r.Render(a, nil)
	if err != nil {
		t.Fatal(err)
	}
	ib, err := r.Render(b, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ia.Pix, ib.Pix) {
		t.Error("Loyalty changed the render of a creature")
	}
}

func TestPlaneswalkerConcurrent(t *testing.T) {
	r := New()
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for _, f := range planeswalkerFixtures[:3] {
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := r.Render(f.card, nil)
				errs <- err
			}()
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
}

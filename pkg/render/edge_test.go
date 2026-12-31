package render

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"strings"
	"sync"
	"testing"
)

func edgeBase() Card {
	return Card{
		Name: "Test Card", ManaCost: "{1}{G}", TypeLine: "Creature \u2014 Elf",
		OracleText: "Trample", Power: "2", Toughness: "2",
		Colors: []string{"G"}, ColorIdentity: []string{"G"}, Artist: "Someone",
	}
}

func TestRenderEdgeCasesOK(t *testing.T) {
	r := New()
	long := strings.Repeat("Whenever a creature enters the battlefield under your control, you may draw a card. ", 3)
	tests := []struct {
		name string
		mod  func(c *Card)
	}{
		{"empty oracle", func(c *Card) { c.OracleText = "" }},
		{"flavor only", func(c *Card) { c.OracleText = ""; c.FlavorText = "Only flavor \u2014 here." }},
		{"long name", func(c *Card) { c.Name = strings.Repeat("Very Long Name ", 6) }},
		{"long type line", func(c *Card) { c.TypeLine = "Legendary Creature \u2014 " + strings.Repeat("Elf ", 20) }},
		{"non-ascii Aether", func(c *Card) { c.Name = "\u00c6ther Vial" }},
		{"non-ascii Lim-Dul", func(c *Card) { c.Name = "Lim-D\u00fbl's Vault"; c.Artist = "J\u00f6tun" }},
		{"quotes and dashes", func(c *Card) {
			c.OracleText = "\"Hello,\" she said \u2014 it's \u201cfine\u201d."
			c.FlavorText = `"Don't go," he said.`
		}},
		{"hybrid", func(c *Card) { c.ManaCost = "{W/U}{W/U}"; c.Colors = []string{"W", "U"} }},
		{"phyrexian", func(c *Card) { c.ManaCost = "{G/P}{2}" }},
		{"x cost", func(c *Card) { c.ManaCost = "{X}{G}" }},
		{"ten", func(c *Card) { c.ManaCost = "{10}" }},
		{"snow", func(c *Card) { c.ManaCost = "{S}{G}" }},
		{"no pt", func(c *Card) { c.Power, c.Toughness = "", "" }},
		{"long text", func(c *Card) { c.OracleText = long }},
		{"colorless artifact", func(c *Card) {
			c.TypeLine = "Artifact"
			c.Colors, c.ColorIdentity = nil, nil
			c.Power, c.Toughness = "", ""
		}},
		{"eldrazi colorless", func(c *Card) { c.Colors, c.ColorIdentity = nil, nil; c.ManaCost = "{7}" }},
		{"three color", func(c *Card) { c.Colors = []string{"W", "U", "B"} }},
		{"three color land", func(c *Card) {
			c.TypeLine = "Land"
			c.ManaCost = ""
			c.Colors = nil
			c.ColorIdentity = []string{"W", "U", "B"}
			c.Power, c.Toughness = "", ""
		}},
		{"mono land", func(c *Card) {
			c.TypeLine = "Land"
			c.ManaCost = ""
			c.Colors = nil
			c.ColorIdentity = []string{"R"}
			c.Power, c.Toughness = "", ""
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := edgeBase()
			tt.mod(&c)
			img, err := r.Render(c, nil)
			if err != nil {
				if errors.Is(err, ErrTextOverflow) && strings.HasPrefix(tt.name, "long") {
					return // clean failure is acceptable
				}
				t.Fatalf("Render: %v", err)
			}
			if img.Bounds() != image.Rect(0, 0, 1644, 2244) {
				t.Fatalf("bounds = %v", img.Bounds())
			}
		})
	}
}

func TestRenderEdgeCasesErrors(t *testing.T) {
	tests := []struct {
		name string
		mod  func(c *Card)
		want error
	}{
		{"unknown symbol", func(c *Card) { c.ManaCost = "{Z9}" }, ErrUnsupported},
		{"unknown symbol in text", func(c *Card) { c.OracleText = "{Z9}: do" }, ErrUnsupported},
		{"split cost", func(c *Card) { c.ManaCost = "{1}{R} // {2}{U}" }, ErrUnsupported},
		{"blank name", func(c *Card) { c.Name = "  " }, ErrInvalidCard},
		{"blank type", func(c *Card) { c.TypeLine = "" }, ErrInvalidCard},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := edgeBase()
			tt.mod(&c)
			_, err := New().Render(c, nil)
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestRenderExtremeArt(t *testing.T) {
	r := New()
	sizes := [][2]int{{1, 1}, {5000, 10}, {10, 5000}, {1, 3000}}
	for _, s := range sizes {
		img := image.NewRGBA(image.Rect(0, 0, s[0], s[1]))
		for i := range img.Pix {
			img.Pix[i] = 0xc0
		}
		if _, err := r.Render(edgeBase(), img); err != nil {
			t.Errorf("art %dx%d: %v", s[0], s[1], err)
		}
	}
	// Art with non-zero origin and empty art.
	sub := image.NewRGBA(image.Rect(0, 0, 400, 300)).SubImage(image.Rect(100, 100, 300, 250))
	if _, err := r.Render(edgeBase(), sub); err != nil {
		t.Errorf("subimage art: %v", err)
	}
	if _, err := r.Render(edgeBase(), image.NewRGBA(image.Rect(0, 0, 0, 0))); err != nil {
		t.Errorf("empty art: %v", err)
	}
}

func TestRenderCornersAndBleedBlack(t *testing.T) {
	img, err := New().Render(edgeBase(), syntheticArt())
	if err != nil {
		t.Fatal(err)
	}
	b := img.Bounds()
	black := color.RGBA{0, 0, 0, 255}
	for _, p := range []image.Point{
		{0, 0}, {b.Max.X - 1, 0}, {0, b.Max.Y - 1}, {b.Max.X - 1, b.Max.Y - 1},
		{71, 1000}, {b.Max.X - 72, 1000}, {800, 71}, {800, b.Max.Y - 72},
		// rounded card corners just inside the bleed
		{72, 72}, {b.Max.X - 73, 72}, {72, b.Max.Y - 73}, {b.Max.X - 73, b.Max.Y - 73},
	} {
		if got := img.RGBAAt(p.X, p.Y); got != black {
			t.Errorf("pixel %v = %v, want black", p, got)
		}
	}
}

func TestRenderConcurrentDeterministic(t *testing.T) {
	r := New()
	c := edgeBase()
	art := syntheticArt()
	want, err := r.Render(c, art)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan string, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := r.Render(c, art)
			if err != nil {
				errs <- err.Error()
				return
			}
			if !bytes.Equal(got.Pix, want.Pix) {
				errs <- "output differs"
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

func TestRenderDoesNotMutateCard(t *testing.T) {
	c := edgeBase()
	c.Colors = []string{"G", "W"}
	if _, err := New().Render(c, nil); err != nil {
		t.Fatal(err)
	}
	if c.Colors[0] != "G" || c.Colors[1] != "W" {
		t.Errorf("Colors mutated: %v", c.Colors)
	}
}

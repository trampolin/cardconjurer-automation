package render

import (
	"strconv"
	"strings"
	"testing"
)

func TestRenderSkipsNilOption(t *testing.T) {
	a, err := Render(fixtures[0].card, nil, nil, WithModernTapSymbol(), nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Render(fixtures[0].card, nil, WithModernTapSymbol())
	if err != nil {
		t.Fatal(err)
	}
	if !pixEqual(a, b) {
		t.Error("nil options changed the output")
	}
}

func TestWastesRendersSymbolNoText(t *testing.T) {
	r := New()
	for _, tl := range []string{"Basic Land", "Basic Snow Land"} {
		c := Card{Name: "Wastes", TypeLine: tl, OracleText: "{T}: Add {C}.", Artist: "A"}
		empty := c
		empty.OracleText = ""
		if !pixEqual(mustRender(t, r, c), mustRender(t, r, empty)) {
			t.Errorf("%q: rules text was drawn", tl)
		}
		plain := c
		plain.TypeLine = "Land"
		plain.OracleText = ""
		if pixEqual(mustRender(t, r, c), mustRender(t, r, plain)) {
			t.Errorf("%q: no big symbol drawn", tl)
		}
	}
}

// TestOldSymbolFilesFillAndHole rasterizes every embedded old/old*.svg.
func TestOldSymbolFilesFillAndHole(t *testing.T) {
	entries, err := assetFS.ReadDir("assets/symbols/old")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "old") || !strings.HasSuffix(name, ".svg") {
			continue
		}
		n++
		stem := strings.TrimSuffix(name, ".svg")
		t.Run(stem, func(t *testing.T) {
			data, err := assetFS.ReadFile("assets/symbols/old/" + name)
			if err != nil {
				t.Fatal(err)
			}
			svg := string(data)
			shapes := shapeRe.FindAllStringIndex(svg, -1)
			if len(shapes) == 0 {
				t.Fatal("no shapes")
			}
			m := fillRGBRe.FindStringSubmatch(svg[shapes[0][0]:shapes[0][1]])
			if m == nil {
				t.Skip("glyph fill is not an rgb() style; defaults to black")
			}
			var want [3]int
			for i := range want {
				want[i], _ = strconv.Atoi(m[i+1])
			}
			img, err := symbolImage("old/"+stem, 120, 120)
			if err != nil {
				t.Fatal(err)
			}
			glyph, other := 0, 0
			for y := 20; y < 100; y++ {
				for x := 20; x < 100; x++ {
					c := img.RGBAAt(x, y)
					if c.A != 255 {
						continue
					}
					if absInt(int(c.R)-want[0]) <= 2 && absInt(int(c.G)-want[1]) <= 2 && absInt(int(c.B)-want[2]) <= 2 {
						glyph++
					} else {
						other++
					}
				}
			}
			if glyph < 200 {
				t.Errorf("only %d glyph pixels with fill %v", glyph, want)
			}
			if other < 200 {
				t.Errorf("only %d disc pixels around the glyph; no hole", other)
			}
		})
	}
	if n == 0 {
		t.Fatal("no old symbols found")
	}
}

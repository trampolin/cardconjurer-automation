package render

import (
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

package render

import (
	"errors"
	"reflect"
	"testing"
)

func symbols(segs []segment) []string {
	var out []string
	for _, s := range segs {
		if s.Kind == segSymbol {
			out = append(out, s.Symbol)
		}
	}
	return out
}

func TestParseManaCost(t *testing.T) {
	tests := []struct {
		cost string
		want []string
	}{
		{"{G}", []string{"g"}},
		{"{3}{W}{W}", []string{"3", "w", "w"}},
		{"{2}{U}", []string{"2", "u"}},
		{"{R}{W}", []string{"r", "w"}},
		{"{X}{R}", []string{"x", "r"}},
		{"{W/U}{2/B}", []string{"wu", "2b"}},
		{"{U/W}", []string{"wu"}}, // reversed key exists
		{"{G/W/P}", []string{"gwp"}},
		{"{10}", []string{"10"}},
		{" {W} ", []string{"w"}},
	}
	for _, tc := range tests {
		t.Run(tc.cost, func(t *testing.T) {
			segs, err := parseManaCost(tc.cost)
			if err != nil {
				t.Fatal(err)
			}
			if got := symbols(segs); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("symbols = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParseManaCostErrors(t *testing.T) {
	for _, cost := range []string{"{ZZZ}", "{W", "WW", "{W} // {U}", "{W}{Q/Q}"} {
		t.Run(cost, func(t *testing.T) {
			_, err := parseManaCost(cost)
			if !errors.Is(err, ErrUnsupported) {
				t.Errorf("err = %v, want ErrUnsupported", err)
			}
		})
	}
}

func TestSymbolKey(t *testing.T) {
	tests := map[string]string{"T": "t", "C": "c", "Q": "untap", "\u221e": "inf", "S": "s", "E": "e"}
	for code, want := range tests {
		got, err := symbolKey(code)
		if err != nil || got != want {
			t.Errorf("symbolKey(%q) = %q, %v; want %q", code, got, err, want)
		}
	}
	if _, err := symbolKey("nope"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("unknown symbol err = %v", err)
	}
	if _, err := symbolKey("../x"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("path-like symbol err = %v", err)
	}
}

func TestCurlyQuotes(t *testing.T) {
	tests := map[string]string{
		"can't":           "can\u2019t",
		`"Hi," she said.`: "\u201cHi,\u201d she said.",
		"'quoted'":        "\u2018quoted\u2019",
		"a (\"b\")":       "a (\u201cb\u201d)",
		"plain":           "plain",
	}
	for in, want := range tests {
		if got := curlyQuotes(in); got != want {
			t.Errorf("curlyQuotes(%q) = %q, want %q", in, got, want)
		}
	}
}

// words renders segments as "text" or "_text" (italic), spaces as "·", symbols as {x}.
func describe(segs []segment) []string {
	var out []string
	for _, s := range segs {
		var d string
		switch s.Kind {
		case segWord:
			d = s.Text
		case segSpace:
			d = "·"
		case segSymbol:
			d = "{" + s.Symbol + "}"
		}
		if s.Italic {
			d = "_" + d
		}
		out = append(out, d)
	}
	return out
}

func TestTokenizeRulesParagraph(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"symbols", "{T}: Add {G}.", []string{"{t}", ":", "·", "Add", "·", "{g}", "."}},
		{"reminder italic", "Vigilance (Attacking doesn't cause this creature to tap.)",
			[]string{"Vigilance", "·", "_(Attacking", "_·", "_doesn\u2019t", "_·", "_cause", "_·", "_this", "_·", "_creature", "_·", "_to", "_·", "_tap.)"}},
		{"reminder with symbol", "({T}: Add {G}.)",
			[]string{"_(", "_{t}", "_:", "_·", "_Add", "_·", "_{g}", "_.)"}},
		{"ability word", "Landfall \u2014 Draw a card.",
			[]string{"_Landfall", "·", "\u2014", "·", "Draw", "·", "a", "·", "card."}},
		{"choose one is roman", "Choose one \u2014 Draw.",
			[]string{"Choose", "·", "one", "·", "\u2014", "·", "Draw."}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			segs, err := tokenizeRulesParagraph(tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if got := describe(segs); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got  %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestBuildRulesParagraphs(t *testing.T) {
	paras, err := buildRulesParagraphs("Flying\nVigilance", "Nice *sword*.")
	if err != nil {
		t.Fatal(err)
	}
	if len(paras) != 3 {
		t.Fatalf("paragraphs = %d, want 3", len(paras))
	}
	if paras[0].Gap != gapParagraph || paras[1].Gap != gapFlavor || paras[2].Gap != gapNone {
		t.Errorf("gaps = %v %v %v", paras[0].Gap, paras[1].Gap, paras[2].Gap)
	}
	want := []string{"_Nice", "_·", "sword", "_."}
	// "*sword*" toggles roman for the emphasized word.
	if got := describe(paras[2].Segs); !reflect.DeepEqual(got, want) {
		t.Errorf("flavor = %q, want %q", got, want)
	}

	t.Run("no flavor", func(t *testing.T) {
		paras, err := buildRulesParagraphs("Destroy all creatures.", "")
		if err != nil || len(paras) != 1 || paras[0].Gap != gapNone {
			t.Errorf("paras = %+v, err = %v", paras, err)
		}
	})
	t.Run("flavor only", func(t *testing.T) {
		paras, err := buildRulesParagraphs("", "Only flavor.")
		if err != nil || len(paras) != 1 {
			t.Errorf("paras = %+v, err = %v", paras, err)
		}
	})
	t.Run("empty", func(t *testing.T) {
		paras, err := buildRulesParagraphs("", "")
		if err != nil || len(paras) != 0 {
			t.Errorf("paras = %+v, err = %v", paras, err)
		}
	})
	t.Run("unknown symbol", func(t *testing.T) {
		if _, err := buildRulesParagraphs("{ZZ}: Do it.", ""); !errors.Is(err, ErrUnsupported) {
			t.Errorf("err = %v", err)
		}
	})
}

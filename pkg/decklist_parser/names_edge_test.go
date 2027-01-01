package decklist_parser

import (
	"strings"
	"testing"
)

func TestWrongFieldCountGoesToCSVParser(t *testing.T) {
	for _, in := range []string{"1,Island,lea\n", "1,Island,lea,1,x\n"} {
		_, format, err := ParseAuto("", []byte(in))
		if format != FormatCSV || err == nil || !strings.Contains(err.Error(), "line 1") {
			t.Errorf("%q: format %q err %v, want csv error with line 1", in, format, err)
		}
	}
}

func TestParseNamesEdgeCases(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []row
	}{
		{"10x", "10x Forest\n", []row{{10, "Forest", "Forest", "", "", "", 1}}},
		{"x without count is part of the name", "x Forest\n", []row{{1, "x Forest", "x Forest", "", "", "", 1}}},
		{"no space after x is part of the name", "4xForest\n", []row{{1, "4xForest", "4xForest", "", "", "", 1}}},
		{"tab after count", "4\tForest\n", []row{{4, "Forest", "Forest", "", "", "", 1}}},
		{"tabs around", "\t2 Shock\t\n", []row{{2, "Shock", "Shock", "", "", "", 1}}},
		{"card named like a header", "Sideboard:\n1 Sideboard\n", []row{{1, "Sideboard", "Sideboard", "", "", "", 2}}},
		{"name ending in paren without pin", "Who // What\nWear (Wear // Tear)\n", []row{
			{1, "Who // What", "Who", "What", "", "", 1},
			{1, "Wear (Wear // Tear)", "Wear (Wear", "Tear)", "", "", 2},
		}},
		{"lowercase set and letters in collector", "1 Sol Ring (plst) SNC-51\n", []row{{1, "Sol Ring", "Sol Ring", "", "plst", "SNC-51", 1}}},
		{"foil marker after pin", "1 Sol Ring (C21) 263 *F*\n", []row{{1, "Sol Ring", "Sol Ring", "", "C21", "263", 1}}},
		{"quote in name", "1 \"Ach! Hans, Run!\"\n", []row{{1, "\"Ach! Hans, Run!\"", "\"Ach! Hans, Run!\"", "", "", "", 1}}},
		{"typographic apostrophe and non-ascii", "Lim-Dûl’s Vault\n", []row{{1, "Lim-Dûl’s Vault", "Lim-Dûl’s Vault", "", "", "", 1}}},
		{"slash comment vs face separator", "// Fire\nFire // Ice\n", []row{{1, "Fire // Ice", "Fire", "Ice", "", "", 2}}},
		{"count with leading zero", "04 Forest\n", []row{{4, "Forest", "Forest", "", "", "", 1}}},
		{"count with comma in name", "1 Urza, Lord High Artificer\n", []row{{1, "Urza, Lord High Artificer", "Urza, Lord High Artificer", "", "", "", 1}}},
		{"four commas not csv", "a,b,c,d\n", []row{{1, "a,b,c,d", "a,b,c,d", "", "", "", 1}}},
		{"comma name", "Alexi, Zephyr Mage\n", []row{{1, "Alexi, Zephyr Mage", "Alexi, Zephyr Mage", "", "", "", 1}}},
		{"only comments and headers", "# a\n// b\nDeck\nSideboard:\n", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cards, format, err := ParseAuto("", []byte(tc.in))
			if err != nil {
				t.Fatal(err)
			}
			if format != FormatNames {
				t.Fatalf("format = %q", format)
			}
			got := rowsOf(t, cards)
			if len(got) != len(tc.want) {
				t.Fatalf("got %d rows %+v, want %d", len(got), got, len(tc.want))
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("row %d = %+v, want %+v", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestDetectFormatEdgeCases(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want Format
	}{
		{"csv with CRLF and BOM", "\xEF\xBB\xBFcount,name,set,collector\r\n1,Sol Ring,lea,269\r\n", FormatCSV},
		{"four fields with quoted comma", "1,\"A, B\",x,1", FormatCSV},
		{"five fields is csv (parser rejects it)", "1,a,b,c,d", FormatCSV},
		{"three fields is csv (parser rejects it)", "1,Island,lea", FormatCSV},
		{"count header with three fields", "Count,name,set", FormatCSV},
		{"four non-numeric fields", "a,b,c,d", FormatNames},
		{"name with comma", "Alexi, Zephyr Mage", FormatNames},
		{"count and comma name", "1 Urza, Lord High Artificer", FormatNames},
		{"pinned list", "1 Sol Ring (C21) 263\n", FormatNames},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetectFormat([]byte(tc.in)); got != tc.want {
				t.Fatalf("DetectFormat = %q, want %q", got, tc.want)
			}
		})
	}
}

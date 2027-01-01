package decklist_parser

import (
	"strings"
	"testing"

	"cardconjurer-automation/pkg/common"
)

type row struct {
	count            int
	name, front, bck string
	set, collector   string
	line             int
}

func rowsOf(t *testing.T, cards []common.CardInfo) []row {
	t.Helper()
	var out []row
	for _, c := range cards {
		card := c.(*Card)
		out = append(out, row{card.Count, card.Name, card.NameFront, card.NameBack, card.Set, card.CollectorNumber, card.Line})
	}
	return out
}

func TestDetectFormat(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want Format
	}{
		{"csv card row", "1,Sol Ring,lea,269\n", FormatCSV},
		{"csv header", "count,name,set,collector\n1,Sol Ring,lea,269\n", FormatCSV},
		{"csv after blank lines and BOM", "\xEF\xBB\xBF\n\n1,\"Alexi, Zephyr Mage\",pcy,28\n", FormatCSV},
		{"one line name list", "sol ring", FormatNames},
		{"name list", "sol ring\nwild mongrel\n4 forest\n", FormatNames},
		{"name with comma", "1 Alexi, Zephyr Mage\n", FormatNames},
		{"three fields is csv", "1,Sol Ring,lea\n", FormatCSV},
		{"comment first", "# deck\n4 Forest\n", FormatNames},
		{"empty", "", FormatCSV},
		{"blank lines only", "\n \r\n", FormatCSV},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetectFormat([]byte(tc.in)); got != tc.want {
				t.Fatalf("DetectFormat = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseNames(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []row
	}{
		{"plain names", "sol ring\nwild mongrel\n4 forest\n", []row{
			{1, "sol ring", "sol ring", "", "", "", 1},
			{1, "wild mongrel", "wild mongrel", "", "", "", 2},
			{4, "forest", "forest", "", "", "", 3},
		}},
		{"counts with x", "4x Forest\n3X Island\n12 Swamp", []row{
			{4, "Forest", "Forest", "", "", "", 1},
			{3, "Island", "Island", "", "", "", 2},
			{12, "Swamp", "Swamp", "", "", "", 3},
		}},
		{"comments headers blanks", "# comment\n// other\nDeck\n\nMAINBOARD:\n1 Sol Ring\nSideboard:\n2 Shock\nCommander\n", []row{
			{1, "Sol Ring", "Sol Ring", "", "", "", 6},
			{2, "Shock", "Shock", "", "", "", 8},
		}},
		{"BOM and CRLF", "\xEF\xBB\xBF1 Sol Ring\r\n\r\n2 Shock\r\n", []row{
			{1, "Sol Ring", "Sol Ring", "", "", "", 1},
			{2, "Shock", "Shock", "", "", "", 3},
		}},
		{"name with comma", "1 Alexi, Zephyr Mage\n", []row{
			{1, "Alexi, Zephyr Mage", "Alexi, Zephyr Mage", "", "", "", 1},
		}},
		{"faces", "Fire // Ice\n1 Brass's Tunnel-Grinder // Tecutlan, the Searing Rift\n", []row{
			{1, "Fire // Ice", "Fire", "Ice", "", "", 1},
			{1, "Brass's Tunnel-Grinder // Tecutlan, the Searing Rift", "Brass's Tunnel-Grinder", "Tecutlan, the Searing Rift", "", "", 2},
		}},
		{"pinned", "1 Sol Ring (C21) 263\nArtist's Talent (PBLB) 124p\n4x Forest (lea) 294 *F*\n", []row{
			{1, "Sol Ring", "Sol Ring", "", "C21", "263", 1},
			{1, "Artist's Talent", "Artist's Talent", "", "PBLB", "124p", 2},
			{4, "Forest", "Forest", "", "lea", "294", 3},
		}},
		{"foil markers", "1 Sol Ring *F*\n1 Shock *E*\n", []row{
			{1, "Sol Ring", "Sol Ring", "", "", "", 1},
			{1, "Shock", "Shock", "", "", "", 2},
		}},
		{"leading number needs explicit count", "1 7 Dwarves\n", []row{
			{1, "7 Dwarves", "7 Dwarves", "", "", "", 1},
		}},
		{"no rows", "# nothing\n\n", nil},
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

func TestParseNamesErrors(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"zero count", "1 Sol Ring\n0 Forest\n", "line 2: count must be at least 1"},
		{"negative count", "# c\n\n-3 Forest\n", "line 3: count must be at least 1"},
		{"count only", "Sol Ring\n4\n", "line 2: empty card name"},
		{"count x only", "4x\n", "line 1: empty card name"},
		{"empty face", "Fire //  // Ice\n", "line 1: empty face 2"},
		{"huge count", "99999999999999999999 Forest\n", "line 1: invalid count"},
		{"bad collector", "1 Sol Ring (C21) -\n", "line 1: collector number"},
		{"only marker", "*F*\n", "line 1: empty card name"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := ParseAuto("", []byte(tc.in))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestParseAutoCSVUnchanged(t *testing.T) {
	in := "count,name,set,collector\n1,Sol Ring,lea,269\n"
	cards, format, err := ParseAuto("", []byte(in))
	if err != nil || format != FormatCSV {
		t.Fatalf("format %q err %v", format, err)
	}
	want, err := ParseReader("", strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 1 || *cards[0].(*Card) != *want[0].(*Card) || cards[0].(*Card).Line != 0 {
		t.Fatalf("got %+v", cards[0])
	}
}

func TestWriteResolvedCSV(t *testing.T) {
	cards := []common.CardInfo{
		NewCard(1, "Sol Ring", "lea", "269"),
		nil,
		NewCard(4, "Forest", "lea", "294"),
		NewCard(1, "Alexi, Zephyr Mage", "pcy", "28"),
		NewCard(1, "Fire // Ice", "apc", "128"),
		NewCard(1, "Unresolved", "", ""),
	}
	data, rows, err := WriteResolvedCSV(cards)
	if err != nil {
		t.Fatal(err)
	}
	want := "count,name,set,collector\n1,Sol Ring,lea,269\n4,Forest,lea,294\n1,\"Alexi, Zephyr Mage\",pcy,28\n1,Fire // Ice,apc,128\n"
	if string(data) != want {
		t.Fatalf("csv =\n%s\nwant\n%s", data, want)
	}
	wantRows := []int{0, -1, 1, 2, 3, -1}
	for i := range rows {
		if rows[i] != wantRows[i] {
			t.Fatalf("rows = %v, want %v", rows, wantRows)
		}
	}
	// The resolved CSV parses back as CSV with the same cards.
	back, format, err := ParseAuto("", data)
	if err != nil || format != FormatCSV || len(back) != 4 {
		t.Fatalf("parse back: %d cards, format %q, err %v", len(back), format, err)
	}
}

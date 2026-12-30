package decklist_parser

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"cardconjurer-automation/pkg/common"
)

type want struct {
	count      int
	front      string
	back       string
	set        string
	collector  string
	sanitFront string
}

func writeCSV(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "deck.csv")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParse(t *testing.T) {
	tests := []struct {
		name string
		csv  string
		want []want
	}{
		{"no header", "1,Island,lea,1\n", []want{{1, "Island", "", "lea", "1", "island"}}},
		{"header skipped", "count,name,set,number\n2,Island,lea,1\n", []want{{2, "Island", "", "lea", "1", "island"}}},
		{"blank lines", "\n1,Island,lea,1\n\n\n2,Swamp,lea,2\n\n", []want{
			{1, "Island", "", "lea", "1", "island"},
			{2, "Swamp", "", "lea", "2", "swamp"},
		}},
		{"quoted name with comma", "1,\"Hazezon, Shaper of Sand\",c17,1\n", []want{{1, "Hazezon, Shaper of Sand", "", "c17", "1", "hazezon_shaper_of_sand"}}},
		{"double faced trimmed", "1,  Delver of Secrets  //  Insectile Aberration ,isd,51\n", []want{{1, "Delver of Secrets", "Insectile Aberration", "isd", "51", "delver_of_secrets"}}},
		{"straight apostrophe", "1,Urza's Tower,atq,1\n", []want{{1, "Urza's Tower", "", "atq", "1", "urzas_tower"}}},
		{"typographic apostrophe", "1,Urza’s Tower,atq,1\n", []want{{1, "Urza’s Tower", "", "atq", "1", "urzas_tower"}}},
		// Pins current behavior; known bug, see docs/backlog.md #3.
		{"non-ascii name", "1,Mjölnir,khm,1\n", []want{{1, "Mjölnir", "", "khm", "1", "mjolnir"}}},
		{"count above one", "4,Island,lea,1\n", []want{{4, "Island", "", "lea", "1", "island"}}},
		{"count with spaces", " 3 ,Island,lea,1\n", []want{{3, "Island", "", "lea", "1", "island"}}},
		{"two printings", "1,Island,lea,1\n1,Island,leb,2\n", []want{
			{1, "Island", "", "lea", "1", "island"},
			{1, "Island", "", "leb", "2", "island"},
		}},
		{"no trailing newline", "1,Island,lea,1", []want{{1, "Island", "", "lea", "1", "island"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := New(writeCSV(t, tt.csv))
			if err != nil {
				t.Fatal(err)
			}
			cards, err := p.Parse()
			if err != nil {
				t.Fatal(err)
			}
			if len(cards) != len(tt.want) {
				t.Fatalf("got %d cards, want %d", len(cards), len(tt.want))
			}
			for i, w := range tt.want {
				c := cards[i]
				got := want{c.GetCount(), c.GetNameFront(), c.GetNameBack(), c.GetSet(), c.GetCollectorNumber(), common.SanitizeName(c.GetNameFront())}
				if got != w {
					t.Errorf("card %d: got %+v, want %+v", i, got, w)
				}
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name     string
		csv      string
		contains []string
	}{
		{"wrong column count", "1,Island,lea\n", []string{"deck.csv"}},
		{"too many columns", "1,Island,lea,1,extra\n", []string{"deck.csv"}},
		{"bad count after header", "count,name,set,number\n1,Island,lea,1\nx,Swamp,lea,2\n", []string{"deck.csv", "line 3", `"x"`}},
		{"bad count after data", "1,Island,lea,1\n\nabc,Swamp,lea,2\n", []string{"line 3", `"abc"`}},
		{"second header row", "count,name,set,number\ncount,name,set,number\n", []string{"line 2", `"count"`}},
		{"zero count", "0,Island,lea,1\n", []string{"line 1", "at least 1", "got 0"}},
		{"zero count later", "1,Island,lea,1\n0,Swamp,lea,2\n", []string{"line 2"}},
		{"negative count", "-2,Island,lea,1\n", []string{"line 1", "at least 1", "got -2"}},
		{"BOM header then bad count", "\ufeffcount,name,set,number\n1,Island,lea,1\nx,Swamp,lea,2\n", []string{"line 3", `"x"`}},
		{"empty name", "1,,lea,1\n", []string{"deck.csv", "line 1", "empty card name"}},
		{"blank name", "1,   ,lea,1\n", []string{"line 1", "empty card name"}},
		{"empty back face", "1,A // ,lea,1\n", []string{"line 1", "empty face 2"}},
		{"empty front face", "1, // B,lea,1\n", []string{"line 1", "empty face 1"}},
		{"empty middle face", "1,Ok,lea,1\n1,A //  // C,lea,1\n", []string{"line 2", "empty face 2"}},
		{"empty set", "1,Island,,1\n", []string{"deck.csv", "line 1", "empty set"}},
		{"whitespace set", "1,Island,   ,1\n", []string{"line 1", "empty set"}},
		{"empty collector", "1,Island,lea,\n", []string{"deck.csv", "line 1", "empty collector"}},
		{"set sanitizes empty", "1,Island,-,1\n", []string{"line 1", "set"}},
		{"collector sanitizes empty", "1,Island,lea,-\n", []string{"line 1", "collector"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := New(writeCSV(t, tt.csv))
			if err != nil {
				t.Fatal(err)
			}
			cards, err := p.Parse()
			if err == nil {
				t.Fatalf("expected error, got cards %v", cards)
			}
			for _, s := range tt.contains {
				if !strings.Contains(err.Error(), s) {
					t.Errorf("error %q does not contain %q", err, s)
				}
			}
		})
	}
}

// Regression for docs/backlog.md #12: Parse used to append to a struct field.
func TestParseTwiceIsIdempotent(t *testing.T) {
	p, err := New(writeCSV(t, "count,name,set,number\n2,Island,lea,1\n1,Swamp,lea,2\n"))
	if err != nil {
		t.Fatal(err)
	}
	first, err := p.Parse()
	if err != nil {
		t.Fatal(err)
	}
	second, err := p.Parse()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 2 || !reflect.DeepEqual(first, second) {
		t.Errorf("Parse not idempotent: first=%v second=%v", first, second)
	}
}

func TestParseEdgeCases(t *testing.T) {
	parse := func(t *testing.T, content string) ([]common.CardInfo, error) {
		t.Helper()
		p, err := New(writeCSV(t, content))
		if err != nil {
			t.Fatal(err)
		}
		return p.Parse()
	}

	t.Run("empty file", func(t *testing.T) {
		cards, err := parse(t, "")
		if err != nil || len(cards) != 0 {
			t.Errorf("got %v, %v", cards, err)
		}
	})
	t.Run("header only", func(t *testing.T) {
		cards, err := parse(t, "count,name,set,number\n")
		if err != nil || len(cards) != 0 {
			t.Errorf("got %v, %v", cards, err)
		}
	})
	t.Run("CRLF", func(t *testing.T) {
		cards, err := parse(t, "count,name,set,number\r\n1,Island,lea,1\r\n2,Swamp,lea,2\r\n")
		if err != nil || len(cards) != 2 || cards[1].GetCollectorNumber() != "2" {
			t.Errorf("got %v, %v", cards, err)
		}
	})
	t.Run("BOM with header", func(t *testing.T) {
		cards, err := parse(t, "\ufeffcount,name,set,number\n1,Island,lea,1\n")
		if err != nil || len(cards) != 1 {
			t.Errorf("got %v, %v", cards, err)
		}
	})
	t.Run("BOM without header", func(t *testing.T) {
		cards, err := parse(t, "\ufeff1,Sol Ring,c21,263\n2,Island,lea,1\n")
		if err != nil || len(cards) != 2 || cards[0].GetNameFront() != "Sol Ring" {
			t.Errorf("got %v, %v", cards, err)
		}
	})
	t.Run("three faces", func(t *testing.T) {
		cards, err := parse(t, "1,A // B // C,xyz,1\n")
		if err != nil || len(cards) != 1 {
			t.Fatalf("got %v, %v", cards, err)
		}
		if cards[0].GetNameFront() != "A" || cards[0].GetNameBack() != "B // C" {
			t.Errorf("front=%q back=%q", cards[0].GetNameFront(), cards[0].GetNameBack())
		}
	})
	t.Run("five faces", func(t *testing.T) {
		cards, err := parse(t, "1,Who // What // When // Where // Why,unh,1\n")
		if err != nil || len(cards) != 1 {
			t.Fatalf("got %v, %v", cards, err)
		}
		if cards[0].GetNameFront() != "Who" || cards[0].GetNameBack() != "What // When // Where // Why" {
			t.Errorf("front=%q back=%q", cards[0].GetNameFront(), cards[0].GetNameBack())
		}
	})
	t.Run("set and collector trimmed", func(t *testing.T) {
		cards, err := parse(t, "1,Island, lea , 12 \n")
		if err != nil || len(cards) != 1 {
			t.Fatalf("got %v, %v", cards, err)
		}
		if cards[0].GetSet() != "lea" || cards[0].GetCollectorNumber() != "12" {
			t.Errorf("set=%q collector=%q", cards[0].GetSet(), cards[0].GetCollectorNumber())
		}
	})
	t.Run("non-latin name allowed", func(t *testing.T) {
		cards, err := parse(t, "1,稲妻,m21,5\n")
		if err != nil || len(cards) != 1 {
			t.Errorf("got %v, %v", cards, err)
		}
	})
	t.Run("multi-line quoted field line number", func(t *testing.T) {
		_, err := parse(t, "1,\"Two\nLines\",lea,1\nx,Swamp,lea,2\n")
		if err == nil || !strings.Contains(err.Error(), "line 3") {
			t.Errorf("got %v, want line 3", err)
		}
	})
	t.Run("header preceded by blank line", func(t *testing.T) {
		cards, err := parse(t, "\ncount,name,set,number\n1,Island,lea,1\n")
		if err != nil || len(cards) != 1 {
			t.Errorf("got %v, %v", cards, err)
		}
	})
}

func TestNewMissingFile(t *testing.T) {
	_, err := New(filepath.Join(t.TempDir(), "missing.csv"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("got %v, want fs.ErrNotExist", err)
	}
}

func TestParseFileRemovedAfterNew(t *testing.T) {
	path := writeCSV(t, "1,Island,lea,1\n")
	p, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Parse(); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("got %v, want fs.ErrNotExist", err)
	}
}

func TestCardMethods(t *testing.T) {
	var _ common.CardInfo = (*Card)(nil)

	c := &Card{Count: 1, Name: "Delver of Secrets // Insectile Aberration", NameFront: "Delver of Secrets", NameBack: "Insectile Aberration", Set: "isd", CollectorNumber: "51"}
	if got, want := c.GetFullName(), "Delver of Secrets // Insectile Aberration (ISD #51)"; got != want {
		t.Errorf("GetFullName = %q, want %q", got, want)
	}
	if got := common.SanitizeName(c.GetNameFront()); got != "delver_of_secrets" {
		t.Errorf("front = %q", got)
	}
	if got := common.SanitizeName(c.GetNameBack()); got != "insectile_aberration" {
		t.Errorf("back = %q", got)
	}
}

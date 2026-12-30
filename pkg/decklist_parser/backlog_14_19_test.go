package decklist_parser

import (
	"strings"
	"testing"

	"cardconjurer-automation/pkg/common"
)

func TestParseBacklog14And19(t *testing.T) {
	tests := []struct {
		name    string
		csv     string
		wantErr string // substring; empty means success
		front   string
		back    string
	}{
		{name: "five faces", csv: "1,Who // What // When // Where // Why,mh3,1\n", front: "Who", back: "What // When // Where // Why"},
		{name: "extra spaces around separator still split", csv: "1,\"  A  //  B  \",s,1\n", front: "A", back: "B"},
		{name: "no-space slashes not split", csv: "1,A//B,s,1\n", front: "A//B", back: ""},
		{name: "tab-padded faces", csv: "1,\"\tA \t // B\t\",s,1\n", front: "A", back: "B"},
		{name: "empty trailing face", csv: "1,\"A // \",s,1\n", wantErr: "empty face 2"},
		{name: "empty leading face", csv: "1,\" // B\",s,1\n", wantErr: "empty face 1"},
		{name: "empty middle face", csv: "1,A //  // C,s,1\n", wantErr: "empty face 2"},
		{name: "whitespace name", csv: "1,   ,s,1\n", wantErr: "empty card name"},
		{name: "empty set", csv: "1,A,,1\n", wantErr: "empty set"},
		{name: "blank set", csv: "1,A,   ,1\n", wantErr: "empty set"},
		{name: "empty collector", csv: "1,A,s,\n", wantErr: "empty collector"},
		{name: "dash set", csv: "1,A,-,1\n", wantErr: "no letters or digits"},
		{name: "dash collector", csv: "1,A,s,-\n", wantErr: "no letters or digits"},
		{name: "star collector ok", csv: "1,A,s,★\n", front: "A"},
		{name: "non-latin name ok", csv: "1,Жертва,s,1\n", front: "Жертва"},
		{name: "padded set and collector", csv: "1,A, SET , 12 \n", front: "A"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := New(writeCSV(t, tt.csv))
			if err != nil {
				t.Fatal(err)
			}
			cards, err := p.Parse()
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
				}
				if !strings.Contains(err.Error(), "deck.csv") || !strings.Contains(err.Error(), "line 1") {
					t.Errorf("error lacks file name/line: %v", err)
				}
				if cards != nil {
					t.Errorf("partial result on error: %v", cards)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(cards) != 1 || cards[0].GetNameFront() != tt.front || cards[0].GetNameBack() != tt.back {
				t.Fatalf("got front=%q back=%q, want %q/%q", cards[0].GetNameFront(), cards[0].GetNameBack(), tt.front, tt.back)
			}
		})
	}
}

func TestParseErrorLineNumbers(t *testing.T) {
	tests := []struct {
		name, csv, want string
	}{
		{"after header", "count,name,set,number\n1,A,s,1\n1,B,-,2\n", "line 3"},
		{"after multi-line quoted field", "1,\"A\nB\",s,1\n1,C,,2\n", "line 3"},
		{"error row after multi-line quoted field", "1,A,s,1\n1,\"X\nY\",s,1\n1,Z,,1\n", "line 4"},
		{"after valid rows no partial", "1,A,s,1\n2,B,s,2\n1,C,s,\n", "line 3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, _ := New(writeCSV(t, tt.csv))
			cards, err := p.Parse()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want containing %q", err, tt.want)
			}
			if cards != nil {
				t.Errorf("partial result: %v", cards)
			}
		})
	}
}

func TestParseHeaderWithEmptySetIsSkipped(t *testing.T) {
	p, _ := New(writeCSV(t, "count,name,,\n1,A,s,1\n"))
	cards, err := p.Parse()
	if err != nil || len(cards) != 1 {
		t.Fatalf("cards=%v err=%v", cards, err)
	}
}

func TestStemCollisionOnPunctuatedCollector(t *testing.T) {
	p, err := New(writeCSV(t, "1,A,s1,2\n1,A,s,12\n1,A,s,1-2\n"))
	if err != nil {
		t.Fatal(err)
	}
	cards, err := p.Parse()
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 3 {
		t.Fatalf("got %d cards, want 3", len(cards))
	}
	s1x2 := common.CardStem(cards[0])
	sx12 := common.CardStem(cards[1])
	sx1dash2 := common.CardStem(cards[2])

	// "s1"+"2" and "s"+"12" must not collide.
	if s1x2 == sx12 {
		t.Errorf("stems of s1/2 and s/12 collide: %q", s1x2)
	}
	// Pins known collision, see docs/backlog.md #34; update when fixed.
	if sx12 != sx1dash2 {
		t.Errorf("collectors 12 and 1-2 now give different stems (%q vs %q); collision fixed, update this test", sx12, sx1dash2)
	}
}

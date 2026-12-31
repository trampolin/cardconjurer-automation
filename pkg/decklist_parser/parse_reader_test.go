package decklist_parser

import (
	"strings"
	"testing"
)

func TestParseReader(t *testing.T) {
	tests := []struct {
		name    string
		source  string
		input   string
		want    []string // GetFullName of each card
		wantErr string   // substring; empty = no error
	}{
		{
			name:   "header and rows",
			source: "deck.csv",
			input:  "count,name,set,number\n4,Llanowar Elves,7ed,253\n1,Fire // Ice,mh2,290\n",
			want:   []string{"Llanowar Elves (7ED #253)", "Fire // Ice (MH2 #290)"},
		},
		{
			name:  "BOM is stripped",
			input: "\xEF\xBB\xBF2,Sol Ring,c21,263\n",
			want:  []string{"Sol Ring (C21 #263)"},
		},
		{
			name:  "empty input has no cards",
			input: "",
			want:  nil,
		},
		{
			name:    "error with line number and no source",
			input:   "1,A,7ed,1\nx,B,7ed,2\n",
			wantErr: `decklist line 2: invalid count "x"`,
		},
		{
			name:    "error with line number and source",
			source:  "deck.csv",
			input:   "1,A,7ed,1\n1,B,7ed,2\n0,C,7ed,3\n",
			wantErr: `decklist "deck.csv" line 3: count must be at least 1`,
		},
		{
			name:    "wrong column count",
			input:   "1,A,7ed\n",
			wantErr: "read decklist:",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseReader(tc.source, strings.NewReader(tc.input))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %d cards, want %d", len(got), len(tc.want))
			}
			for i, c := range got {
				if c.GetFullName() != tc.want[i] {
					t.Errorf("card %d = %q, want %q", i, c.GetFullName(), tc.want[i])
				}
			}
		})
	}
}

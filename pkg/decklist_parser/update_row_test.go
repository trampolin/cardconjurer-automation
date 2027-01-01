package decklist_parser

import (
	"strings"
	"testing"
)

func TestUpdateRow(t *testing.T) {
	tests := []struct {
		name     string
		in       string
		row      int
		old, new [2]string
		want     string
		wantErr  string
	}{
		{
			name: "header and second row",
			in:   "count,name,set,number\n1,Card A,7ed,1\n2,Card B,7ed,2\n",
			row:  1, old: [2]string{"7ed", "2"}, new: [2]string{"m10", "146"},
			want: "count,name,set,number\n1,Card A,7ed,1\n2,Card B,m10,146\n",
		},
		{
			name: "no header, first row",
			in:   "1,Card A,7ed,1\n1,Card B,7ed,2\n",
			row:  0, old: [2]string{"7ED", " 1"}, new: [2]string{"m10", "146"},
			want: "1,Card A,m10,146\n1,Card B,7ed,2\n",
		},
		{
			name: "duplicate rows: only the addressed one changes",
			in:   "1,Island,7ed,335\n1,Island,7ed,335\n1,Island,7ed,335\n",
			row:  1, old: [2]string{"7ed", "335"}, new: [2]string{"m10", "240"},
			want: "1,Island,7ed,335\n1,Island,m10,240\n1,Island,7ed,335\n",
		},
		{
			name: "BOM kept, quoting normalized, blank line dropped",
			in:   "\xEF\xBB\xBFcount,name,set,collector\r\n\r\n1,\"Alexi, Zephyr Mage\",pcy,28\r\n",
			row:  0, old: [2]string{"pcy", "28"}, new: [2]string{"tpr", "9"},
			want: "\xEF\xBB\xBFcount,name,set,collector\n1,\"Alexi, Zephyr Mage\",tpr,9\n",
		},
		{
			name: "double-faced name with slashes and CRLF",
			in:   "1,Delver of Secrets // Insectile Aberration,isd,51\r\n1,Card B,7ed,2\r\n",
			row:  0, old: [2]string{"isd", "51"}, new: [2]string{"m19", "7"},
			want: "1,Delver of Secrets // Insectile Aberration,m19,7\n1,Card B,7ed,2\n",
		},
		{
			name: "BOM without header, quoted apostrophe and non-ASCII name",
			in:   "\xEF\xBB\xBF1,\"Jötun Grunt, O'Neil\",7ed,\"12\"\n",
			row:  0, old: [2]string{"7ed", "12"}, new: [2]string{"m10", "13"},
			want: "\xEF\xBB\xBF1,\"Jötun Grunt, O'Neil\",m10,13\n",
		},
		{
			name: "no trailing newline",
			in:   "1,Card A,7ed,1",
			row:  0, old: [2]string{"7ed", "1"}, new: [2]string{"m10", "2"},
			want: "1,Card A,m10,2\n",
		},
		{
			name: "old printing mismatch",
			in:   "1,Card A,7ed,1\n",
			row:  0, old: [2]string{"7ed", "2"}, new: [2]string{"m10", "1"},
			wantErr: "file changed",
		},
		{
			name: "row out of range",
			in:   "1,Card A,7ed,1\n",
			row:  3, old: [2]string{"7ed", "1"}, new: [2]string{"m10", "1"},
			wantErr: "no data row 3",
		},
		{
			name: "negative row",
			in:   "1,Card A,7ed,1\n",
			row:  -1, old: [2]string{"7ed", "1"}, new: [2]string{"m10", "1"},
			wantErr: "invalid row index",
		},
		{
			name: "malformed csv",
			in:   "1,Card A,7ed\n",
			row:  0, old: [2]string{"7ed", "1"}, new: [2]string{"m10", "1"},
			wantErr: "read decklist",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := UpdateRow([]byte(tc.in), tc.row, tc.old[0], tc.old[1], tc.new[0], tc.new[1])
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("got %q\nwant %q", got, tc.want)
			}
			// The result still parses to the same rows with the one change.
			cards, err := ParseReader("", strings.NewReader(string(got)))
			if err != nil {
				t.Fatalf("result does not parse: %v", err)
			}
			if c := cards[tc.row]; c.GetSet() != tc.new[0] || c.GetCollectorNumber() != tc.new[1] {
				t.Errorf("row %d = %s %s", tc.row, c.GetSet(), c.GetCollectorNumber())
			}
		})
	}
}

func TestRowIndexes(t *testing.T) {
	a, b, c := &Card{Name: "a"}, &Card{Name: "a"}, &Card{Name: "c"}
	all := []*Card{a, b, c}
	got := RowIndexes(all, []*Card{b, c, {Name: "x"}})
	want := []int{1, 2, -1}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("RowIndexes = %v, want %v", got, want)
		}
	}
}

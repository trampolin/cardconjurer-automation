package decklist_parser

import (
	"strings"
	"testing"
)

func TestDetectFormatHeaderEdgeCases(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want Format
	}{
		{"quoted header", "\"Quantity\",\"Name\",\"Set\",\"Number\"\n1,Aetherize,gtc,29\n", FormatCSV},
		{"crlf trailing spaces", "Quantity,Name,Set,Number  \r\n1,Aetherize,gtc,29  \r\n", FormatCSV},
		{"header then hash line", "Quantity,Name,Set,Number\n# x\n1,Aetherize,gtc,29\n", FormatNames},
		{"header then 4x name", "Quantity,Name,Set,Number\n4x Forest\n", FormatNames},
		{"quoted comma in header field", "Qty,\"Card, Name\",Set,Number\n1,Aetherize,gtc,29\n", FormatCSV},
		{"next count zero", "Qty,Name,Set,Number\n0,Aetherize,gtc,29\n", FormatCSV},
		{"next count negative", "Qty,Name,Set,Number\n-1,Aetherize,gtc,29\n", FormatCSV},
		{"tabs and whitespace lines between", "Qty,Name,Set,Number\n\t\n   \n\t \n1,Aetherize,gtc,29\n", FormatCSV},
		{"next line single field integer", "a,b,c,d\n4\n", FormatNames},
		{"next count with spaces", "Qty,Name,Set,Number\n 2 ,Aetherize,gtc,29\n", FormatCSV},
		{"five field header", "Qty,Name,Set,Number,Extra\n1,Aetherize,gtc,29,x\n", FormatNames},
		{"count header any case", "COUNT,Name\n", FormatCSV},
		{"empty", "", FormatCSV},
		{"only blanks", "\n \t\n", FormatCSV},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetectFormat([]byte(tc.in)); got != tc.want {
				t.Errorf("DetectFormat(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestParseAutoHeaderBadCount(t *testing.T) {
	for _, in := range []string{
		"Qty,Name,Set,Number\n0,Aetherize,gtc,29\n",
		"Qty,Name,Set,Number\n-1,Aetherize,gtc,29\n",
	} {
		_, format, err := ParseAuto("", []byte(in))
		if format != FormatCSV || err == nil || !strings.Contains(err.Error(), "line 2") {
			t.Errorf("%q: format %q err %v, want csv error with line 2", in, format, err)
		}
	}
}

func TestParseAutoQuotedHeader(t *testing.T) {
	in := "\"Quantity\",\"Name\",\"Set\",\"Number\"\r\n2,\"Alexi, Zephyr Mage\",pcy,28\r\n"
	cards, format, err := ParseAuto("", []byte(in))
	if err != nil || format != FormatCSV || len(cards) != 1 {
		t.Fatalf("format %q, %d cards, err %v", format, len(cards), err)
	}
	if cards[0].GetCount() != 2 || cards[0].GetNameFront() != "Alexi, Zephyr Mage" {
		t.Errorf("card = %+v", cards[0])
	}
}

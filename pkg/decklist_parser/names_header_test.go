package decklist_parser

import (
	"strings"
	"testing"
)

func TestDetectFormatAnyHeader(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want Format
	}{
		{"custom header", "Quantity,Name,Edition code,Collector number\n1,Aetherize,gtc,29\n", FormatCSV},
		{"bom crlf", "\xef\xbb\xbfQuantity,Name,Edition code,Collector number\r\n1,Aetherize,gtc,29\r\n", FormatCSV},
		{"blank lines after header", "Qty,Name,Set,Nr\n\n \n1,Aetherize,gtc,29\n", FormatCSV},
		{"header then names", "a,b,c,d\n4 Forest\n", FormatNames},
		{"header alone", "a,b,c,d\n", FormatNames},
		{"header then name with comma", "a,b,c,d\nAlexi, Zephyr Mage\n", FormatNames},
		{"three field header", "Qty,Name,Set\n1,Island,lea\n", FormatNames},
		{"wrong field count row", "Qty,Name,Set,Nr\n1,Island,lea\n", FormatCSV},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := DetectFormat([]byte(tc.in)); got != tc.want {
				t.Errorf("DetectFormat(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestParseAutoAnyHeader(t *testing.T) {
	inputs := []string{
		"Quantity,Name,Edition code,Collector number\n1,Aetherize,gtc,29\n1,An Offer You Can't Refuse,snc,51\n",
		"\xef\xbb\xbfQuantity,Name,Edition code,Collector number\r\n1,Aetherize,gtc,29\r\n1,An Offer You Can't Refuse,snc,51\r\n",
		"Quantity,Name,Edition code,Collector number\n\n1,Aetherize,gtc,29\n\n1,An Offer You Can't Refuse,snc,51\n",
	}
	for _, in := range inputs {
		cards, format, err := ParseAuto("", []byte(in))
		if err != nil || format != FormatCSV || len(cards) != 2 {
			t.Fatalf("%q: format %q, %d cards, err %v", in, format, len(cards), err)
		}
		if cards[0].GetNameFront() != "Aetherize" || !strings.EqualFold(cards[0].GetSet(), "gtc") || cards[0].GetCollectorNumber() != "29" {
			t.Errorf("%q: first card %+v", in, cards[0])
		}
		if cards[1].GetNameFront() != "An Offer You Can't Refuse" || !strings.EqualFold(cards[1].GetSet(), "snc") || cards[1].GetCollectorNumber() != "51" {
			t.Errorf("%q: second card %+v", in, cards[1])
		}
	}
}

func TestParseAutoHeaderWrongFieldCount(t *testing.T) {
	_, format, err := ParseAuto("", []byte("Qty,Name,Set,Nr\n1,Island,lea\n"))
	if format != FormatCSV || err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("format %q err %v, want csv error with line 2", format, err)
	}
}

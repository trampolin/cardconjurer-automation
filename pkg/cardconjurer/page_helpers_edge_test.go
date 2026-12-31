package cardconjurer

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParsePrintingEdgeCases(t *testing.T) {
	tests := []struct {
		text, set, num string
		ok             bool
	}{
		{"Name (Flavor Name) (SLD #123)", "sld", "123", true},
		{"Name (SLD #123) (Flavor)", "", "", false},
		{"Card (CMM #123a)", "cmm", "123a", true},
		{"Card (PLST #★)", "plst", "★", true},
		{"Card (PGRN #GR8)", "pgrn", "gr8", true},
		{"Card (PRM #2019-1)", "prm", "2019-1", true},
		{"Card (40K #12)", "40k", "12", true},
		{"Card (2XM #117)", "2xm", "117", true},
		{"Æther Vial (MM3 #213)", "mm3", "213", true},
		{"Card (SET #)", "", "", false},
		{"Card (#12)", "", "", false},
		{"", "", "", false},
	}
	for _, tc := range tests {
		s, n, ok := parsePrinting(tc.text)
		if s != tc.set || n != tc.num || ok != tc.ok {
			t.Errorf("%q: got (%q,%q,%v), want (%q,%q,%v)", tc.text, s, n, ok, tc.set, tc.num, tc.ok)
		}
	}
}

func TestSelectFaceOptionLeadingZerosAndDuplicates(t *testing.T) {
	opts := []importOption{{"A (X #07)", "a"}, {"A (X #7)", "b"}, {"A (X #7)", "c"}}
	find := func(o []importOption, set, num string) (string, bool) {
		v, err := selectFaceOption(o, set, num, "", false)
		return v, err == nil
	}
	// Exact match wins; the first duplicate wins.
	if v, ok := find(opts, "x", "7"); !ok || v != "b" {
		t.Errorf("7: got (%q,%v)", v, ok)
	}
	if v, ok := find(opts, "x", "07"); !ok || v != "a" {
		t.Errorf("07: got (%q,%v)", v, ok)
	}
	// Leading zeros are normalized when no exact match exists.
	if v, ok := find(opts[:1], "x", "7"); !ok || v != "a" {
		t.Errorf("7 vs #07: got (%q,%v)", v, ok)
	}
	if _, ok := find(opts, "x", ""); ok {
		t.Error("empty collector must not match")
	}
}

func TestDescribePrintingsLimits(t *testing.T) {
	opts := []importOption{{Text: "A (X #1)"}, {Text: "B (X #2)"}, {Text: "C (X #3)"}}
	tests := []struct {
		limit int
		want  string
	}{
		{3, "A (X #1); B (X #2); C (X #3)"},
		{4, "A (X #1); B (X #2); C (X #3)"},
		{2, "A (X #1); B (X #2); ... (1 more)"},
		{0, "3 available"},
		{-2, "3 available"},
	}
	for _, tc := range tests {
		if got := describePrintings(opts, tc.limit); got != tc.want {
			t.Errorf("limit %d: got %q, want %q", tc.limit, got, tc.want)
		}
	}
}

func TestSelectImportOptionJSOddValues(t *testing.T) {
	for _, v := range []string{"12", `a"b`, `a\b`, "a'b", "a\nb", "é"} {
		js := selectImportOptionJS(v)
		if n := strings.Count(js, jsString(v)); n != 2 {
			t.Errorf("value %q: literal appears %d times, want 2", v, n)
		}
		var back string
		if err := json.Unmarshal([]byte(jsString(v)), &back); err != nil || back != v {
			t.Errorf("value %q: literal does not round-trip: %q, %v", v, back, err)
		}
	}
}

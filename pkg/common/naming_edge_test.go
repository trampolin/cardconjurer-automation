package common

import (
	"strings"
	"testing"
)

func TestSanitizeNameEdgeCases(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"empty", "", ""},
		{"only punctuation", "!?-'’.,:;", ""},
		{"multiple spaces collapse", "A  B", "a_b"},
		{"leading and trailing spaces", " Sol Ring ", "sol_ring"},
		{"uppercase non-ASCII", "ÆTHER", "aether"},
		{"uppercase umlaut", "MJÖLNIR", "mjolnir"},
		{"star in name", "Star★Wars", "starwars"},
		{"japanese dropped", "稲妻", ""},
		{"cyrillic dropped", "Молния Bolt", "bolt"},
		{"double faced separator", "A // B", "a_b"},
		{"path separators", `a/b\c..d`, "abcd"},
		{"quotes and commas", `"Hello, World"`, "hello_world"},
		{"digits", "Borborygmos 2", "borborygmos_2"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := SanitizeName(tc.in); got != tc.want {
				t.Errorf("SanitizeName(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestSanitizeTokenEdgeCases(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", ""},
		{"KHM", "khm"},
		{"263★", "263star"},
		{"★1", "star1"},
		{" 12 a ", "12a"},
		{"1/2", "12"},
		{"é", ""},
		{"数", ""},
	}
	for _, tc := range tests {
		if got := SanitizeToken(tc.in); got != tc.want {
			t.Errorf("SanitizeToken(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestOutputAlwaysSafe(t *testing.T) {
	inputs := []string{
		"", "稲妻", "Молния", "../../etc/passwd", `a\b/c`, "Ünï’cødé — ☃", "İstanbul",
		"ẞ", "ǅ", "K", "ﬁ", "\x00nul", "tab\tname", "ÆTHER // Ünï",
	}
	for _, in := range inputs {
		for _, got := range []string{SanitizeName(in), SanitizeToken(in), CardFileName("p", fakeCard{in, in, in})} {
			for _, r := range got {
				if r > 127 {
					t.Errorf("non-ASCII %q in output %q (input %q)", r, got, in)
				}
			}
			if strings.ContainsAny(got, `/\`) || strings.Contains(got, "..") || strings.ContainsRune(got, 0) {
				t.Errorf("unsafe output %q for input %q", got, in)
			}
		}
	}
}

func TestNamingDeterministicAndDistinct(t *testing.T) {
	a := fakeCard{"Sol Ring", "C21", "263"}
	if CardFileName("p", a) != CardFileName("p", a) {
		t.Error("not deterministic")
	}
	// Same name, different set OR different collector must differ.
	if CardFileName("p", a) == CardFileName("p", fakeCard{"Sol Ring", "C20", "263"}) {
		t.Error("different set gives same name")
	}
	if CardFileName("p", a) == CardFileName("p", fakeCard{"Sol Ring", "C21", "264"}) {
		t.Error("different collector gives same name")
	}
	// Case of set/collector does not matter for the same printing.
	if CardFileName("p", a) != CardFileName("p", fakeCard{"sol ring", "c21", "263"}) {
		t.Error("case changes name")
	}
}

func TestCardStemEmptyEverything(t *testing.T) {
	if got := CardStem(fakeCard{"稲妻", "", ""}); got != "" {
		t.Errorf("stem = %q", got)
	}
	if got := CardStem(fakeCard{"稲妻", "M21", "5"}); got != "m21_5" {
		t.Errorf("fallback stem = %q", got)
	}
	for _, c := range []fakeCard{{" _ ", "lea", "1"}, {"A", "", "1"}, {"A", "x", ""}, {"", "", "1"}} {
		s := CardStem(c)
		if strings.HasPrefix(s, "_") || strings.HasSuffix(s, "_") || strings.Contains(s, "__") {
			t.Errorf("bad stem %q for %+v", s, c)
		}
	}
	// The decklist parser rejects rows that would reach this state (empty name,
	// set or collector); the function itself still degenerates to "p_.png".
	if got := CardFileName("p", fakeCard{"", "", ""}); got != "p_.png" {
		t.Errorf("file name = %q", got)
	}
}

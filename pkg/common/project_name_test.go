package common

import (
	"strings"
	"testing"
)

func TestSanitizeProjectName(t *testing.T) {
	tests := []struct{ in, want string }{
		{"My Deck", "my_deck"},
		{"Ärger", "arger"},
		{"a/b", "ab"},
		{`..\..\x`, "x"},
		{"../etc", "etc"},
		{"日本", "project"},
		{"", "project"},
		{"   ", "project"},
		{"a  b__c", "a_b_c"},
		{"deck_1", "deck_1"},
		{"project", "project"},
	}
	for _, tc := range tests {
		t.Run(tc.in, func(t *testing.T) {
			got := SanitizeProjectName(tc.in)
			if got != tc.want {
				t.Errorf("SanitizeProjectName(%q) = %q, want %q", tc.in, got, tc.want)
			}
			if strings.ContainsAny(got, `/\.`) {
				t.Errorf("result %q contains a path character", got)
			}
			if again := SanitizeProjectName(got); again != got {
				t.Errorf("not idempotent: %q -> %q", got, again)
			}
		})
	}
}

func TestIsFallbackProjectName(t *testing.T) {
	if !IsFallbackProjectName("日本") || !IsFallbackProjectName("") {
		t.Error("expected fallback")
	}
	if IsFallbackProjectName("My Deck") {
		t.Error("unexpected fallback")
	}
}

func TestCardFileNamesSanitizeProject(t *testing.T) {
	c := fakeCard{"Sol Ring", "c21", "263"}
	if got, want := CardFileName("My Deck/x", c), "my_deckx_sol_ring_c21_263.png"; got != want {
		t.Errorf("CardFileName = %q, want %q", got, want)
	}
	if got, want := CardFileName("日本", c), "project_sol_ring_c21_263.png"; got != want {
		t.Errorf("CardFileName fallback = %q, want %q", got, want)
	}
	if got := CardFileNameBack("a/b", c); strings.ContainsAny(got, "/\\") || !strings.HasPrefix(got, "ab_") {
		t.Errorf("CardFileNameBack = %q", got)
	}
	if got := CardFileNameBack("", c); !strings.HasPrefix(got, "project_") {
		t.Errorf("CardFileNameBack fallback = %q", got)
	}
}

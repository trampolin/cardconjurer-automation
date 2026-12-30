package common

import (
	"strings"
	"testing"
)

func TestSanitizeProjectNameEdges(t *testing.T) {
	long := strings.Repeat("ab ", 200)
	for _, in := range []string{"..", ".", "\\", "../../etc/passwd", `..\x`, "/", "", "   ", "日本語", long, "My Deck", "a/b\\c", "Deck: v2", "_x_"} {
		got := SanitizeProjectName(in)
		if got == "" || strings.ContainsAny(got, `/\.`) {
			t.Errorf("SanitizeProjectName(%q) = %q: empty or unsafe", in, got)
		}
		if again := SanitizeProjectName(got); again != got {
			t.Errorf("not idempotent: %q -> %q -> %q", in, got, again)
		}
	}
	for _, in := range []string{"..", ".", "\\", "", "日本語"} {
		if got := SanitizeProjectName(in); got != "project" {
			t.Errorf("SanitizeProjectName(%q) = %q, want project", in, got)
		}
	}
	if got := SanitizeProjectName("My Deck"); got != "my_deck" {
		t.Errorf("got %q", got)
	}
}

func TestCardFileNameSanitizedProjectUnchanged(t *testing.T) {
	c := dfcCard{front: "Sol Ring", set: "c21", num: "263"}
	a := CardFileName("My Deck", c)
	b := CardFileName(SanitizeProjectName("My Deck"), c)
	if a != b || a != "my_deck_sol_ring_c21_263.png" {
		t.Errorf("a=%q b=%q", a, b)
	}
}

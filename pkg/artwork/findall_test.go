package artwork

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestFindAll(t *testing.T) {
	tests := []struct {
		name  string
		files []string
		face  string
		want  []string // base names
	}{
		{"none", []string{"other.png"}, "Sol Ring", nil},
		{"exact only", []string{"Sol Ring.png"}, "Sol Ring", []string{"Sol Ring.png"}},
		{"sanitized only", []string{"sol_ring.png"}, "Sol Ring", []string{"sol_ring.png"}},
		{"exact and sanitized", []string{"Sol Ring.png", "sol_ring.png", "SOL_RING.PNG", "sol_ring.jpg"}, "Sol Ring",
			[]string{"Sol Ring.png", "SOL_RING.PNG", "sol_ring.png"}},
		{"several sanitized (ambiguous for Find)", []string{"sol_ring.png", "Sol  Ring.png"}, "Sol Ring",
			[]string{"Sol  Ring.png", "sol_ring.png"}},
		{"unrelated kept out", []string{"sol_ring_2.png", "sol.png"}, "Sol Ring", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, f := range tc.files {
				if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, err := FindAll(dir, tc.face)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, p := range got {
				names = append(names, filepath.Base(p))
			}
			slices.Sort(names)
			want := slices.Clone(tc.want)
			slices.Sort(want)
			// A case-insensitive file system may report the exact name once more under
			// its on-disk spelling; compare as sets of distinct lowercase names there.
			if !slices.Equal(dedupeFold(names), dedupeFold(want)) {
				t.Errorf("FindAll = %v, want %v", names, want)
			}
		})
	}
}

func dedupeFold(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		k := filepath.Base(s)
		l := lower(k)
		if !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	slices.Sort(out)
	return out
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func TestFindAllMissingFolder(t *testing.T) {
	got, err := FindAll(filepath.Join(t.TempDir(), "nope"), "X")
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := FindAll("", "X"); err != nil || got != nil {
		t.Fatalf("empty folder: %v, %v", got, err)
	}
}

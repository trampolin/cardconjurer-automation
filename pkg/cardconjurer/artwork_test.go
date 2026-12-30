package cardconjurer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindArtwork(t *testing.T) {
	tests := []struct {
		name      string
		files     []string // names ending in "/" are directories
		face      string
		want      string // file name expected, "" for none
		sanitized bool
		errParts  []string
	}{
		{name: "exact", files: []string{"Sol Ring.png"}, face: "Sol Ring", want: "Sol Ring.png"},
		{name: "exact wins", files: []string{"Sol Ring.png", "sol_ring.png"}, face: "Sol Ring", want: "Sol Ring.png"},
		{name: "underscore", files: []string{"sol_ring.png"}, face: "Sol Ring", want: "sol_ring.png", sanitized: true},
		{name: "uppercase ext", files: []string{"URZAS TOWER.PNG"}, face: "Urza's Tower", want: "URZAS TOWER.PNG", sanitized: true},
		{name: "typographic file", files: []string{"Urza’s Tower.png"}, face: "Urza's Tower", want: "Urza’s Tower.png", sanitized: true},
		{name: "typographic face", files: []string{"urzas_tower.png"}, face: "Urza’s Tower", want: "urzas_tower.png", sanitized: true},
		{name: "ambiguous", files: []string{"sol_ring.png", "sol ring!.png"}, face: "Sol Ring", errParts: []string{"Sol Ring", "sol ring!.png, sol_ring.png"}},
		{name: "non-latin no match", files: []string{"神.png"}, face: "龍"},
		{name: "non-latin exact", files: []string{"龍.png", "神.png"}, face: "龍", want: "龍.png"},
		{name: "directory ignored", files: []string{"Sol Ring.png/"}, face: "Sol Ring"},
		{name: "directory with sanitized name ignored", files: []string{"sol_ring.png/"}, face: "Sol Ring"},
		{name: "other extension ignored", files: []string{"sol_ring.jpg", "Sol Ring.txt"}, face: "Sol Ring"},
		{name: "back face", files: []string{"insectile_aberration.png"}, face: "Insectile Aberration", want: "insectile_aberration.png", sanitized: true},
		{name: "exact dir but sanitized file", files: []string{"Sol Ring.png/", "sol_ring.png"}, face: "Sol Ring", want: "sol_ring.png", sanitized: true},
		{name: "diacritics", files: []string{"jotun_grunt.png"}, face: "Jötun Grunt", want: "jotun_grunt.png", sanitized: true},
		{name: "no extension and png.bak ignored", files: []string{"sol_ring", "sol_ring.png.bak"}, face: "Sol Ring"},
		{name: "ambiguous order is sorted", files: []string{"sol_ring.png", "Sol Ring!.png", "sol  ring.png"}, face: "Sol Ring", errParts: []string{"Sol Ring", "Sol Ring!.png, sol  ring.png, sol_ring.png"}},
		{name: "no match", files: []string{"island.png"}, face: "Sol Ring"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, f := range tc.files {
				p := filepath.Join(dir, strings.TrimSuffix(f, "/"))
				if strings.HasSuffix(f, "/") {
					if err := os.Mkdir(p, 0o755); err != nil {
						t.Fatal(err)
					}
				} else if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, sanitized, err := findArtwork(dir, tc.face)
			if len(tc.errParts) > 0 {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				for _, s := range tc.errParts {
					if !strings.Contains(err.Error(), s) {
						t.Errorf("error %q does not contain %q", err, s)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := ""
			if tc.want != "" {
				want = filepath.Join(dir, tc.want)
			}
			if got != want || sanitized != tc.sanitized {
				t.Errorf("got (%q, %v), want (%q, %v)", got, sanitized, want, tc.sanitized)
			}
		})
	}
}

func TestFindArtworkFolders(t *testing.T) {
	if got, _, err := findArtwork("", "Island"); got != "" || err != nil {
		t.Errorf("empty folder: %q, %v", got, err)
	}
	if got, _, err := findArtwork(filepath.Join(t.TempDir(), "missing"), "Island"); got != "" || err != nil {
		t.Errorf("missing folder: %q, %v", got, err)
	}
}

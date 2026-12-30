package common

import "testing"

type fakeCard struct{ name, set, num string }

func (f fakeCard) GetFullName() string           { return f.name }
func (f fakeCard) GetCount() int                 { return 1 }
func (f fakeCard) GetNameFront() string          { return f.name }
func (f fakeCard) GetNameBack() string           { return "" }
func (f fakeCard) GetSanitizedNameFront() string { return SanitizeName(f.name) }
func (f fakeCard) GetSanitizedNameBack() string  { return "" }
func (f fakeCard) GetSet() string                { return f.set }
func (f fakeCard) GetCollectorNumber() string    { return f.num }

func TestCardStemAndFileName(t *testing.T) {
	tests := []struct {
		name, card, set, num string
		wantStem             string
	}{
		{"plain", "Sol Ring", "c21", "263", "sol_ring_c21_263"},
		{"umlaut", "Mjölnir", "khm", "1", "mjolnir_khm_1"},
		{"ligature", "Æther Vial", "mma", "2", "aether_vial_mma_2"},
		{"circumflex hyphen", "Lim-Dûl's Vault", "all", "3", "limduls_vault_all_3"},
		{"jotun", "Jötun Grunt", "ice", "4", "jotun_grunt_ice_4"},
		{"straight apostrophe", "Urza's Tower", "atq", "1", "urzas_tower_atq_1"},
		{"typographic apostrophe", "Urza’s Tower", "atq", "1", "urzas_tower_atq_1"},
		{"uppercase set", "Island", "LEA", "1", "island_lea_1"},
		{"star collector", "Island", "lea", "263★", "island_lea_263star"},
		{"letter collector", "Island", "lea", "12a", "island_lea_12a"},
		{"sharp s", "Straße", "xyz", "1", "strasse_xyz_1"},
		{"empty set", "Island", "", "", "island"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := fakeCard{tc.card, tc.set, tc.num}
			if got := CardStem(c); got != tc.wantStem {
				t.Errorf("CardStem = %q, want %q", got, tc.wantStem)
			}
			if got, want := CardFileName("deck", c), "deck_"+tc.wantStem+".png"; got != want {
				t.Errorf("CardFileName = %q, want %q", got, want)
			}
		})
	}
}

func TestPrintingsDistinct(t *testing.T) {
	cards := []fakeCard{
		{"Island", "lea", "1"},
		{"Island", "leb", "1"},
		{"Island", "lea", "2"},
		{"Island", "lea", "263"},
		{"Island", "lea", "263★"},
	}
	seen := map[string]bool{}
	for _, c := range cards {
		n := CardFileName("p", c)
		if seen[n] {
			t.Errorf("duplicate file name %q", n)
		}
		seen[n] = true
	}
}

func TestFileNameIsASCII(t *testing.T) {
	n := CardFileName("p", fakeCard{"Ünï’cødé — ☃ Card", "ÄÖ", "1★"})
	for _, r := range n {
		if r > 127 {
			t.Fatalf("non-ASCII in %q", n)
		}
	}
}

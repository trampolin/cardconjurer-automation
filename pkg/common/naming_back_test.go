package common

import "testing"

type dfcCard struct{ front, back, set, num string }

func (f dfcCard) GetFullName() string           { return f.front + " // " + f.back }
func (f dfcCard) GetCount() int                 { return 1 }
func (f dfcCard) GetNameFront() string          { return f.front }
func (f dfcCard) GetNameBack() string           { return f.back }
func (f dfcCard) GetSanitizedNameFront() string { return SanitizeName(f.front) }
func (f dfcCard) GetSanitizedNameBack() string  { return SanitizeName(f.back) }
func (f dfcCard) GetSet() string                { return f.set }
func (f dfcCard) GetCollectorNumber() string    { return f.num }

func TestCardStemBack(t *testing.T) {
	tests := []struct {
		name      string
		card      dfcCard
		wantFront string
		wantBack  string
	}{
		{"plain", dfcCard{"Delver of Secrets", "Insectile Aberration", "isd", "51"},
			"delver_of_secrets_isd_51", "insectile_aberration_isd_51"},
		{"diacritics", dfcCard{"Jötun", "Æther Wing", "KHM", "1"},
			"jotun_khm_1", "aether_wing_khm_1"},
		{"identical names", dfcCard{"Treasure", "Treasure", "xyz", "3"},
			"treasure_xyz_3", "treasure_xyz_3_back"},
		{"both non-latin", dfcCard{"表", "裏", "xyz", "3"},
			"xyz_3", "xyz_3_back"},
		{"front only latin", dfcCard{"Front", "裏", "xyz", "3"},
			"front_xyz_3", "xyz_3"},
		{"names sanitize equal", dfcCard{"Don't", "Dont", "s", "1"},
			"dont_s_1", "dont_s_1_back"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := CardStem(tc.card); got != tc.wantFront {
				t.Errorf("CardStem = %q, want %q", got, tc.wantFront)
			}
			if got := CardStemBack(tc.card); got != tc.wantBack {
				t.Errorf("CardStemBack = %q, want %q", got, tc.wantBack)
			}
			if got, want := CardFileNameBack("deck", tc.card), "deck_"+tc.wantBack+".png"; got != want {
				t.Errorf("CardFileNameBack = %q, want %q", got, want)
			}
			if CardFileName("deck", tc.card) == CardFileNameBack("deck", tc.card) {
				t.Error("front and back file names collide")
			}
		})
	}
}

func TestIsDoubleFacedLayout(t *testing.T) {
	tests := []struct {
		layout string
		want   bool
	}{
		{"transform", true},
		{"modal_dfc", true},
		{"double_faced_token", true},
		{"reversible_card", true},
		{"battle", true},
		{" Transform ", true},
		{"split", false},
		{"adventure", false},
		{"flip", false},
		{"aftermath", false},
		{"normal", false},
		{"", false},
	}
	for _, tc := range tests {
		t.Run(tc.layout, func(t *testing.T) {
			if got := IsDoubleFacedLayout(tc.layout); got != tc.want {
				t.Errorf("IsDoubleFacedLayout(%q) = %v, want %v", tc.layout, got, tc.want)
			}
		})
	}
}

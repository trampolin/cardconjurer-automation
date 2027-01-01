package render

import "testing"

func TestDarkTextColorlessScope(t *testing.T) {
	r := New()
	colorlessHalf := func(name string) Card {
		return Card{Name: name, ManaCost: "{4}", TypeLine: "Sorcery", OracleText: "Draw a card.", Artist: "A"}
	}
	artifactHalf := func(name string) Card {
		return Card{Name: name, ManaCost: "{4}", TypeLine: "Artifact", OracleText: "Draw a card.", Artist: "A"}
	}
	tests := []struct {
		name    string
		card    Card
		changes bool
	}{
		{"colorless split", Card{Name: "A // B", Halves: []Card{colorlessHalf("Alpha"), colorlessHalf("Beta")}}, true},
		{"artifact split", Card{Name: "A // B", Halves: []Card{artifactHalf("Alpha"), artifactHalf("Beta")}}, false},
		{"colorless transform front", Card{Name: "Spawn // Broodling", ManaCost: "{5}", TypeLine: "Creature \u2014 Eldrazi",
			OracleText: "Annihilator 1", Power: "4", Toughness: "4", Artist: "A",
			Face: Face{Kind: FaceTransform}}, true},
		{"colorless transform back", Card{Name: "Broodling", TypeLine: "Creature \u2014 Eldrazi",
			OracleText: "Annihilator 1", Power: "4", Toughness: "4", Artist: "A",
			Face: Face{Kind: FaceTransform, Back: true}}, true},
		{"colorless land", Card{Name: "Waste Land", TypeLine: "Land", OracleText: "{T}: Add {C}.", Artist: "A"}, false},
		{"wastes", Card{Name: "Wastes", TypeLine: "Basic Land", Artist: "A"}, false},
		{"artifact creature", Card{Name: "Golem", ManaCost: "{4}", TypeLine: "Artifact Creature \u2014 Golem",
			OracleText: "Trample", Power: "3", Toughness: "3", Artist: "A"}, false},
		{"gold", fixtures[4].card, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a, err := r.Render(tc.card, nil)
			if err != nil {
				t.Fatal(err)
			}
			b, err := r.Render(tc.card, nil, WithDarkTextOnWhite())
			if err != nil {
				t.Fatal(err)
			}
			if got := !pixEqual(a, b); got != tc.changes {
				t.Errorf("changed under dark text = %v, want %v", got, tc.changes)
			}
		})
	}
}

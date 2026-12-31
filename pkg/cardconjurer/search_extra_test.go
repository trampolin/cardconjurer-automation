package cardconjurer

import "testing"

func TestEscapeSearchPartNames(t *testing.T) {
	tests := map[string]string{
		"R&D's Secret Lair": "R%26D's Secret Lair",
		"+2 Mace":           "%2B2 Mace",
		"100%":              "100%25",
		"Æther Vial":        "Æther Vial",
		"Jötun’s Grasp":     "Jötun’s Grasp",
		"":                  "",
	}
	for in, want := range tests {
		if got := escapeSearchPart(in); got != want {
			t.Errorf("escapeSearchPart(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFirstPrintingOptionAgreesWithSelectFaceOption(t *testing.T) {
	tests := []struct {
		name string
		opts []importOption
		set  string
		num  string
	}{
		{"fallback unique", []importOption{{"A (X #07)", "a"}}, "x", "7"},
		{"exact and loose", []importOption{{"A (X #07)", "a"}, {"A (X #7)", "b"}}, "x", "7"},
		{"ambiguous", []importOption{{"A (X #07)", "a"}, {"A (X #007)", "b"}}, "x", "7"},
		{"missing", []importOption{{"A (X #1)", "a"}}, "x", "2"},
		{"empty set", []importOption{{"A (X #1)", "a"}}, "", "1"},
		{"star", []importOption{{"A (PLST #★)", "a"}}, "plst", "★"},
		{"zero", []importOption{{"A (X #0)", "a"}}, "x", "00"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			o, ok := firstPrintingOption(tc.opts, tc.set, tc.num)
			v, err := selectFaceOption(tc.opts, tc.set, tc.num, "", false)
			if ok != (err == nil) {
				t.Fatalf("firstPrintingOption ok=%v but selectFaceOption err=%v", ok, err)
			}
			if ok && o.Value != v {
				t.Errorf("first=%q select=%q", o.Value, v)
			}
		})
	}
}

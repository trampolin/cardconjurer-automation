package pipeline

import (
	"context"
	"image"
	"testing"

	"cardconjurer-automation/pkg/report"
)

// A colorless creature saga (Summon: Bahamut) still gets the art trim: the trim depends on
// the type line, not on the colors.
func TestColorlessCreatureSagaArtTrim(t *testing.T) {
	tests := []struct {
		name     string
		typeLine string
		border   string
		want     image.Rectangle
	}{
		{"colorless creature saga", "Enchantment Creature — Saga Dragon", "black", image.Rect(0, sagaArtTrimTop, sagaArtW, sagaArtBottom)},
		{"colorless artifact creature saga", "Artifact Creature — Saga Construct", "black", image.Rect(0, sagaArtTrimTop, sagaArtW, sagaArtBottom)},
		{"colorless creature saga borderless", "Enchantment Creature — Saga Dragon", "borderless", image.Rect(0, 0, sagaArtW, sagaArtBottom)},
		{"colorless artifact saga keeps full art", "Artifact Enchantment — Saga", "black", image.Rect(0, 0, sagaArtW, sagaArtH)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, []tcard{creatureSaga}, nil)
			e.src.art = tallArt()
			sc := sagaScryfallCard(creatureSaga, tc.typeLine, tc.border)
			sc.Colors = nil
			sc.ManaCost = "{9}"
			sc.OracleText = "(As this Saga enters and after your draw step, add a lore counter. Sacrifice after II.)\nI \u2014 A.\nII \u2014 B."
			e.src.cards[idKey(creatureSaga)] = sc
			res := e.run(t, context.Background(), 1)
			status(t, res, creatureSaga.GetFullName(), report.StatusRendered)
			if len(e.rf.arts) != 1 {
				t.Fatalf("rendered %d cards", len(e.rf.arts))
			}
			if got := e.rf.arts[0].Bounds(); got != tc.want {
				t.Errorf("art bounds %v, want %v", got, tc.want)
			}
		})
	}
}

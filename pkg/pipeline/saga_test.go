package pipeline

import (
	"context"
	"os"
	"testing"

	"cardconjurer-automation/pkg/render"
	"cardconjurer-automation/pkg/report"
)

// A card with Scryfall layout "saga" is a single-faced card: one PNG, no back.
func TestSagaLayoutRendersOnePNG(t *testing.T) {
	row := tcard{front: "History of Benalia", set: "dom", cn: "21"}
	e := newEnv(t, []tcard{row}, nil)
	sc := sfCard(row, "saga")
	sc.TypeLine, sc.Colors = "Enchantment \u2014 Saga", []string{"W"}
	sc.OracleText = "(As this Saga enters and after your draw step, add a lore counter. Sacrifice after III.)\nI, II \u2014 Create a Knight.\nIII \u2014 Knights get +2/+1."
	e.src.cards[idKey(row)] = sc

	res := e.run(t, context.Background(), 1)
	r := status(t, res, row.GetFullName(), report.StatusRendered)
	if r.HasBack || r.BackName != "" {
		t.Errorf("HasBack=%v BackName=%q, want none", r.HasBack, r.BackName)
	}
	if _, err := os.Stat(e.front(row)); err != nil {
		t.Errorf("missing front: %v", err)
	}
	entries, err := os.ReadDir(e.outDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("output files = %d, want 1", len(entries))
	}
	if len(e.rf.cards) != 1 || e.rf.cards[0].TypeLine != sc.TypeLine || e.rf.cards[0].Face.Kind != render.FaceNone {
		t.Errorf("rendered = %+v", e.rf.cards)
	}
}

// A transform card with a Saga front renders front and back like any transform card.
func TestSagaTransformFrontRendersTwoPNGs(t *testing.T) {
	row := tcard{front: "Fable", set: "neo", cn: "141"}
	e := newEnv(t, []tcard{row}, nil)
	sc := sfCard(row, "transform")
	sc.CardFaces[0].TypeLine = "Enchantment \u2014 Saga"
	sc.CardFaces[0].OracleText = "(As this Saga enters and after your draw step, add a lore counter.)\nI \u2014 A."
	e.src.cards[idKey(row)] = sc

	res := e.run(t, context.Background(), 1)
	r := status(t, res, row.GetFullName(), report.StatusRendered)
	if !r.HasBack {
		t.Error("HasBack = false")
	}
	if _, err := os.Stat(e.backNamed(row, "Insectile Aberration")); err != nil {
		t.Errorf("missing back: %v", err)
	}
}

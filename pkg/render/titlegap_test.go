package render

import (
	"math"
	"strings"
	"testing"
)

// titleRightEdge builds the texts of c, applies limitTitle and returns the right edge of
// the title box and the left edge of the mana cost (pixels); cost is 0 without a cost.
func titleRightEdge(t *testing.T, c Card) (titleRight, costLeft float64) {
	t.Helper()
	spec, err := selectFrame(c)
	if err != nil {
		t.Fatal(err)
	}
	text, err := buildTexts(c, options{}, spec, false)
	if err != nil {
		t.Fatal(err)
	}
	e, err := newEnv(newAssets(), cardPxW, cardPxH, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := limitTitle(e, text, strings.TrimSpace(c.ManaCost)); err != nil {
		t.Fatal(err)
	}
	costW := testCostWidth(t, e, strings.TrimSpace(c.ManaCost))
	for _, ft := range text {
		if ft.style.font == fontGoudy {
			titleRight = (ft.style.box.x + ft.style.box.w) * cardPxW
		}
	}
	if costW > 0 {
		costLeft = (manaBox.x+manaBox.w)*cardPxW - costW
	}
	return titleRight, costLeft
}

// testCostWidth measures the mana cost the way limitTitle does (0 without a cost).
func testCostWidth(t *testing.T, e *env, manaCost string) float64 {
	t.Helper()
	if manaCost == "" {
		return 0
	}
	segs, err := parseManaCost(manaCost)
	if err != nil {
		t.Fatal(err)
	}
	m := e.measurer(fontPlantin)
	w := 0.0
	for _, s := range segs {
		w += m(s, manaSize*float64(e.h))
	}
	return w
}

func TestTitleKeepsGapToManaCost(t *testing.T) {
	gap := titleCostGap * cardPxW
	tests := []struct {
		name string
		card Card
	}{
		{"normal long title, wide cost", Card{Name: "Greatest Show in the Multiverse of Madness", ManaCost: "{7}{W}{U}{B}{R}{G}", TypeLine: "Artifact"}},
		{"saga", sagaKnights},
		{"saga greatest show", sagaGreatestShow},
		{"transform front", Card{Name: "A Very Long Transforming Front Face Name", ManaCost: "{4}{W}{W}{W}", TypeLine: "Creature", Face: Face{Kind: FaceTransform}}},
		{"transform back with cost", Card{Name: "A Very Long Transforming Back Face Name", ManaCost: "{4}{W}{W}", TypeLine: "Creature", Face: Face{Kind: FaceTransform, Back: true}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			right, costLeft := titleRightEdge(t, tc.card)
			if costLeft == 0 {
				t.Fatal("no cost measured")
			}
			if right > costLeft-gap+1e-6 {
				t.Errorf("title ends at %.1f, cost starts at %.1f: gap %.1f, want >= %.1f", right, costLeft, costLeft-right, gap)
			}
			if _, err := Render(tc.card, nil); err != nil {
				t.Errorf("Render: %v", err)
			}
		})
	}
}

// A title without a cost keeps its normal box.
func TestTitleWithoutCostUnaffected(t *testing.T) {
	c := Card{Name: "A Very Long Name Without Any Mana Cost At All", TypeLine: "Land"}
	right, _ := titleRightEdge(t, c)
	if want := (titleBox.x + titleBox.w) * cardPxW; math.Abs(right-want) > 1e-6 {
		t.Errorf("title right edge %.2f, want %.2f", right, want)
	}
}

// A title box never collapses, however wide the mana cost is.
func TestTitleBoxMinimumWidth(t *testing.T) {
	c := Card{Name: "Title", ManaCost: strings.Repeat("{1}", 30), TypeLine: "Artifact"}
	spec, err := selectFrame(c)
	if err != nil {
		t.Fatal(err)
	}
	text, err := buildTexts(c, options{}, spec, false)
	if err != nil {
		t.Fatal(err)
	}
	e, err := newEnv(newAssets(), cardPxW, cardPxH, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := limitTitle(e, text, strings.TrimSpace(c.ManaCost)); err != nil {
		t.Fatal(err)
	}
	costW := testCostWidth(t, e, strings.TrimSpace(c.ManaCost))
	if costW < 0.7*cardPxW {
		t.Fatalf("cost width %.0f is not wide enough for this test", costW)
	}
	for _, ft := range text {
		if ft.style.font == fontGoudy && ft.style.box.w < titleMinW-1e-9 {
			t.Errorf("title width %.3f W, want >= %.1f", ft.style.box.w, titleMinW)
		}
	}
}

// A short cost leaves the box alone when the gap is already there.
func TestTitleBoxNotGrownByCost(t *testing.T) {
	c := Card{Name: "Short", ManaCost: "{W}", TypeLine: "Creature"}
	right, _ := titleRightEdge(t, c)
	if max := (titleBox.x + titleBox.w) * cardPxW; right > max+1e-6 {
		t.Errorf("title right edge %.2f grew beyond %.2f", right, max)
	}
}

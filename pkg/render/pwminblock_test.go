package render

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func pwSolveCard(t *testing.T, c Card) (plan pwPlan, pc *pwCard, err error) {
	t.Helper()
	pc, err = buildPlaneswalker(c)
	if err != nil {
		t.Fatal(err)
	}
	e, err := newEnv(New().a, cardPxW, cardPxH, false)
	if err != nil {
		t.Fatal(err)
	}
	plan, err = e.pwSolve(pc)
	return plan, pc, err
}

func shortAbilities(n int) Card {
	var lines []string
	for i := 0; i < n; i++ {
		lines = append(lines, fmt.Sprintf("+%d: Draw a card.", i+1))
	}
	return Card{Name: "Many", TypeLine: "Legendary Planeswalker \u2014 Test", OracleText: strings.Join(lines, "\n"),
		Loyalty: "3", Colors: []string{"U"}, ColorIdentity: []string{"U"}}
}

func allPWCards() []Card {
	cards := []Card{mdfcValkiBack, dfcJaceBack, shortAbilities(2), shortAbilities(5)}
	for _, f := range planeswalkerFixtures {
		cards = append(cards, f.card)
	}
	return cards
}

// Shields never overlap (centers at least a scaled shield height apart), stay inside the
// rules box (above the hint divider on hint faces), and are never scaled below 75%.
func TestPWShieldsNeverOverlap(t *testing.T) {
	for _, c := range allPWCards() {
		t.Run(c.Name, func(t *testing.T) {
			plan, pc, err := pwSolveCard(t, c)
			if err != nil {
				t.Fatal(err)
			}
			if plan.scale < pwMinShieldScale-1e-9 || plan.scale > 1 {
				t.Errorf("shield scale %.2f out of range", plan.scale)
			}
			sh := pwCostShieldH * plan.scale * cardPxH
			shift := pwTextRaise * plan.size
			prev, bottom := -1e9, pwBottom*cardPxH
			if pc.bottom != 0 {
				bottom = hintDividerY() * cardPxH
			}
			for i, b := range pc.blocks {
				if b.cost == "" {
					continue
				}
				cy := plan.tops[i] + shift + plan.heights[i]/2
				if cy-prev < sh+pwCenterGap*cardPxH-1e-9 {
					t.Errorf("block %d: shield centers %.1f apart, want at least %.1f (shield %.1f + gap)", i, cy-prev, sh+pwCenterGap*cardPxH, sh)
				}
				if cy-sh/2 < pwTop*cardPxH-1e-9 || cy+sh/2 > bottom-pwDropPx+1e-9 {
					t.Errorf("block %d: shield [%.1f, %.1f] outside the box [%.1f, %.1f]", i, cy-sh/2, cy+sh/2, pwTop*cardPxH, bottom)
				}
				prev = cy
			}
		})
	}
}

// Cards whose spacious text is large enough or close to the best keep the spacious layout
// (full-size shields, every costed block at least shield height + gap tall); a tight card
// (Tibalt) gets the tighter layout with a clearly larger text size.
func TestPWSpaciousPriority(t *testing.T) {
	for _, f := range planeswalkerFixtures {
		plan, pc, err := pwSolveCard(t, f.card)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%s: text %.1f px, shield scale %.2f", f.file, plan.size, plan.scale)
		if plan.scale != 1 {
			t.Errorf("%s: scale %.2f", f.file, plan.scale)
		}
		for i, b := range pc.blocks {
			if b.cost != "" && plan.heights[i] < pwMinBlockH*cardPxH-1e-9 {
				t.Errorf("%s: block %d height %.1f is not spacious", f.file, i, plan.heights[i])
			}
		}
	}
	plan, pc, err := pwSolveCard(t, mdfcValkiBack)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Tibalt: text %.1f px, shield scale %.2f", plan.size, plan.scale)
	spacious := true
	for i, b := range pc.blocks {
		if b.cost != "" && plan.heights[i] < pwMinBlockH*cardPxH-1e-9 {
			spacious = false
		}
	}
	if spacious || plan.size < 40 {
		t.Errorf("Tibalt: spacious=%v text %.1f px; want the tight layout with text >= 40 px", spacious, plan.size)
	}
}

func TestPWPreferSpaciousThreshold(t *testing.T) {
	const h = cardPxH
	def := pwSize * h
	tests := []struct {
		name        string
		sp, oth     float64
		othOK, want bool
	}{
		{"nothing else fits", 20, 0, false, true},
		{"at 85% of the default", pwSpaciousMinShare * def, 1e9, true, true},
		{"just below 85% and far from best", pwSpaciousMinShare*def - 1, def, true, false},
		{"within 90% of best", 45, 50, true, true},
		{"just below 90% of best", 44.9, 50, true, false},
	}
	for _, tc := range tests {
		if got := pwPreferSpacious(tc.sp, tc.oth, tc.othOK, h); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A tight card gets a bigger text size from the center-distance or shrunk-shield layout
// than the spacious layout allows.
func TestPWTightCardUsesBiggerText(t *testing.T) {
	plan, pc, err := pwSolveCard(t, mdfcValkiBack)
	if err != nil {
		t.Fatal(err)
	}
	e, err := newEnv(New().a, cardPxW, cardPxH, false)
	if err != nil {
		t.Fatal(err)
	}
	sp, ok := e.pwSearch(pc, true)
	if !ok {
		t.Fatal("spacious search fits nothing")
	}
	spaciousSize := sp.size
	if plan.size <= spaciousSize {
		t.Errorf("size %.0f is not larger than the spacious layout's %.0f", plan.size, spaciousSize)
	}
	t.Logf("Tibalt: text %.0f px (spacious only: %.0f), shield scale %.2f", plan.size, spaciousSize, plan.scale)
}

// Shields shrink (but not below 75%) before the text shrinks further.
func TestPWShieldsShrinkBeforeText(t *testing.T) {
	var found bool
	for n := 3; n <= 8; n++ {
		plan, _, err := pwSolveCard(t, shortAbilities(n))
		if err != nil {
			t.Fatal(err)
		}
		if plan.scale < 1 {
			found = true
			if plan.scale < pwMinShieldScale-1e-9 {
				t.Errorf("n=%d scale %.2f", n, plan.scale)
			}
		}
	}
	if !found {
		t.Error("no card used shrunk shields")
	}
}

func TestPWCenterPlacement(t *testing.T) {
	hs := []float64{60, 60, 60}
	costed := []bool{true, true, true}
	// Box 400 high, shields 100 high need centers 106 apart: 3 blocks fit.
	tops, ok := pwPlaceCenters(hs, costed, 0, 400, 10, 0, 106, 100, 400)
	if !ok {
		t.Fatal("want fit")
	}
	for i := 1; i < 3; i++ {
		if d := (tops[i] + 30) - (tops[i-1] + 30); d < 106-1e-9 {
			t.Errorf("centers %d,%d %.1f apart", i-1, i, d)
		}
	}
	// Four such blocks need 3*106 + 100 = 418 > 400.
	if _, ok := pwPlaceCenters(append(hs, 60), append(costed, true), 0, 400, 10, 0, 106, 100, 400); ok {
		t.Error("four shields in 400 px must not fit")
	}
}

func TestPWOverflowStillReported(t *testing.T) {
	long := strings.Repeat("Exile target creature or artifact. ", 60)
	c := shortAbilities(0)
	c.OracleText = strings.Repeat("+1: "+long+"\n", 40)
	_, _, err := pwSolveCard(t, c)
	if !errors.Is(err, ErrTextOverflow) {
		t.Errorf("err = %v, want ErrTextOverflow", err)
	}
}

// Many short abilities still render. Nine of them do not fit with shields kept apart even at
// 75%, so the last-resort layout is used (shields may touch, scale 1); seven fit with
// shrunk shields.
func TestPWManyAbilitiesPaths(t *testing.T) {
	e, err := newEnv(New().a, cardPxW, cardPxH, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		n          int
		lastResort bool
	}{{7, false}, {9, true}} {
		pc, err := buildPlaneswalker(shortAbilities(tc.n))
		if err != nil {
			t.Fatal(err)
		}
		_, spOK := e.pwSearch(pc, true)
		oth, othOK := e.pwSearch(pc, false)
		plan, err := e.pwSolve(pc)
		if err != nil {
			t.Fatalf("n=%d: %v", tc.n, err)
		}
		if spOK {
			t.Errorf("n=%d: the spacious layout should not fit", tc.n)
		}
		if tc.lastResort {
			if othOK || plan.scale != 1 {
				t.Errorf("n=%d: othOK=%v scale=%.2f, want the last-resort layout", tc.n, othOK, plan.scale)
			}
		} else if !othOK || plan.size != oth.size || plan.scale >= 1 {
			t.Errorf("n=%d: othOK=%v size %.1f (tighter %.1f) scale %.2f, want the tighter layout with shrunk shields",
				tc.n, othOK, plan.size, oth.size, plan.scale)
		}
	}
}

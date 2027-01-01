package render

import (
	"math"
	"strings"
	"testing"
)

// Colorless saga frames on DFC faces: the frame choice ignores the face kind.
func TestSagaFrameColorlessDFCFace(t *testing.T) {
	tests := []struct {
		name string
		card Card
		want string
	}{
		{"transform back artifact saga", Card{TypeLine: "Artifact Enchantment \u2014 Saga", Face: Face{Kind: FaceTransform, Back: true}}, "a"},
		{"transform front colorless saga", Card{TypeLine: "Enchantment \u2014 Saga", Face: Face{Kind: FaceTransform}}, "c"},
		{"modal artifact creature saga", Card{TypeLine: "Artifact Creature \u2014 Saga Construct", Face: Face{Kind: FaceModal, OtherTypeLine: "Land"}}, "a"},
		{"artifact land saga face stays land", Card{TypeLine: "Artifact Land \u2014 Saga", Face: Face{Kind: FaceTransform}}, "l"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := selectSagaFrame(tc.card)
			if err != nil {
				t.Fatal(err)
			}
			if got.Frame != tc.want || got.Pinline != tc.want || got.Rules != tc.want {
				t.Errorf("frame = %+v, want %s", got, tc.want)
			}
		})
	}
}

func TestRenderColorlessSagaDFCFaces(t *testing.T) {
	lore := "(As this Saga enters and after your draw step, add a lore counter.)\nI \u2014 A.\nII \u2014 Exile this Saga, then return it transformed."
	tests := []struct {
		name string
		card Card
	}{
		{"transform front", Card{Name: "Colorless Front Saga", ManaCost: "{3}", TypeLine: "Enchantment \u2014 Saga", OracleText: lore, Artist: "A", Face: Face{Kind: FaceTransform}}},
		{"transform back with cost", Card{Name: "Artifact Back Saga", ManaCost: "{3}", TypeLine: "Artifact Enchantment \u2014 Saga", OracleText: "(As this Saga enters and after your draw step, add a lore counter. Sacrifice after II.)\nI \u2014 A.\nII \u2014 B.", Artist: "A", Face: Face{Kind: FaceTransform, Back: true}}},
		{"modal artifact creature saga", Card{Name: "Modal Construct Saga", ManaCost: "{2}", TypeLine: "Artifact Creature \u2014 Saga Construct", OracleText: lore, Power: "2", Toughness: "2", Artist: "A", Face: Face{Kind: FaceModal, OtherTypeLine: "Land", OtherManaCost: "{1}"}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			img, err := Render(tc.card, portraitArt())
			if err != nil {
				t.Fatal(err)
			}
			if b := img.Bounds(); b.Dx() != 1644 || b.Dy() != 2244 {
				t.Errorf("size = %v", b)
			}
		})
	}
}

// Colorless frames render for a range of texts without an error (long text shrinks).
func TestRenderColorlessSagaFramesAllTypes(t *testing.T) {
	for _, tl := range []string{
		"Enchantment \u2014 Saga",
		"Artifact Enchantment \u2014 Saga",
		"Artifact Enchantment Creature \u2014 Saga Construct",
	} {
		c := sagaWith(sagaHistory.OracleText, func(c *Card) {
			c.TypeLine, c.Colors, c.ColorIdentity, c.ManaCost = tl, nil, nil, "{4}"
			if strings.Contains(tl, "Creature") {
				c.Power, c.Toughness = "4", "4"
			}
		})
		if _, err := Render(c, portraitArt()); err != nil {
			t.Errorf("%s: %v", tl, err)
		}
	}
}

// reminderOf builds a saga whose reminder block has the lore line plus n extra lines.
func reminderOf(n int) Card {
	oracle := sagaLore
	for i := 0; i < n; i++ {
		oracle += "\nFlying"
	}
	return sagaWith(oracle+"\nI \u2014 A.\nII \u2014 B.\nIII \u2014 C.\nIV \u2014 D.", func(c *Card) {
		c.ManaCost = "{2}{W}"
	})
}

// The reminder column rule: the wide column (x 0.1) only when the block ends above
// sagaBannerFreeY, otherwise the chapter column. Checked across growing blocks, also at
// the switch point.
func TestSagaReminderColumnBoundary(t *testing.T) {
	H := float64(cardPxH)
	wideX := sagaReminderBox.x * cardPxW
	chapX := sagaChapterX * cardPxW
	sawWide, sawChapter := false, false
	for n := 0; n <= 8; n++ {
		c := reminderOf(n)
		_, plan := solveSaga(t, c)
		end := plan.remY + plan.remLay.Height
		switch {
		case math.Abs(plan.remX-wideX) < 1e-6:
			sawWide = true
			if end > sagaBannerFreeY*H+1e-6 {
				t.Errorf("n=%d: wide column but block ends at %.1f > %.1f", n, end, sagaBannerFreeY*H)
			}
			if sawChapter {
				t.Errorf("n=%d: back to the wide column after the chapter column", n)
			}
		case math.Abs(plan.remX-chapX) < 1e-6:
			sawChapter = true
		default:
			t.Errorf("n=%d: remX = %.2f, want %.2f or %.2f", n, plan.remX, wideX, chapX)
		}
		if _, err := Render(c, portraitArt()); err != nil {
			t.Errorf("n=%d: Render: %v", n, err)
		}
	}
	if !sawWide || !sawChapter {
		t.Errorf("sweep did not cross the boundary: wide %v, chapter %v", sawWide, sawChapter)
	}
}

// One extra line on top of a reminder that just fits: the block is still laid out without
// overlapping the first divider.
func TestSagaReminderOneExtraLineStaysAboveChapters(t *testing.T) {
	for n := 0; n <= 3; n++ {
		_, plan := solveSaga(t, reminderOf(n))
		if len(plan.tops) == 0 {
			t.Fatal("no chapters")
		}
		if end := plan.remY + plan.remLay.Height; end > plan.tops[0]+1e-6 {
			t.Errorf("n=%d: reminder ends at %.1f, below the first divider at %.1f", n, end, plan.tops[0])
		}
	}
}

// A DFC saga face has a shorter reminder (no Sacrifice) and must stay clear of the banner.
func TestSagaReminderDFCFaceClearsBanner(t *testing.T) {
	edges := bannerRightEdges(t)
	body, plan := solveSaga(t, sagaFableFront)
	if len(body.reminder) == 0 {
		t.Fatal("no reminder")
	}
	if strings.Contains(sagaFableFront.OracleText, "Sacrifice") {
		t.Fatal("fixture changed: expected no Sacrifice in the DFC reminder")
	}
	for _, ln := range plan.remLay.Lines {
		if len(ln.Items) == 0 {
			continue
		}
		left := plan.remX + ln.Items[0].X
		top := plan.remY + ln.Y
		for y := int(top); y < int(top+plan.remSize) && y < cardPxH; y++ {
			if float64(edges[y]) >= left {
				t.Fatalf("line at y %.0f x %.0f overlaps banner edge %d", top, left, edges[y])
			}
		}
	}
	if end := plan.remY + plan.remLay.Height; end > plan.tops[0] {
		t.Errorf("reminder ends at %.1f below the first divider %.1f", end, plan.tops[0])
	}
}

// Title gap edge cases.

func TestTitleGapWidestCostLongestName(t *testing.T) {
	gap := titleCostGap * cardPxW
	for _, kind := range []struct {
		name string
		face Face
		tl   string
	}{
		{"normal", Face{}, "Creature"},
		{"transform front", Face{Kind: FaceTransform}, "Creature"},
		{"transform back", Face{Kind: FaceTransform, Back: true}, "Creature"},
		{"modal front", Face{Kind: FaceModal, OtherTypeLine: "Land"}, "Creature"},
		{"saga", Face{}, "Enchantment \u2014 Saga"},
	} {
		t.Run(kind.name, func(t *testing.T) {
			c := Card{
				Name:     "Abcdefghij Klmnopqrs Tuvwxyz Abcdefgh",
				ManaCost: "{W}{U}{B}{R}{G}{W}{U}{B}", TypeLine: kind.tl, Face: kind.face,
				OracleText: "I \u2014 A.\nII \u2014 B.", Artist: "A",
			}
			right, costLeft := titleRightEdge(t, c)
			if right > costLeft-gap+1e-6 {
				t.Errorf("title ends %.1f, cost starts %.1f: gap %.1f < %.1f", right, costLeft, costLeft-right, gap)
			}
			if right <= titleBox.x*cardPxW {
				t.Errorf("title box collapsed: right %.1f", right)
			}
			if _, err := Render(c, portraitArt()); err != nil {
				t.Errorf("Render: %v", err)
			}
		})
	}
}

// A planeswalker with a long name and a wide cost renders and keeps the gap.
func TestTitleGapPlaneswalkerLongName(t *testing.T) {
	c := Card{
		Name: "Nicol Bolas, the Ravager of All Things Ancient", ManaCost: "{2}{U}{B}{R}{W}{G}",
		TypeLine: "Legendary Planeswalker \u2014 Bolas", Loyalty: "5", Colors: []string{"W", "U", "B", "R", "G"},
		OracleText: "+1: Draw a card.\n\u22123: Destroy target creature.\n\u22128: Win the game.", Artist: "A",
	}
	right, costLeft := titleRightEdge(t, c)
	if gap := titleCostGap * cardPxW; right > costLeft-gap+1e-6 {
		t.Errorf("gap %.1f < %.1f", costLeft-right, gap)
	}
	if _, err := Render(c, syntheticArt()); err != nil {
		t.Fatal(err)
	}
}

// Split halves: each half is rendered as a normal card, so the gap applies to the half's
// own cost; long titles with wide costs must not error.
func TestTitleGapSplitHalf(t *testing.T) {
	half := Card{
		Name: "A Half With A Very Long Name Indeed", ManaCost: "{W}{U}{B}{R}{G}{W}{U}{B}",
		TypeLine: "Instant", OracleText: "Draw a card.", Colors: []string{"W", "U", "B", "R", "G"}, Artist: "A",
	}
	right, costLeft := titleRightEdge(t, half)
	if gap := titleCostGap * cardPxW; right > costLeft-gap+1e-6 {
		t.Errorf("half: gap %.1f < %.1f", costLeft-right, gap)
	}
	other := half
	other.Name, other.ManaCost = "Short", "{1}"
	card := Card{Name: half.Name + " // Short", Halves: []Card{half, other}}
	if _, err := New().Render(card, nil, WithSplitArt(syntheticArt(), nil)); err != nil {
		t.Fatalf("split render: %v", err)
	}
}

// A card without a cost keeps its full title width, also with a saga frame and a face
// that has no marker.
func TestTitleWithoutCostKeepsFullWidth(t *testing.T) {
	for _, c := range []Card{
		{Name: "No Cost Land With A Long Name Here", TypeLine: "Land"},
		{Name: "No Cost Transform Front", TypeLine: "Creature", Face: Face{Kind: FaceTransform}},
		{Name: "No Cost Saga", TypeLine: "Enchantment \u2014 Saga"},
		{Name: "Whitespace Cost", ManaCost: "   ", TypeLine: "Land"},
	} {
		t.Run(c.Name, func(t *testing.T) {
			right, _ := titleRightEdge(t, c)
			want := (titleBox.x + titleBox.w) * cardPxW
			if math.Abs(right-want) > 1e-6 {
				t.Errorf("right edge %.2f, want %.2f", right, want)
			}
		})
	}
}

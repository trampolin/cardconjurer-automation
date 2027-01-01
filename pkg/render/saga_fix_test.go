package render

import (
	"testing"
)

func TestSagaShieldTexCachedPerFrame(t *testing.T) {
	a := newAssets()
	frame, err := a.frame("saga/w", cardPxW, cardPxH)
	if err != nil {
		t.Fatal(err)
	}
	t1 := a.sagaShieldTex("saga/w", frame)
	t2 := a.sagaShieldTex("saga/w", frame)
	if t1 != t2 {
		t.Error("texture of the same frame was built twice")
	}
	other, err := a.frame("saga/u", cardPxW, cardPxH)
	if err != nil {
		t.Fatal(err)
	}
	if a.sagaShieldTex("saga/u", other) == t1 {
		t.Error("different frames share a texture")
	}
}

func TestSagaChapterGapKept(t *testing.T) {
	for _, c := range []Card{sagaHistory, sagaBlink, sagaUrza, sagaFableFront, sagaElderDragonWar} {
		t.Run(c.Name, func(t *testing.T) {
			_, plan := solveSaga(t, c)
			for i, h := range plan.heights {
				if min := plan.lays[i].Height + 2*sagaTextGap*plan.size; h < min-1e-6 {
					t.Errorf("block %d height %.1f < text + gaps %.1f", i, h, min)
				}
			}
		})
	}
}

func TestHasPT(t *testing.T) {
	tests := []struct {
		p, tough string
		want     bool
	}{
		{"2", "3", true},
		{"", "", false},
		{"  ", "\t", false},
		{"2", " ", false},
		{"*", "1+*", true},
	}
	for _, tc := range tests {
		if got := hasPT(Card{Power: tc.p, Toughness: tc.tough}); got != tc.want {
			t.Errorf("hasPT(%q, %q) = %v, want %v", tc.p, tc.tough, got, tc.want)
		}
	}
}

func TestSagaFooterNarrowsOnlyWithRealPT(t *testing.T) {
	footer := func(p, tough string) float64 {
		c := sagaHistory
		c.Artist = "Someone With A Very Long Name Indeed"
		c.Power, c.Toughness = p, tough
		texts, err := buildTexts(c, options{}, frameSpec{Frame: "w"}, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range texts {
			if f.style.box.w == artistBox.w || f.style.box == sagaFooterBox(artistBox) {
				return f.style.box.w
			}
		}
		t.Fatal("artist field not found")
		return 0
	}
	if got := footer("  ", " "); got != artistBox.w {
		t.Errorf("whitespace P/T narrowed the footer: %v", got)
	}
	if got := footer("2", "2"); got >= artistBox.w {
		t.Errorf("real P/T did not narrow the footer: %v", got)
	}
}

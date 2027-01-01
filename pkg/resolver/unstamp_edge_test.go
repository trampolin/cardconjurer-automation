package resolver

import (
	"testing"

	"cardconjurer-automation/pkg/scryfall"
)

func TestUnstampEdgeCases(t *testing.T) {
	s46s := scryfall.Card{Set: "pxln", CollectorNumber: "46s", PromoTypes: []string{"datestamped"}}
	s46p := scryfall.Card{Set: "pxln", CollectorNumber: "46p", PromoTypes: []string{"stamped"}}
	f := &fakeFinder{
		printings: map[string]scryfall.Card{"pxln/46s": s46s, "pxln/46p": s46p},
		// 46p has no replacement: only 46s is replaced.
		replacements: map[string]scryfall.Card{"pxln/46s": {Set: "xln", CollectorNumber: "46"}},
	}
	// Identical rows with different case of the set share one search and are both replaced.
	cards := list(t, "Arcane Adaptation (PXLN) 46s\nArcane Adaptation (pxln) 46p\nArcane Adaptation (pxln) 46s\nArcane Adaptation (PXLN) 46s\n")
	out, reps, err := Unstamp(t.Context(), f, nil, cards, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.searches) != 2 {
		t.Fatalf("searches = %v, want one per distinct stamped printing (46s, 46p)", f.searches)
	}
	if len(reps) != 3 {
		t.Fatalf("reps = %+v, want rows 0, 2, 3", reps)
	}
	if out[1] != cards[1] {
		t.Fatal("row without replacement must stay the same card")
	}
	for _, i := range []int{0, 2, 3} {
		if out[i].GetSet() != "xln" || out[i].GetCollectorNumber() != "46" {
			t.Fatalf("out[%d] = %v", i, out[i])
		}
	}
}

func TestUnstampEmptyAndNilStop(t *testing.T) {
	f := &fakeFinder{}
	out, reps, err := Unstamp(t.Context(), f, nil, nil, nil)
	if err != nil || len(out) != 0 || len(reps) != 0 || len(f.lookups) != 0 {
		t.Fatalf("out %v reps %v err %v lookups %v", out, reps, err, f.lookups)
	}
}

func TestUnstampRowsWithoutPrintingNeedNoLookup(t *testing.T) {
	f := &fakeFinder{}
	cards := list(t, "Forest\nSol Ring\n")
	_, reps, err := Unstamp(t.Context(), f, nil, cards, nil)
	if err != nil || len(reps) != 0 || len(f.lookups) != 0 || len(f.searches) != 0 {
		t.Fatalf("reps %v lookups %v searches %v err %v", reps, f.lookups, f.searches, err)
	}
}

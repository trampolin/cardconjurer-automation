package pipeline

import (
	"context"
	"errors"
	"testing"

	"cardconjurer-automation/pkg/render"
	"cardconjurer-automation/pkg/report"
)

func TestSplitThreeFacesFailsWritesNothing(t *testing.T) {
	e := newEnv(t, []tcard{fireIce}, nil)
	sc := splitScryfallCard(fireIce)
	sc.CardFaces = append(sc.CardFaces, sc.CardFaces[0])
	e.src.cards[idKey(fireIce)] = sc
	res := e.run(t, context.Background(), 1)
	r := status(t, res, fireIce.GetFullName(), report.StatusFailed)
	if !errors.Is(r.Err, render.ErrUnsupported) {
		t.Errorf("err = %v, want ErrUnsupported", r.Err)
	}
	assertNoFiles(t, e)
}

func TestSplitOneFaceFails(t *testing.T) {
	e := newEnv(t, []tcard{fireIce}, nil)
	sc := splitScryfallCard(fireIce)
	sc.CardFaces = sc.CardFaces[:1]
	e.src.cards[idKey(fireIce)] = sc
	res := e.run(t, context.Background(), 1)
	status(t, res, fireIce.GetFullName(), report.StatusFailed)
	assertNoFiles(t, e)
}

func TestSplitArtCropFailureFailsRun(t *testing.T) {
	e := newEnv(t, []tcard{fireIce}, nil)
	e.src.cards[idKey(fireIce)] = splitScryfallCard(fireIce)
	e.src.artErr = errors.New("boom")
	res := e.run(t, context.Background(), 1)
	r := status(t, res, fireIce.GetFullName(), report.StatusFailed)
	if r.Err == nil {
		t.Error("want an error")
	}
	assertNoFiles(t, e)
}

func TestSplitFallbackSkipHasNoBack(t *testing.T) {
	row := tcard{front: "Fire", back: "Ice", set: "apc", cn: "128"}
	e := newEnv(t, []tcard{row}, func(c *Config) { c.SkipExisting = true })
	touch(t, e.front(row))
	r, ok := e.p.fallbackSkip(row)
	if !ok || r.Status != report.StatusSkipped || r.HasBack {
		t.Errorf("fallbackSkip = %+v, %v; want skipped without back", r, ok)
	}
}

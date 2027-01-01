package pipeline

import (
	"context"
	"errors"
	"image"
	"image/color"
	"os"
	"strings"
	"testing"

	"cardconjurer-automation/pkg/render"
	"cardconjurer-automation/pkg/report"
	"cardconjurer-automation/pkg/scryfall"
)

func idKey(c tcard) scryfall.Identifier {
	return scryfall.Identifier{Set: c.set, CollectorNumber: c.cn}.Key()
}

var (
	delverBoth = tcard{front: "Delver of Secrets", back: "Insectile Aberration", set: "isd", cn: "51"}
	delverOnly = tcard{front: "Delver of Secrets", set: "isd", cn: "51"}
)

func TestDFCRendersFrontAndBack(t *testing.T) {
	for _, tc := range []struct {
		name   string
		card   tcard
		layout string
	}{
		{"transform with back name", delverBoth, "transform"},
		{"modal_dfc front only row", delverOnly, "modal_dfc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, []tcard{tc.card}, func(c *Config) { c.BottomLine = "bottom" })
			e.src.add(tc.card, tc.layout)
			res := e.run(t, context.Background(), 1)
			r := status(t, res, tc.card.GetFullName(), report.StatusRendered)
			if !r.HasBack || r.BackName != "Insectile Aberration" {
				t.Errorf("HasBack=%v BackName=%q", r.HasBack, r.BackName)
			}
			for _, p := range []string{e.front(tc.card), e.backNamed(tc.card, "Insectile Aberration")} {
				if _, err := os.Stat(p); err != nil {
					t.Errorf("missing output: %v", err)
				}
			}
			if !strings.HasSuffix(e.backNamed(tc.card, "Insectile Aberration"), "proj_insectile_aberration_isd_51.png") {
				t.Errorf("back file name = %s", e.backNamed(tc.card, "Insectile Aberration"))
			}
			if len(e.rf.cards) != 2 || e.rf.cards[0].Name != "Delver of Secrets" || e.rf.cards[1].Name != "Insectile Aberration" {
				t.Fatalf("rendered faces = %+v", e.rf.cards)
			}
			if e.rf.cards[0].BottomLine != "bottom" || e.rf.cards[1].BottomLine != "bottom" {
				t.Error("bottom line not set on both faces")
			}
		})
	}
}

func TestDFCArtPerFace(t *testing.T) {
	red := color.RGBA{255, 0, 0, 255}
	blue := color.RGBA{0, 0, 255, 255}
	green := color.RGBA{0, 255, 0, 255}

	t.Run("art_crop of each face", func(t *testing.T) {
		e := newEnv(t, []tcard{delverOnly}, nil)
		e.src.add(delverOnly, "transform")
		e.run(t, context.Background(), 1)
		if len(e.src.artURLs) != 2 ||
			!strings.Contains(e.src.artURLs[0].ArtCrop, "/front/") || !strings.Contains(e.src.artURLs[1].ArtCrop, "/back/") {
			t.Fatalf("art urls = %+v", e.src.artURLs)
		}
		if e.src.artNames[1] != "Insectile Aberration" {
			t.Errorf("art card name = %q", e.src.artNames[1])
		}
		if pixel(e.rf.arts[0]) != blue || pixel(e.rf.arts[1]) != green {
			t.Errorf("art pixels = %v, %v", pixel(e.rf.arts[0]), pixel(e.rf.arts[1]))
		}
	})
	t.Run("custom artwork by back face name", func(t *testing.T) {
		e := newEnv(t, []tcard{delverOnly}, nil)
		e.src.add(delverOnly, "transform")
		writeArt(t, e.artDir, "Insectile Aberration.png", red)
		e.run(t, context.Background(), 1)
		if e.src.artCalls.Load() != 1 {
			t.Errorf("art_crop calls = %d, want 1 (front only)", e.src.artCalls.Load())
		}
		if pixel(e.rf.arts[0]) != blue || pixel(e.rf.arts[1]) != red {
			t.Errorf("art pixels = %v, %v", pixel(e.rf.arts[0]), pixel(e.rf.arts[1]))
		}
	})
	t.Run("face without art_crop fails the card", func(t *testing.T) {
		e := newEnv(t, []tcard{delverOnly}, nil)
		sc := sfCard(delverOnly, "transform")
		sc.CardFaces[1].ImageURIs = nil
		e.src.cards[idKey(delverOnly)] = sc
		res := e.run(t, context.Background(), 1)
		r := status(t, res, delverOnly.front, report.StatusFailed)
		if !strings.Contains(r.Err.Error(), "Insectile Aberration") {
			t.Errorf("err = %v", r.Err)
		}
		assertNoFiles(t, e)
	})
}

func TestDFCBackRenderFailureWritesNothing(t *testing.T) {
	e := newEnv(t, []tcard{delverOnly}, nil)
	e.src.add(delverOnly, "transform")
	e.p.render = func(c render.Card, art image.Image, opts ...render.Option) (*image.RGBA, error) {
		if c.Name == "Insectile Aberration" {
			return nil, errors.New("back boom")
		}
		return e.rf.Render(c, art, opts...)
	}
	res := e.run(t, context.Background(), 1)
	r := status(t, res, delverOnly.front, report.StatusFailed)
	if !strings.Contains(r.Err.Error(), "back boom") || !strings.Contains(r.Err.Error(), "Insectile Aberration") {
		t.Errorf("err = %v", r.Err)
	}
	assertNoFiles(t, e)
}

func TestDFCUnsupportedFaceFails(t *testing.T) {
	e := newEnv(t, []tcard{delverOnly}, nil)
	sc := sfCard(delverOnly, "transform")
	sc.CardFaces[1].TypeLine = "Battle — Siege"
	e.src.cards[idKey(delverOnly)] = sc
	res := e.run(t, context.Background(), 1)
	r := status(t, res, delverOnly.front, report.StatusFailed)
	if !errors.Is(r.Err, render.ErrUnsupported) {
		t.Errorf("err = %v", r.Err)
	}
	if len(e.rf.cards) != 0 {
		t.Error("nothing may be rendered")
	}
	assertNoFiles(t, e)
}

func TestDFCCSVBackNameMismatchUsesScryfall(t *testing.T) {
	row := tcard{front: "Delver of Secrets", back: "Wrong Name", set: "isd", cn: "51"}
	e := newEnv(t, []tcard{row}, nil)
	e.src.add(row, "transform")
	res := e.run(t, context.Background(), 1)
	r := status(t, res, row.GetFullName(), report.StatusRendered)
	if r.BackName != "Insectile Aberration" {
		t.Errorf("BackName = %q", r.BackName)
	}
	if _, err := os.Stat(e.backNamed(row, "Insectile Aberration")); err != nil {
		t.Errorf("back file under the Scryfall name missing: %v", err)
	}
	if _, err := os.Stat(e.backNamed(row, "Wrong Name")); err == nil {
		t.Error("back file written under the decklist name")
	}
}

// Identical sanitized stems get the _back suffix (non-Latin or equal names).
func TestDFCBackStemCollisionSuffix(t *testing.T) {
	row := tcard{front: "Same", set: "s", cn: "1"}
	e := newEnv(t, []tcard{row}, nil)
	sc := sfCard(row, "transform")
	sc.CardFaces[1].Name = "Same"
	e.src.cards[idKey(row)] = sc
	e.run(t, context.Background(), 1)
	if _, err := os.Stat(e.backNamed(row, "Same")); err != nil || !strings.HasSuffix(e.backNamed(row, "Same"), "_back.png") {
		t.Errorf("back file: %v (%s)", err, e.backNamed(row, "Same"))
	}
}

// An offline or failed lookup must not break skip-existing runs of finished rows.
func TestSkipExistingLookupFailureKeepsCSVBack(t *testing.T) {
	e := newEnv(t, []tcard{delverBoth}, func(c *Config) { c.SkipExisting = true })
	touch(t, e.front(delverBoth))
	touch(t, e.backNamed(delverBoth, "Insectile Aberration"))
	e.src.failed[idKey(delverBoth)] = errors.New("HTTP 500")
	res := e.run(t, context.Background(), 1)
	r := status(t, res, delverBoth.GetFullName(), report.StatusSkipped)
	if !r.HasBack || r.BackName != "Insectile Aberration" {
		t.Errorf("HasBack=%v BackName=%q", r.HasBack, r.BackName)
	}
}

// A transform with an unsupported back (Class, Battle) fails even with --skip-existing
// and an existing front; the existing front is left untouched and no back is written.
func TestSkipExistingUnsupportedBackFails(t *testing.T) {
	for _, tl := range []string{"Enchantment \u2014 Class", "Battle \u2014 Siege"} {
		t.Run(tl, func(t *testing.T) {
			e := newEnv(t, []tcard{delverOnly}, func(c *Config) { c.SkipExisting = true })
			sc := sfCard(delverOnly, "transform")
			sc.CardFaces[1].TypeLine = tl
			e.src.cards[idKey(delverOnly)] = sc
			touch(t, e.front(delverOnly))
			res := e.run(t, context.Background(), 1)
			r := status(t, res, delverOnly.front, report.StatusFailed)
			if !errors.Is(r.Err, render.ErrUnsupported) {
				t.Errorf("err = %v", r.Err)
			}
			if len(e.rf.cards) != 0 {
				t.Error("nothing may be rendered")
			}
			if _, err := os.Stat(e.backNamed(delverOnly, "Insectile Aberration")); err == nil {
				t.Error("back file written")
			}
		})
	}
}

// A stop or cancel during the lookup keeps rows whose files exist (skipped, so they
// stay in the XML and the grid); rows without files stay not_processed.
func TestStopDuringLookupKeepsExistingRows(t *testing.T) {
	for _, mode := range []string{"stop", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			cards := []tcard{elves, angel, delverBoth}
			e := newEnv(t, cards, func(c *Config) { c.SkipExisting = true })
			touch(t, e.front(elves))
			touch(t, e.front(delverBoth))
			touch(t, e.backNamed(delverBoth, "Insectile Aberration"))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			e.src.lookupFn = func(lctx context.Context, _ []scryfall.Identifier) (scryfall.LookupResult, error) {
				if mode == "stop" {
					e.p.Stop()
				} else {
					cancel()
				}
				<-lctx.Done()
				return scryfall.LookupResult{Failed: map[scryfall.Identifier]error{}}, lctx.Err()
			}
			res := e.run(t, ctx, 3)
			status(t, res, elves.front, report.StatusSkipped)
			r := status(t, res, delverBoth.GetFullName(), report.StatusSkipped)
			if !r.HasBack || r.BackName != "Insectile Aberration" {
				t.Errorf("HasBack=%v BackName=%q", r.HasBack, r.BackName)
			}
			status(t, res, angel.front, report.StatusNotProcessed)
		})
	}
}

// A front-only CSV row of a double-faced card cannot know the back name when the
// lookup is cut short, so a stop or cancel during the lookup skips it without a
// back (backlog #71).
func TestStopDuringLookupFrontOnlyDFCRowSkippedWithoutBack(t *testing.T) {
	for _, mode := range []string{"stop", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			e := newEnv(t, []tcard{delverOnly}, func(c *Config) { c.SkipExisting = true })
			touch(t, e.front(delverOnly))
			touch(t, e.backNamed(delverOnly, "Insectile Aberration"))
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			e.src.lookupFn = func(lctx context.Context, ids []scryfall.Identifier) (scryfall.LookupResult, error) {
				if mode == "stop" {
					e.p.Stop()
				} else {
					cancel()
				}
				<-lctx.Done()
				return scryfall.LookupResult{Failed: map[scryfall.Identifier]error{}}, lctx.Err()
			}
			res := e.run(t, ctx, 1)
			r := status(t, res, delverOnly.front, report.StatusSkipped)
			if r.HasBack {
				t.Errorf("HasBack = true (BackName %q), want a skipped front without back", r.BackName)
			}
			if len(e.rf.cards) != 0 {
				t.Error("nothing may be rendered")
			}
		})
	}
}

// Resolved but undispatched rows (stop after the lookup) use the Scryfall data.
func TestStopAfterLookupUsesScryfallData(t *testing.T) {
	const backName = "Insectile Aberration"
	single := tcard{front: "Single", set: "s", cn: "1"}
	dfcFrontOnlyHalf := tcard{front: "Half", set: "s", cn: "2"}
	dfcCSVBack := tcard{front: "Both", back: backName, set: "s", cn: "3"}
	dfcFrontOnlyBoth := tcard{front: "Only", set: "s", cn: "4"}
	noFiles := tcard{front: "None", set: "s", cn: "5"}
	cards := []tcard{single, dfcFrontOnlyHalf, dfcCSVBack, dfcFrontOnlyBoth, noFiles}

	e := newEnv(t, cards, func(c *Config) { c.SkipExisting = true })
	for _, c := range []tcard{single, dfcFrontOnlyHalf, dfcCSVBack, dfcFrontOnlyBoth} {
		touch(t, e.front(c))
	}
	touch(t, e.backNamed(dfcCSVBack, backName))
	touch(t, e.backNamed(dfcFrontOnlyBoth, backName))
	for _, c := range cards {
		layout := "transform"
		if c == single || c == noFiles {
			layout = "normal"
		}
		e.src.add(c, layout)
	}
	e.src.lookupFn = func(_ context.Context, ids []scryfall.Identifier) (scryfall.LookupResult, error) {
		res := scryfall.LookupResult{Cards: map[scryfall.Identifier]scryfall.Card{}, Failed: map[scryfall.Identifier]error{}}
		for _, id := range ids {
			res.Cards[id.Key()] = e.src.cards[id.Key()]
		}
		e.p.Stop()
		return res, nil
	}
	res := e.run(t, context.Background(), len(cards))
	status(t, res, single.front, report.StatusSkipped)
	if r := res[single.GetFullName()]; r.HasBack {
		t.Error("single-faced card must have no back")
	}
	status(t, res, dfcFrontOnlyHalf.front, report.StatusNotProcessed)
	for _, c := range []tcard{dfcCSVBack, dfcFrontOnlyBoth} {
		r := status(t, res, c.GetFullName(), report.StatusSkipped)
		if !r.HasBack || r.BackName != backName {
			t.Errorf("%s: HasBack=%v BackName=%q", c.front, r.HasBack, r.BackName)
		}
	}
	status(t, res, noFiles.front, report.StatusNotProcessed)
	if len(e.rf.cards) != 0 {
		t.Error("nothing may be rendered after the stop")
	}
}

// A hard cancel right after the lookup decides with Scryfall data too, and a DFC
// whose back exists but whose front is missing is never skipped.
func TestCancelAfterLookupUsesScryfallData(t *testing.T) {
	const backName = "Insectile Aberration"
	single := tcard{front: "Single", set: "s", cn: "1"}
	both := tcard{front: "Both", set: "s", cn: "2"}
	backOnly := tcard{front: "BackOnly", set: "s", cn: "3"}
	cards := []tcard{single, both, backOnly}

	e := newEnv(t, cards, func(c *Config) { c.SkipExisting = true })
	touch(t, e.front(single))
	touch(t, e.front(both))
	touch(t, e.backNamed(both, backName))
	touch(t, e.backNamed(backOnly, backName)) // no front file
	for _, c := range cards {
		layout := "transform"
		if c == single {
			layout = "normal"
		}
		e.src.add(c, layout)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.src.lookupFn = func(_ context.Context, ids []scryfall.Identifier) (scryfall.LookupResult, error) {
		res := scryfall.LookupResult{Cards: map[scryfall.Identifier]scryfall.Card{}, Failed: map[scryfall.Identifier]error{}}
		for _, id := range ids {
			res.Cards[id.Key()] = e.src.cards[id.Key()]
		}
		cancel()
		return res, nil
	}
	res := e.run(t, ctx, len(cards))
	status(t, res, single.front, report.StatusSkipped)
	r := status(t, res, both.GetFullName(), report.StatusSkipped)
	if !r.HasBack || r.BackName != backName {
		t.Errorf("HasBack=%v BackName=%q", r.HasBack, r.BackName)
	}
	status(t, res, backOnly.front, report.StatusNotProcessed)
	if len(e.rf.cards) != 0 {
		t.Error("nothing may be rendered after the cancel")
	}
}

// A printing Scryfall does not know is failed even when a front file exists.
func TestNotFoundFailsDespiteExistingFront(t *testing.T) {
	e := newEnv(t, []tcard{elves}, func(c *Config) { c.SkipExisting = true })
	touch(t, e.front(elves)) // the fake source knows no card: NotFound
	res := e.run(t, context.Background(), 1)
	r := status(t, res, elves.front, report.StatusFailed)
	if !errors.Is(r.Err, scryfall.ErrNotFound) {
		t.Errorf("err = %v", r.Err)
	}
}

func assertNoFiles(t *testing.T, e *env) {
	t.Helper()
	entries, err := os.ReadDir(e.outDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("output folder must stay empty, has %v", entries)
	}
}

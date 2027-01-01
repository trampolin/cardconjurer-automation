package pipeline

import (
	"context"
	"errors"
	"image"
	"image/color"
	"os"
	"testing"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/render"
	"cardconjurer-automation/pkg/report"
	"cardconjurer-automation/pkg/scryfall"
)

var fireIce = tcard{front: "Fire", back: "Ice", set: "apc", cn: "128"}

func splitScryfallCard(c tcard) scryfall.Card {
	return scryfall.Card{
		ID: "id-split", Name: "Fire // Ice", Layout: "split", Set: c.set, CollectorNumber: c.cn,
		Colors: []string{"R", "U"}, Artist: "Franz Vohwinkel",
		ImageURIs: &scryfall.ImageURIs{ArtCrop: "https://cards.scryfall.io/art_crop/front/x.jpg"},
		CardFaces: []scryfall.CardFace{
			{Name: "Fire", ManaCost: "{1}{R}", TypeLine: "Instant", OracleText: "Fire deals 2 damage."},
			{Name: "Ice", ManaCost: "{1}{U}", TypeLine: "Instant", OracleText: "Tap target permanent.", Artist: "Other"},
		},
	}
}

// wideArt is 4x2: left half red, right half green.
func wideArt() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 4, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 4; x++ {
			c := color.RGBA{255, 0, 0, 255}
			if x >= 2 {
				c = color.RGBA{0, 255, 0, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// firstPixel is the top-left pixel of img (img may be a sub-image).
func firstPixel(img image.Image) color.RGBA {
	b := img.Bounds()
	return color.RGBAModel.Convert(img.At(b.Min.X, b.Min.Y)).(color.RGBA)
}

func TestSplitRendersOneImage(t *testing.T) {
	e := newEnv(t, []tcard{fireIce}, func(c *Config) { c.BottomLine = "bottom" })
	e.src.cards[idKey(fireIce)] = splitScryfallCard(fireIce)
	res := e.run(t, context.Background(), 1)
	r := status(t, res, fireIce.GetFullName(), report.StatusRendered)
	if r.HasBack || r.BackName != "" {
		t.Errorf("HasBack=%v BackName=%q, want no back", r.HasBack, r.BackName)
	}
	if len(e.rf.cards) != 1 {
		t.Fatalf("rendered %d cards, want 1", len(e.rf.cards))
	}
	c := e.rf.cards[0]
	if len(c.Halves) != 2 || c.Halves[0].Name != "Fire" || c.Halves[1].Name != "Ice" || c.BottomLine != "bottom" {
		t.Errorf("rendered card = %+v", c)
	}
	if _, err := os.Stat(e.front(fireIce)); err != nil {
		t.Errorf("missing output: %v", err)
	}
	entries, err := os.ReadDir(e.outDir)
	if err != nil || len(entries) != 1 {
		t.Errorf("output dir has %d entries (%v), want 1", len(entries), err)
	}
	if e.rf.optCounts[0] != 1 { // WithSplitArt
		t.Errorf("option count = %d, want 1", e.rf.optCounts[0])
	}
}

func TestSplitRowWithOnlyOneHalfName(t *testing.T) {
	row := tcard{front: "Fire", set: "apc", cn: "128"}
	e := newEnv(t, []tcard{row}, nil)
	e.src.cards[idKey(row)] = splitScryfallCard(row)
	res := e.run(t, context.Background(), 1)
	r := status(t, res, "Fire", report.StatusRendered)
	if r.HasBack {
		t.Error("HasBack")
	}
}

func TestSplitSkipExisting(t *testing.T) {
	e := newEnv(t, []tcard{fireIce}, func(c *Config) { c.SkipExisting = true })
	e.src.cards[idKey(fireIce)] = splitScryfallCard(fireIce)
	touch(t, e.front(fireIce))
	res := e.run(t, context.Background(), 1)
	r := status(t, res, fireIce.GetFullName(), report.StatusSkipped)
	if r.HasBack {
		t.Error("HasBack")
	}
	if len(e.rf.cards) != 0 {
		t.Error("nothing may be rendered")
	}
}

func TestSplitUnsupportedFails(t *testing.T) {
	e := newEnv(t, []tcard{fireIce}, nil)
	sc := splitScryfallCard(fireIce)
	sc.Keywords = []string{"Aftermath"}
	e.src.cards[idKey(fireIce)] = sc
	res := e.run(t, context.Background(), 1)
	r := status(t, res, fireIce.GetFullName(), report.StatusFailed)
	if !errors.Is(r.Err, render.ErrUnsupported) {
		t.Errorf("err = %v", r.Err)
	}
	assertNoFiles(t, e)
}

func TestLoadSplitArt(t *testing.T) {
	red := color.RGBA{255, 0, 0, 255}
	green := color.RGBA{0, 255, 0, 255}
	custom := color.RGBA{1, 2, 3, 255}
	halves := []render.Card{{Name: "Fire"}, {Name: "Ice"}}
	j := job{card: fireIce, data: splitScryfallCard(fireIce)}
	logger := zap.NewNop().Sugar()

	t.Run("art_crop cut into halves", func(t *testing.T) {
		e := newEnv(t, []tcard{fireIce}, nil)
		e.src.art = wideArt()
		arts, err := e.p.loadSplitArt(context.Background(), logger, j, halves)
		if err != nil {
			t.Fatal(err)
		}
		if firstPixel(arts[0]) != red || firstPixel(arts[1]) != green {
			t.Errorf("halves = %v, %v", firstPixel(arts[0]), firstPixel(arts[1]))
		}
		if e.src.artCalls.Load() != 1 {
			t.Errorf("art_crop calls = %d, want 1", e.src.artCalls.Load())
		}
		if e.src.artURLs[0] == nil || e.src.artNames[0] != "Fire // Ice" {
			t.Errorf("art_crop asked for %q %+v, want the card's top-level art", e.src.artNames[0], e.src.artURLs[0])
		}
	})
	t.Run("custom art of one half", func(t *testing.T) {
		e := newEnv(t, []tcard{fireIce}, nil)
		e.src.art = wideArt()
		writeArt(t, e.artDir, "Ice.png", custom)
		arts, err := e.p.loadSplitArt(context.Background(), logger, j, halves)
		if err != nil {
			t.Fatal(err)
		}
		if firstPixel(arts[0]) != red || firstPixel(arts[1]) != custom {
			t.Errorf("halves = %v, %v", firstPixel(arts[0]), firstPixel(arts[1]))
		}
	})
	t.Run("custom art of both halves needs no download", func(t *testing.T) {
		e := newEnv(t, []tcard{fireIce}, nil)
		writeArt(t, e.artDir, "Fire.png", custom)
		writeArt(t, e.artDir, "Ice.png", custom)
		if _, err := e.p.loadSplitArt(context.Background(), logger, j, halves); err != nil {
			t.Fatal(err)
		}
		if e.src.artCalls.Load() != 0 {
			t.Errorf("art_crop calls = %d, want 0", e.src.artCalls.Load())
		}
	})
	t.Run("art_crop failure", func(t *testing.T) {
		e := newEnv(t, []tcard{fireIce}, nil)
		e.src.artErr = os.ErrNotExist
		if _, err := e.p.loadSplitArt(context.Background(), logger, j, halves); err == nil {
			t.Error("want an error")
		}
	})
}

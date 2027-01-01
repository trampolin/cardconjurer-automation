package pipeline

import (
	"context"
	"image"
	"image/color"
	"testing"

	"cardconjurer-automation/pkg/report"
	"cardconjurer-automation/pkg/scryfall"
)

const (
	sagaTypeLine   = "Enchantment Creature — Saga Knight"
	sagaArtW       = 100
	sagaArtH       = 200
	sagaArtTrimTop = 28  // int(200 * 0.14)
	sagaArtBottom  = 175 // int(200 * 0.875)
)

var creatureSaga = tcard{front: "Knights of Round", set: "fin", cn: "36"}

func tallArt() image.Image { return image.NewRGBA(image.Rect(0, 0, sagaArtW, sagaArtH)) }

func sagaScryfallCard(c tcard, typeLine, border string) scryfall.Card {
	return scryfall.Card{
		ID: "id-saga", Name: c.front, Layout: "saga", Set: c.set, CollectorNumber: c.cn,
		TypeLine: typeLine, Colors: []string{"W"}, Artist: "A", BorderColor: border,
		ImageURIs: &scryfall.ImageURIs{ArtCrop: "https://cards.scryfall.io/art_crop/front/x.jpg"},
	}
}

func TestCreatureSagaArtTrim(t *testing.T) {
	full := image.Rect(0, 0, sagaArtW, sagaArtH)
	trimmed := image.Rect(0, sagaArtTrimTop, sagaArtW, sagaArtBottom)
	bottomOnly := image.Rect(0, 0, sagaArtW, sagaArtBottom)
	tests := []struct {
		name     string
		typeLine string
		border   string
		custom   bool
		want     image.Rectangle
	}{
		{"creature saga black border", sagaTypeLine, "black", false, trimmed},
		{"creature saga borderless keeps top", sagaTypeLine, "borderless", false, bottomOnly},
		{"creature saga unknown border is trimmed like black", sagaTypeLine, "", false, trimmed},
		{"non-creature saga", "Enchantment — Saga", "black", false, full},
		{"creature saga with custom artwork", sagaTypeLine, "black", true, image.Rect(0, 0, 2, 2)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, []tcard{creatureSaga}, nil)
			e.src.art = tallArt()
			e.src.cards[idKey(creatureSaga)] = sagaScryfallCard(creatureSaga, tc.typeLine, tc.border)
			if tc.custom {
				writeArt(t, e.artDir, "Knights of Round.png", color.RGBA{1, 2, 3, 255})
			}
			res := e.run(t, context.Background(), 1)
			status(t, res, creatureSaga.GetFullName(), report.StatusRendered)
			if len(e.rf.arts) != 1 {
				t.Fatalf("rendered %d cards", len(e.rf.arts))
			}
			if got := e.rf.arts[0].Bounds(); got.Dx() != tc.want.Dx() || got.Dy() != tc.want.Dy() {
				t.Errorf("art size %v, want %v", got, tc.want)
			}
			if !tc.custom {
				if got := e.rf.arts[0].Bounds(); got != tc.want {
					t.Errorf("art bounds %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func TestCreatureSagaSkipExistingNoRenderNoTrim(t *testing.T) {
	e := newEnv(t, []tcard{creatureSaga}, func(c *Config) { c.SkipExisting = true })
	e.src.art = tallArt()
	e.src.cards[idKey(creatureSaga)] = sagaScryfallCard(creatureSaga, sagaTypeLine, "black")
	touch(t, e.front(creatureSaga))
	res := e.run(t, context.Background(), 1)
	status(t, res, creatureSaga.GetFullName(), report.StatusSkipped)
	if len(e.rf.cards) != 0 || e.src.artCalls.Load() != 0 {
		t.Errorf("renders=%d artCalls=%d, want none", len(e.rf.cards), e.src.artCalls.Load())
	}
}

func TestCreatureSagaModalDFCTrimsOnlySagaFace(t *testing.T) {
	c := tcard{front: "Clive", back: "Ifrit", set: "fin", cn: "134"}
	e := newEnv(t, []tcard{c}, nil)
	e.src.artFn = func(context.Context) (image.Image, string, error) { return tallArt(), "/cache/x.jpg", nil }
	sc := sfCard(c, "modal_dfc")
	sc.BorderColor = "borderless"
	sc.CardFaces[0].TypeLine = sagaTypeLine // saga on the FRONT this time
	e.src.cards[idKey(c)] = sc
	res := e.run(t, context.Background(), 1)
	status(t, res, c.GetFullName(), report.StatusRendered)
	if len(e.rf.arts) != 2 {
		t.Fatalf("rendered %d faces, want 2", len(e.rf.arts))
	}
	for i, card := range e.rf.cards {
		want := image.Rect(0, 0, sagaArtW, sagaArtH)
		if !card.Face.Back {
			want = image.Rect(0, 0, sagaArtW, sagaArtBottom) // borderless: bottom only
		}
		if got := e.rf.arts[i].Bounds(); got != want {
			t.Errorf("face %q (back=%v): art %v, want %v", card.Name, card.Face.Back, got, want)
		}
	}
}

func TestCreatureSagaTransformTrimsOnlySagaFace(t *testing.T) {
	c := tcard{front: "Clive", back: "Ifrit", set: "fin", cn: "133"}
	e := newEnv(t, []tcard{c}, nil)
	e.src.art = tallArt()
	e.src.artFn = func(context.Context) (image.Image, string, error) { return tallArt(), "/cache/x.jpg", nil }
	sc := sfCard(c, "transform")
	sc.Name = "Clive // Ifrit"
	sc.BorderColor = "black"
	sc.CardFaces[1].Name = "Ifrit"
	sc.CardFaces[1].TypeLine = sagaTypeLine
	e.src.cards[idKey(c)] = sc
	res := e.run(t, context.Background(), 1)
	status(t, res, c.GetFullName(), report.StatusRendered)
	if len(e.rf.arts) != 2 {
		t.Fatalf("rendered %d faces, want 2", len(e.rf.arts))
	}
	for i, card := range e.rf.cards {
		got := e.rf.arts[i].Bounds()
		want := image.Rect(0, 0, sagaArtW, sagaArtH)
		if card.Face.Back {
			want = image.Rect(0, sagaArtTrimTop, sagaArtW, sagaArtBottom)
		}
		if got != want {
			t.Errorf("face %q (back=%v): art %v, want %v", card.Name, card.Face.Back, got, want)
		}
	}
}

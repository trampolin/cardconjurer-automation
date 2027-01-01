package runner

import (
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/pipeline"
	"cardconjurer-automation/pkg/render"
	"cardconjurer-automation/pkg/report"
	"cardconjurer-automation/pkg/scryfall"
)

type tcard struct{ front, set, cn string }

func (c tcard) GetFullName() string        { return c.front }
func (c tcard) GetCount() int              { return 1 }
func (c tcard) GetNameFront() string       { return c.front }
func (c tcard) GetNameBack() string        { return "" }
func (c tcard) GetSet() string             { return c.set }
func (c tcard) GetCollectorNumber() string { return c.cn }

// fakeSource knows every card except those in missing.
type fakeSource struct{ missing map[string]bool }

func (f fakeSource) Lookup(_ context.Context, ids []scryfall.Identifier) (scryfall.LookupResult, error) {
	res := scryfall.LookupResult{Cards: map[scryfall.Identifier]scryfall.Card{}, Failed: map[scryfall.Identifier]error{}}
	for _, id := range ids {
		k := id.Key()
		if f.missing[k.CollectorNumber] {
			res.NotFound = append(res.NotFound, k)
			continue
		}
		res.Cards[k] = scryfall.Card{
			ID: "id" + k.CollectorNumber, Name: "n" + k.CollectorNumber, Layout: "normal",
			Set: k.Set, CollectorNumber: k.CollectorNumber, TypeLine: "Creature", Artist: "A",
		}
	}
	return res, nil
}

func (fakeSource) Printings(context.Context, string) ([]scryfall.Card, error) { return nil, nil }

func (fakeSource) OldestPrinting(context.Context, string) (scryfall.Card, error) {
	return scryfall.Card{}, scryfall.ErrNotFound
}

func (fakeSource) UnstampedPrinting(_ context.Context, c scryfall.Card) (scryfall.Card, bool, error) {
	return c, false, nil
}

func (fakeSource) ArtCrop(context.Context, scryfall.Card) (image.Image, string, error) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.White)
	return img, "art", nil
}

func fakeRender(hook func()) pipeline.RenderFunc {
	return func(render.Card, image.Image, ...render.Option) (*image.RGBA, error) {
		if hook != nil {
			hook()
		}
		return image.NewRGBA(image.Rect(0, 0, 4, 4)), nil
	}
}

func cards(names ...string) []common.CardInfo {
	var out []common.CardInfo
	for i, n := range names {
		out = append(out, tcard{front: n, set: "7ed", cn: string(rune('1' + i))})
	}
	return out
}

func newRunner(t *testing.T, list []common.CardInfo, src fakeSource, rf pipeline.RenderFunc, onResult func(report.Result)) (*Runner, string) {
	t.Helper()
	dir := t.TempDir()
	out := filepath.Join(dir, "cards")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	r, err := New(Config{
		Pipeline: pipeline.Config{
			Workers: 1, ArtworkFolder: filepath.Join(dir, "art"), OutputFolder: out,
			ProjectName: "deck", Scryfall: src, Render: rf,
		},
		ProjectPath: dir,
		OnResult:    onResult,
	}, zap.NewNop().Sugar(), list)
	if err != nil {
		t.Fatal(err)
	}
	return r, dir
}

func TestRunCallbackAndXML(t *testing.T) {
	list := cards("A", "B", "C")
	var got []string
	r, dir := newRunner(t, list, fakeSource{}, fakeRender(nil), func(res report.Result) {
		got = append(got, res.Card.GetNameFront())
	})
	out := r.Run(context.Background())

	if len(got) != 3 || got[0] != "A" || got[1] != "B" || got[2] != "C" {
		t.Errorf("callback order = %v, want [A B C]", got)
	}
	if len(out.Results) != 3 || out.Summary.Rendered != 3 {
		t.Errorf("results = %d, rendered = %d, want 3 and 3", len(out.Results), out.Summary.Rendered)
	}
	if !out.XMLWritten || out.XMLErr != nil {
		t.Fatalf("XMLWritten = %v, XMLErr = %v", out.XMLWritten, out.XMLErr)
	}
	if want := filepath.Join(dir, "deck.xml"); out.XMLPath != want {
		t.Errorf("XMLPath = %q, want %q", out.XMLPath, want)
	}
	if _, err := os.Stat(out.XMLPath); err != nil {
		t.Errorf("XML file: %v", err)
	}
}

func TestRunNoAvailableCardNoXML(t *testing.T) {
	list := cards("A", "B")
	r, _ := newRunner(t, list, fakeSource{missing: map[string]bool{"1": true, "2": true}}, fakeRender(nil), nil)
	out := r.Run(context.Background())

	if out.XMLWritten || out.XMLErr != nil {
		t.Errorf("XMLWritten = %v, XMLErr = %v, want false and nil", out.XMLWritten, out.XMLErr)
	}
	if len(out.Summary.Failed) != 2 {
		t.Errorf("failed = %d, want 2", len(out.Summary.Failed))
	}
	if _, err := os.Stat(out.XMLPath); !os.IsNotExist(err) {
		t.Errorf("XML file exists or other error: %v", err)
	}
}

func TestRunStop(t *testing.T) {
	list := cards("A", "B", "C")
	var r *Runner
	r, _ = newRunner(t, list, fakeSource{}, fakeRender(func() { r.Stop() }), nil)
	out := r.Run(context.Background())

	if len(out.Results) != 3 {
		t.Fatalf("results = %d, want 3", len(out.Results))
	}
	if out.Summary.Rendered != 1 || len(out.Summary.NotProcessed) != 2 {
		t.Errorf("rendered = %d, not processed = %d, want 1 and 2", out.Summary.Rendered, len(out.Summary.NotProcessed))
	}
	if !out.XMLWritten {
		t.Error("XML must still be written for the available card")
	}
}

func TestRunHardCancel(t *testing.T) {
	list := cards("A", "B")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cancel()
	r, _ := newRunner(t, list, fakeSource{}, fakeRender(nil), nil)
	out := r.Run(ctx)
	if len(out.Results) != 2 || len(out.Summary.NotProcessed) != 2 {
		t.Errorf("results = %d, not processed = %d, want 2 and 2", len(out.Results), len(out.Summary.NotProcessed))
	}
	if out.XMLWritten {
		t.Error("no XML expected when nothing is available")
	}
}

func TestFilterCards(t *testing.T) {
	list := cards("A", "B", "C")
	tests := []struct {
		name, filter string
		want         []string
	}{
		{"empty keeps all", "", []string{"A", "B", "C"}},
		{"whitespace keeps all", " \t ", []string{"A", "B", "C"}},
		{"trimmed names", " A , C ", []string{"A", "C"}},
		{"exact match", "a", nil},
		{"unknown", "Z", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := FilterCards(list, tc.filter)
			if len(got) != len(tc.want) {
				t.Fatalf("got %d cards, want %d", len(got), len(tc.want))
			}
			for i, c := range got {
				if c.GetNameFront() != tc.want[i] {
					t.Errorf("card %d = %q, want %q", i, c.GetNameFront(), tc.want[i])
				}
			}
		})
	}
}

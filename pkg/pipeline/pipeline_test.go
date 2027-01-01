package pipeline

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/render"
	"cardconjurer-automation/pkg/report"
	"cardconjurer-automation/pkg/scryfall"
)

type tcard struct{ front, back, set, cn string }

func (c tcard) GetFullName() string {
	if c.back == "" {
		return c.front
	}
	return c.front + " // " + c.back
}
func (c tcard) GetCount() int              { return 1 }
func (c tcard) GetNameFront() string       { return c.front }
func (c tcard) GetNameBack() string        { return c.back }
func (c tcard) GetSet() string             { return c.set }
func (c tcard) GetCollectorNumber() string { return c.cn }

func sfCard(c tcard, layout string) scryfall.Card {
	sc := scryfall.Card{
		ID: "id-" + c.set + c.cn, Name: c.front, Layout: layout, Set: c.set, CollectorNumber: c.cn,
		TypeLine: "Creature — Elf", Colors: []string{"G"}, Artist: "Someone",
	}
	if layout == "transform" || layout == "modal_dfc" {
		// Scryfall's back face name is always "Insectile Aberration" here, whatever
		// the decklist row says.
		sc.Name = c.front + " // Insectile Aberration"
		sc.TypeLine, sc.Colors = "", nil
		sc.CardFaces = []scryfall.CardFace{
			{Name: c.front, TypeLine: "Creature — Human Wizard", Colors: []string{"U"}, Artist: "A",
				ImageURIs: &scryfall.ImageURIs{ArtCrop: "https://cards.scryfall.io/art_crop/front/x.jpg"}},
			{Name: "Insectile Aberration", TypeLine: "Creature — Human Insect", Colors: []string{"U"}, Artist: "A",
				ImageURIs: &scryfall.ImageURIs{ArtCrop: "https://cards.scryfall.io/art_crop/back/x.jpg"}},
		}
	}
	return sc
}

// fakeSource implements scryfall.Source.
type fakeSource struct {
	mu      sync.Mutex
	lookups [][]scryfall.Identifier
	cards   map[scryfall.Identifier]scryfall.Card
	failed  map[scryfall.Identifier]error

	lookupFn func(ctx context.Context, ids []scryfall.Identifier) (scryfall.LookupResult, error)

	artCalls atomic.Int32
	artURLs  []*scryfall.ImageURIs
	artNames []string
	art      image.Image
	artErr   error
	artFn    func(ctx context.Context) (image.Image, string, error)
}

func newFakeSource() *fakeSource {
	return &fakeSource{
		cards:  map[scryfall.Identifier]scryfall.Card{},
		failed: map[scryfall.Identifier]error{},
		art:    solid(color.RGBA{0, 0, 255, 255}),
	}
}

func (f *fakeSource) add(c tcard, layout string) {
	f.cards[scryfall.Identifier{Set: c.set, CollectorNumber: c.cn}.Key()] = sfCard(c, layout)
}

func (f *fakeSource) Lookup(ctx context.Context, ids []scryfall.Identifier) (scryfall.LookupResult, error) {
	f.mu.Lock()
	f.lookups = append(f.lookups, append([]scryfall.Identifier(nil), ids...))
	f.mu.Unlock()
	if f.lookupFn != nil {
		return f.lookupFn(ctx, ids)
	}
	res := scryfall.LookupResult{Cards: map[scryfall.Identifier]scryfall.Card{}, Failed: map[scryfall.Identifier]error{}}
	for _, id := range ids {
		k := id.Key()
		switch {
		case f.failed[k] != nil:
			res.Failed[k] = f.failed[k]
		default:
			if c, ok := f.cards[k]; ok {
				res.Cards[k] = c
			} else {
				res.NotFound = append(res.NotFound, k)
			}
		}
	}
	return res, nil
}

func (f *fakeSource) Printings(context.Context, string) ([]scryfall.Card, error) { return nil, nil }

func (f *fakeSource) OldestPrinting(context.Context, string) (scryfall.Card, error) {
	return scryfall.Card{}, scryfall.ErrNotFound
}

func (f *fakeSource) UnstampedPrinting(_ context.Context, c scryfall.Card) (scryfall.Card, bool, error) {
	return c, false, nil
}

func (f *fakeSource) ArtCrop(ctx context.Context, card scryfall.Card) (image.Image, string, error) {
	f.artCalls.Add(1)
	f.mu.Lock()
	f.artURLs = append(f.artURLs, card.ImageURIs)
	f.artNames = append(f.artNames, card.Name)
	f.mu.Unlock()
	if f.artFn != nil {
		return f.artFn(ctx)
	}
	if f.artErr != nil {
		return nil, "", f.artErr
	}
	if card.ImageURIs != nil && strings.Contains(card.ImageURIs.ArtCrop, "/back/") {
		return solid(color.RGBA{0, 255, 0, 255}), "/cache/back.jpg", nil
	}
	return f.art, "/cache/art.jpg", nil
}

func solid(c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// fakeRender records what it was called with.
type fakeRender struct {
	mu        sync.Mutex
	cards     []render.Card
	arts      []image.Image
	optCounts []int
	err       error
	hook      func()
}

func (f *fakeRender) Render(c render.Card, art image.Image, opts ...render.Option) (*image.RGBA, error) {
	f.mu.Lock()
	f.cards = append(f.cards, c)
	f.arts = append(f.arts, art)
	f.optCounts = append(f.optCounts, len(opts))
	f.mu.Unlock()
	if f.hook != nil {
		f.hook()
	}
	if f.err != nil {
		return nil, f.err
	}
	return image.NewRGBA(image.Rect(0, 0, 4, 4)), nil
}

type env struct {
	p       *Pipeline
	src     *fakeSource
	rf      *fakeRender
	artDir  string
	outDir  string
	project string
}

func newEnv(t *testing.T, cards []tcard, mod func(*Config)) *env {
	t.Helper()
	e := &env{src: newFakeSource(), rf: &fakeRender{}, artDir: t.TempDir(), outDir: t.TempDir(), project: "proj"}
	cfg := Config{
		Workers: 2, ArtworkFolder: e.artDir, OutputFolder: e.outDir, ProjectName: e.project,
		Scryfall: e.src, Render: e.rf.Render,
	}
	if mod != nil {
		mod(&cfg)
	}
	infos := make([]common.CardInfo, len(cards))
	for i, c := range cards {
		infos[i] = c
	}
	p, err := New(cfg, zap.NewNop().Sugar(), infos)
	if err != nil {
		t.Fatal(err)
	}
	e.p = p
	return e
}

func (e *env) front(c tcard) string {
	return filepath.Join(e.outDir, common.CardFileName(e.project, c))
}

// backNamed is the back file of c for the Scryfall back face name.
func (e *env) backNamed(c tcard, name string) string {
	return filepath.Join(e.outDir, common.CardFileNameBackFace(e.project, c, name))
}

func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// run runs the pipeline and returns the results keyed by full name; it fails
// unless there is exactly one result per card.
func (e *env) run(t *testing.T, ctx context.Context, n int) map[string]Result {
	t.Helper()
	e.p.Run(ctx)
	got := map[string]Result{}
	count := 0
	for r := range e.p.GetOutputChan() {
		count++
		name := r.Card.GetFullName()
		if _, dup := got[name]; dup {
			t.Errorf("duplicate result for %q", name)
		}
		got[name] = r
	}
	if count != n {
		t.Fatalf("got %d results, want %d", count, n)
	}
	return got
}

func writeArt(t *testing.T, dir, name string, c color.RGBA) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, solid(c)); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func pixel(img image.Image) color.RGBA {
	return color.RGBAModel.Convert(img.At(0, 0)).(color.RGBA)
}

func status(t *testing.T, res map[string]Result, name string, want report.Status) Result {
	t.Helper()
	r, ok := res[name]
	if !ok {
		t.Fatalf("no result for %q", name)
	}
	if r.Status != want {
		t.Fatalf("%q: status %s (err %v), want %s", name, r.Status, r.Err, want)
	}
	return r
}

var (
	elves  = tcard{front: "Llanowar Elves", set: "7ed", cn: "253"}
	angel  = tcard{front: "Serra Angel", set: "7ed", cn: "35"}
	forest = tcard{front: "Forest", set: "7ed", cn: "328"}
)

func TestRunRendersAndDeduplicatesLookup(t *testing.T) {
	// Two rows with the same printing (different spelling) are looked up once.
	elves2 := tcard{front: "Llanowar Elves Two", set: " 7ED ", cn: "253"}
	cards := []tcard{elves, angel, elves2}
	e := newEnv(t, cards, nil)
	for _, c := range cards {
		e.src.add(c, "normal")
	}
	e.src.cards[scryfall.Identifier{Set: "7ed", CollectorNumber: "253"}] = sfCard(elves, "normal")

	res := e.run(t, context.Background(), 3)
	for _, c := range cards {
		status(t, res, c.GetFullName(), report.StatusRendered)
		if _, err := os.Stat(e.front(c)); err != nil {
			t.Errorf("missing output: %v", err)
		}
	}
	if len(e.src.lookups) != 1 {
		t.Fatalf("lookup calls = %d, want 1", len(e.src.lookups))
	}
	if got := len(e.src.lookups[0]); got != 2 {
		t.Errorf("identifiers = %d (%v), want 2 after dedup", got, e.src.lookups[0])
	}
	if e.rf.cards[0].Name == "" || e.rf.cards[0].TypeLine == "" {
		t.Errorf("render card not mapped: %+v", e.rf.cards[0])
	}
}

func TestSkipExisting(t *testing.T) {
	delver := tcard{front: "Delver of Secrets", back: "Insectile Aberration", set: "isd", cn: "51"}
	delverFrontOnly := tcard{front: "Delver of Secrets", set: "isd", cn: "51"}
	tests := []struct {
		name        string
		skip        bool
		card        tcard
		layout      string
		frontExists bool
		backExists  bool
		want        report.Status
		wantBack    bool
		wantLookups int
		wantRenders int
		wantErr     error
	}{
		{name: "no back, front exists", skip: true, card: elves, layout: "normal", frontExists: true, want: report.StatusSkipped, wantLookups: 1},
		{name: "no back, front missing", skip: true, card: elves, layout: "normal", want: report.StatusRendered, wantLookups: 1, wantRenders: 1},
		{name: "skip disabled", card: elves, layout: "normal", frontExists: true, want: report.StatusRendered, wantLookups: 1, wantRenders: 1},
		{name: "both exist", skip: true, card: delver, layout: "transform", frontExists: true, backExists: true, want: report.StatusSkipped, wantBack: true, wantLookups: 1},
		{name: "both exist, row names only the front", skip: true, card: delverFrontOnly, layout: "transform", frontExists: true, backExists: true, want: report.StatusSkipped, wantBack: true, wantLookups: 1},
		{name: "front only, no printed back", skip: true, card: delver, layout: "adventure", frontExists: true, want: report.StatusSkipped, wantLookups: 1},
		{name: "front only, double faced: renders both", skip: true, card: delver, layout: "transform", frontExists: true, want: report.StatusRendered, wantBack: true, wantLookups: 1, wantRenders: 2},
		{name: "back only, double faced: renders both", skip: true, card: delver, layout: "transform", backExists: true, want: report.StatusRendered, wantBack: true, wantLookups: 1, wantRenders: 2},
		{name: "nothing exists, double faced", skip: true, card: delver, layout: "transform", want: report.StatusRendered, wantBack: true, wantLookups: 1, wantRenders: 2},
		{name: "unsupported layout, nothing exists", skip: true, card: delver, layout: "flip", want: report.StatusFailed, wantLookups: 1, wantErr: render.ErrUnsupported},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, []tcard{tc.card}, func(c *Config) { c.SkipExisting = tc.skip })
			e.src.add(tc.card, tc.layout)
			writeArt(t, e.artDir, tc.card.front+".png", color.RGBA{255, 0, 0, 255})
			if tc.frontExists {
				touch(t, e.front(tc.card))
			}
			if tc.backExists {
				touch(t, e.backNamed(tc.card, "Insectile Aberration"))
			}
			res := e.run(t, context.Background(), 1)
			r := status(t, res, tc.card.GetFullName(), tc.want)
			if r.HasBack != tc.wantBack {
				t.Errorf("HasBack = %v, want %v", r.HasBack, tc.wantBack)
			}
			if tc.wantBack && r.BackName != "Insectile Aberration" {
				t.Errorf("BackName = %q", r.BackName)
			}
			if len(e.src.lookups) != tc.wantLookups {
				t.Errorf("lookups = %d, want %d", len(e.src.lookups), tc.wantLookups)
			}
			if len(e.rf.cards) != tc.wantRenders {
				t.Errorf("renders = %d, want %d", len(e.rf.cards), tc.wantRenders)
			}
			if tc.wantErr != nil && !errors.Is(r.Err, tc.wantErr) {
				t.Errorf("err = %v, want %v", r.Err, tc.wantErr)
			}
		})
	}
}

func TestLookupFailures(t *testing.T) {
	cards := []tcard{elves, angel, forest}
	e := newEnv(t, cards, nil)
	e.src.add(elves, "normal")
	e.src.failed[scryfall.Identifier{Set: "7ed", CollectorNumber: "35"}] = errors.New("HTTP 500")

	res := e.run(t, context.Background(), 3)
	status(t, res, elves.front, report.StatusRendered)
	r := status(t, res, angel.front, report.StatusFailed)
	if !strings.Contains(r.Err.Error(), "HTTP 500") {
		t.Errorf("failed lookup error = %v", r.Err)
	}
	r = status(t, res, forest.front, report.StatusFailed)
	if !errors.Is(r.Err, scryfall.ErrNotFound) || !strings.Contains(r.Err.Error(), "7ed") || !strings.Contains(r.Err.Error(), "328") {
		t.Errorf("not found error = %v", r.Err)
	}
	if len(e.src.lookups) != 1 {
		t.Errorf("lookup calls = %d, want 1 (never retried)", len(e.src.lookups))
	}
	if len(e.rf.cards) != 1 {
		t.Errorf("renders = %d, want 1", len(e.rf.cards))
	}
}

func TestUnsupportedLayoutFails(t *testing.T) {
	e := newEnv(t, []tcard{angel}, nil)
	e.src.add(angel, "flip")
	res := e.run(t, context.Background(), 1)
	r := status(t, res, angel.front, report.StatusFailed)
	if !errors.Is(r.Err, render.ErrUnsupported) || !strings.Contains(r.Err.Error(), "flip") {
		t.Errorf("err = %v", r.Err)
	}
	if len(e.rf.cards) != 0 {
		t.Error("unsupported card must not be rendered")
	}
}

func TestArtwork(t *testing.T) {
	red := color.RGBA{255, 0, 0, 255}
	blue := color.RGBA{0, 0, 255, 255}
	t.Run("custom preferred over art_crop", func(t *testing.T) {
		e := newEnv(t, []tcard{elves}, nil)
		e.src.add(elves, "normal")
		writeArt(t, e.artDir, "llanowar_elves.png", red)
		res := e.run(t, context.Background(), 1)
		status(t, res, elves.front, report.StatusRendered)
		if e.src.artCalls.Load() != 0 {
			t.Error("art_crop fetched although custom artwork exists")
		}
		if got := pixel(e.rf.arts[0]); got != red {
			t.Errorf("art pixel = %v, want red", got)
		}
	})
	t.Run("art_crop fallback", func(t *testing.T) {
		e := newEnv(t, []tcard{elves}, nil)
		e.src.add(elves, "normal")
		res := e.run(t, context.Background(), 1)
		status(t, res, elves.front, report.StatusRendered)
		if got := pixel(e.rf.arts[0]); got != blue {
			t.Errorf("art pixel = %v, want blue", got)
		}
	})
	t.Run("art_crop failure fails the card", func(t *testing.T) {
		e := newEnv(t, []tcard{elves}, nil)
		e.src.add(elves, "normal")
		e.src.artErr = errors.New("no image")
		res := e.run(t, context.Background(), 1)
		r := status(t, res, elves.front, report.StatusFailed)
		if !strings.Contains(r.Err.Error(), "art_crop") {
			t.Errorf("err = %v", r.Err)
		}
		if len(e.rf.cards) != 0 {
			t.Error("card rendered without art")
		}
		if _, err := os.Stat(e.front(elves)); err == nil {
			t.Error("output file exists")
		}
	})
	t.Run("ambiguous custom artwork fails", func(t *testing.T) {
		e := newEnv(t, []tcard{elves}, nil)
		e.src.add(elves, "normal")
		writeArt(t, e.artDir, "llanowar_elves.png", red)
		writeArt(t, e.artDir, "Llanowar Elves!.png", red)
		res := e.run(t, context.Background(), 1)
		r := status(t, res, elves.front, report.StatusFailed)
		if !strings.Contains(r.Err.Error(), "ambiguous") {
			t.Errorf("err = %v", r.Err)
		}
		if e.src.artCalls.Load() != 0 || len(e.rf.cards) != 0 {
			t.Error("fell back although the custom artwork is ambiguous")
		}
	})
	t.Run("undecodable custom artwork fails", func(t *testing.T) {
		e := newEnv(t, []tcard{elves}, nil)
		e.src.add(elves, "normal")
		touch(t, filepath.Join(e.artDir, "Llanowar Elves.png"))
		res := e.run(t, context.Background(), 1)
		r := status(t, res, elves.front, report.StatusFailed)
		if !strings.Contains(r.Err.Error(), "decode") {
			t.Errorf("err = %v", r.Err)
		}
		if e.src.artCalls.Load() != 0 {
			t.Error("fell back to art_crop for a broken custom file")
		}
	})
}

func TestRenderOptionsAndBottomLine(t *testing.T) {
	tests := []struct {
		name       string
		bottom     string
		noBottom   bool
		extraOpts  int
		wantBottom string
		wantOpts   int
	}{
		{name: "default", wantBottom: "", wantOpts: 0},
		{name: "custom text", bottom: "My proxy", wantBottom: "My proxy"},
		{name: "explicit empty means no bottom line", noBottom: true, wantBottom: "", wantOpts: 1},
		{name: "options passed", extraOpts: 2, wantOpts: 2},
		{name: "options plus no bottom line", extraOpts: 2, noBottom: true, wantOpts: 3},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, []tcard{elves}, func(c *Config) {
				c.BottomLine = tc.bottom
				c.NoBottomLine = tc.noBottom
				for i := 0; i < tc.extraOpts; i++ {
					c.RenderOptions = append(c.RenderOptions, render.WithModernTapSymbol())
				}
			})
			e.src.add(elves, "normal")
			status(t, e.run(t, context.Background(), 1), elves.front, report.StatusRendered)
			if got := e.rf.cards[0].BottomLine; got != tc.wantBottom {
				t.Errorf("BottomLine = %q, want %q", got, tc.wantBottom)
			}
			if got := e.rf.optCounts[0]; got != tc.wantOpts {
				t.Errorf("options = %d, want %d", got, tc.wantOpts)
			}
		})
	}
}

func TestRenderErrorFails(t *testing.T) {
	e := newEnv(t, []tcard{elves}, nil)
	e.src.add(elves, "normal")
	e.rf.err = render.ErrTextOverflow
	r := status(t, e.run(t, context.Background(), 1), elves.front, report.StatusFailed)
	if !errors.Is(r.Err, render.ErrTextOverflow) {
		t.Errorf("err = %v", r.Err)
	}
	if _, err := os.Stat(e.front(elves)); err == nil {
		t.Error("output file exists after a render error")
	}
}

func TestStopDuringLookupStartsNothing(t *testing.T) {
	for _, mode := range []string{"stop", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			cards := []tcard{elves, angel}
			e := newEnv(t, cards, nil)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			e.src.lookupFn = func(lctx context.Context, ids []scryfall.Identifier) (scryfall.LookupResult, error) {
				if mode == "stop" {
					e.p.Stop()
				} else {
					cancel()
				}
				<-lctx.Done()
				// Partial result: one card resolved before the abort.
				res := scryfall.LookupResult{
					Cards:  map[scryfall.Identifier]scryfall.Card{ids[0].Key(): sfCard(elves, "normal")},
					Failed: map[scryfall.Identifier]error{},
				}
				return res, lctx.Err()
			}
			res := e.run(t, ctx, 2)
			for _, c := range cards {
				status(t, res, c.front, report.StatusNotProcessed)
			}
			if len(e.rf.cards) != 0 {
				t.Error("a card was rendered after the stop")
			}
		})
	}
}

func TestGracefulStopBetweenCards(t *testing.T) {
	cards := []tcard{elves, angel, forest}
	e := newEnv(t, cards, func(c *Config) { c.Workers = 1 })
	for _, c := range cards {
		e.src.add(c, "normal")
	}
	e.rf.hook = e.p.Stop // first render requests the stop; it must still finish
	res := e.run(t, context.Background(), 3)
	status(t, res, elves.front, report.StatusRendered)
	status(t, res, angel.front, report.StatusNotProcessed)
	status(t, res, forest.front, report.StatusNotProcessed)
	if _, err := os.Stat(e.front(elves)); err != nil {
		t.Errorf("in-flight card not written: %v", err)
	}
}

func TestHardCancelMarksNotProcessed(t *testing.T) {
	cards := []tcard{elves, angel, forest}
	e := newEnv(t, cards, func(c *Config) { c.Workers = 1 })
	for _, c := range cards {
		e.src.add(c, "normal")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e.src.artFn = func(actx context.Context) (image.Image, string, error) {
		cancel()
		return nil, "", actx.Err()
	}
	res := e.run(t, ctx, 3)
	r := status(t, res, elves.front, report.StatusNotProcessed)
	if !errors.Is(r.Err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", r.Err)
	}
	status(t, res, angel.front, report.StatusNotProcessed)
	status(t, res, forest.front, report.StatusNotProcessed)
}

func TestEmptyCardList(t *testing.T) {
	e := newEnv(t, nil, nil)
	e.run(t, context.Background(), 0)
	if len(e.src.lookups) != 0 {
		t.Error("lookup with no cards")
	}
}

func TestNoGoroutineLeak(t *testing.T) {
	before := runtime.NumGoroutine()
	cards := []tcard{elves, angel, forest}
	e := newEnv(t, cards, nil)
	for _, c := range cards {
		e.src.add(c, "normal")
	}
	e.run(t, context.Background(), 3)
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if after := runtime.NumGoroutine(); after > before {
		t.Errorf("goroutines: %d before, %d after", before, after)
	}
}

func TestNewValidation(t *testing.T) {
	if _, err := New(Config{OutputFolder: "x"}, nil, nil); err == nil {
		t.Error("nil source accepted")
	}
	if _, err := New(Config{Scryfall: newFakeSource()}, nil, nil); err == nil {
		t.Error("empty output folder accepted")
	}
}

func leftovers(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestWritePNGAtomic(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))

	t.Run("success", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "a.png")
		if err := writePNGAtomic(target, img, png.Encode); err != nil {
			t.Fatal(err)
		}
		f, err := os.Open(target)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := png.Decode(f); err != nil {
			t.Errorf("written file is not a PNG: %v", err)
		}
		if got := leftovers(t, dir); len(got) != 1 {
			t.Errorf("files = %v", got)
		}
	})
	t.Run("encode failure leaves nothing and keeps the old file", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "a.png")
		touch(t, target)
		boom := errors.New("boom")
		err := writePNGAtomic(target, img, func(w io.Writer, _ image.Image) error {
			if _, werr := w.Write([]byte("partial")); werr != nil {
				t.Fatal(werr)
			}
			return boom
		})
		if !errors.Is(err, boom) {
			t.Fatalf("err = %v", err)
		}
		if got := leftovers(t, dir); len(got) != 1 || got[0] != "a.png" {
			t.Errorf("files = %v", got)
		}
		if data, _ := os.ReadFile(target); string(data) != "old" {
			t.Errorf("old file changed: %q", data)
		}
	})
	t.Run("new file is absent after failure", func(t *testing.T) {
		dir := t.TempDir()
		err := writePNGAtomic(filepath.Join(dir, "a.png"), img, func(io.Writer, image.Image) error { return errors.New("x") })
		if err == nil {
			t.Fatal("expected error")
		}
		if got := leftovers(t, dir); len(got) != 0 {
			t.Errorf("files = %v", got)
		}
	})
	t.Run("rename failure removes the temp file", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "a.png")
		if err := os.MkdirAll(filepath.Join(target, "sub"), 0o755); err != nil { // a non-empty directory blocks the rename
			t.Fatal(err)
		}
		if err := writePNGAtomic(target, img, png.Encode); err == nil {
			t.Fatal("expected error")
		}
		if got := leftovers(t, dir); len(got) != 1 || got[0] != "a.png" {
			t.Errorf("files = %v", got)
		}
	})
	t.Run("missing directory", func(t *testing.T) {
		if err := writePNGAtomic(filepath.Join(t.TempDir(), "no", "a.png"), img, png.Encode); err == nil {
			t.Error("expected error")
		}
	})
}

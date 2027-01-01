package render

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "update golden files")

const (
	wantOutW = 1644
	wantOutH = 2244
)

// syntheticArt returns a deterministic 900x700 image: a color gradient with a 100 px
// grid, a border and a diagonal, so cropping and placement are visible.
func syntheticArt() image.Image {
	const w, h = 900, 700
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{
				R: uint8(40 + 150*x/w),
				G: uint8(60 + 140*y/h),
				B: uint8(200 - 120*x/w),
				A: 255,
			}
			switch {
			case x%100 < 3 || y%100 < 3:
				c = color.NRGBA{255, 255, 255, 255}
			case x < 6 || y < 6 || x >= w-6 || y >= h-6:
				c = color.NRGBA{255, 0, 0, 255}
			case x*h/w == y || x*h/w == y+1:
				c = color.NRGBA{0, 0, 0, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func TestGolden(t *testing.T) {
	art := syntheticArt()
	r := New()
	type goldenCase struct {
		file     string
		card     Card
		opts     []Option
		portrait bool
	}
	var cases []goldenCase
	for _, fx := range fixtures {
		cases = append(cases, goldenCase{fx.file, fx.card, nil, false})
	}
	for _, fx := range planeswalkerFixtures {
		cases = append(cases, goldenCase{fx.file, fx.card, nil, false})
	}
	for _, fx := range dfcFixtures {
		cases = append(cases, goldenCase{fx.file, fx.card, nil, false})
	}
	for _, fx := range splitFixtures {
		cases = append(cases, goldenCase{fx.file, fx.card, []Option{WithSplitArt(art, art)}, false})
	}
	for _, fx := range hybridFixtures {
		cases = append(cases, goldenCase{fx.file, fx.card, nil, false})
	}
	for _, fx := range variantFixtures {
		cases = append(cases, goldenCase{fx.file, fx.card, fx.opts, false})
	}
	for _, fx := range sagaFixtures {
		cases = append(cases, goldenCase{fx.file, fx.card, fx.opts, fx.portrait})
	}
	tall := portraitArt()
	for _, fx := range cases {
		t.Run(fx.file, func(t *testing.T) {
			a := art
			if fx.portrait {
				a = tall
			}
			if fx.card.Halves != nil {
				a = nil // split art comes from WithSplitArt
			}
			full, err := r.Render(fx.card, a, fx.opts...)
			if err != nil {
				t.Fatal(err)
			}
			if b := full.Bounds(); b.Dx() != wantOutW || b.Dy() != wantOutH {
				t.Fatalf("size = %dx%d, want %dx%d", b.Dx(), b.Dy(), wantOutW, wantOutH)
			}
			got := halve(full)
			path := filepath.Join("testdata", "golden", fx.file+".png")
			if *update {
				writePNG(t, path, got)
				return
			}
			want := readPNG(t, path)
			if diff := compareImages(got, want, 8); diff > maxDiffPixels(got) {
				t.Errorf("%d pixels differ from %s (allowed %d); rerun with -update if the change is intended",
					diff, path, maxDiffPixels(got))
			}
		})
	}
}

// halve downscales img by exactly 2 in each direction with an integer 2x2 box average
// (rounded), so the result is deterministic. Goldens are stored at this half resolution
// to keep the repository small; they are still large enough for visual review.
func halve(img *image.RGBA) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx()/2, b.Dy()/2
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var sum [4]int
			for dy := 0; dy < 2; dy++ {
				for dx := 0; dx < 2; dx++ {
					o := img.PixOffset(b.Min.X+2*x+dx, b.Min.Y+2*y+dy)
					for k := 0; k < 4; k++ {
						sum[k] += int(img.Pix[o+k])
					}
				}
			}
			o := out.PixOffset(x, y)
			for k := 0; k < 4; k++ {
				out.Pix[o+k] = uint8((sum[k] + 2) / 4)
			}
		}
	}
	return out
}

// maxDiffPixels is the tolerance: 0.05% of the pixels (about 460 of 922,000) may differ
// by more than 8 per channel. The renderer is pure Go and deterministic, but float math
// (glyph and SVG rasterization) can differ in the last bit between CPU architectures
// (FMA), which moves a few anti-aliased edge pixels; averaging 2x2 only smooths that
// noise. A moved line of text or a changed symbol changes thousands of pixels.
func maxDiffPixels(img image.Image) int {
	b := img.Bounds()
	return b.Dx() * b.Dy() / 2000
}

func writePNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readPNG(t *testing.T, path string) image.Image {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (create with -update): %v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// compareImages counts pixels where any channel differs by more than tol. Images of
// different size count as fully different.
func compareImages(a, b image.Image, tol int) int {
	if a.Bounds() != b.Bounds() {
		return a.Bounds().Dx() * a.Bounds().Dy()
	}
	n := 0
	bb := a.Bounds()
	for y := bb.Min.Y; y < bb.Max.Y; y++ {
		for x := bb.Min.X; x < bb.Max.X; x++ {
			r1, g1, b1, a1 := a.At(x, y).RGBA()
			r2, g2, b2, a2 := b.At(x, y).RGBA()
			if absDiff(r1, r2) > tol || absDiff(g1, g2) > tol ||
				absDiff(b1, b2) > tol || absDiff(a1, a2) > tol {
				n++
			}
		}
	}
	return n
}

func absDiff(a, b uint32) int {
	d := int(a>>8) - int(b>>8)
	if d < 0 {
		d = -d
	}
	return d
}

func TestCompareImages(t *testing.T) {
	a := image.NewRGBA(image.Rect(0, 0, 4, 4))
	b := image.NewRGBA(image.Rect(0, 0, 4, 4))
	if n := compareImages(a, b, 8); n != 0 {
		t.Errorf("identical images differ: %d", n)
	}
	b.SetRGBA(1, 1, color.RGBA{A: 0, R: 0, G: 20})
	if n := compareImages(a, b, 8); n != 1 {
		t.Errorf("one changed pixel: %d", n)
	}
	b.SetRGBA(1, 1, color.RGBA{G: 5})
	if n := compareImages(a, b, 8); n != 0 {
		t.Errorf("below tolerance: %d", n)
	}
}

func TestRenderBleedIsBlack(t *testing.T) {
	got, err := Render(fixtures[2].card, nil)
	if err != nil {
		t.Fatal(err)
	}
	bx, by := bleedPx(1500, 2100)
	b := got.Bounds()
	black := color.RGBA{0, 0, 0, 255}
	for _, p := range []image.Point{
		{0, 0}, {b.Dx() - 1, 0}, {0, b.Dy() - 1}, {b.Dx() - 1, b.Dy() - 1},
		{bx - 1, b.Dy() / 2}, {b.Dx() / 2, by - 1}, {bx, by}, {b.Dx() - bx, b.Dy() - by},
	} {
		if c := got.RGBAAt(p.X, p.Y); c != black {
			t.Errorf("pixel %v = %v, want black", p, c)
		}
	}
	// The card itself is not black in the middle of the frame.
	if c := got.RGBAAt(b.Dx()/2, b.Dy()*3/4); c == black {
		t.Errorf("rules box should not be black")
	}
}

func TestRenderNilArtAndOptions(t *testing.T) {
	with, err := Render(fixtures[0].card, nil)
	if err != nil {
		t.Fatal(err)
	}
	without, err := Render(fixtures[0].card, nil, WithoutBottomLine())
	if err != nil {
		t.Fatal(err)
	}
	if compareImages(with, without, 0) == 0 {
		t.Error("WithoutBottomLine did not change the image")
	}
	filled, err := Render(fixtures[0].card, nil, WithArtFill(color.NRGBA{255, 0, 0, 255}))
	if err != nil {
		t.Fatal(err)
	}
	bx, by := bleedPx(1500, 2100)
	if c := filled.RGBAAt(bx+750, by+500); c.R != 255 || c.G != 0 {
		t.Errorf("art fill pixel = %v, want red", c)
	}
}

func TestRenderErrors(t *testing.T) {
	base := fixtures[0].card
	tests := []struct {
		name   string
		mutate func(*Card)
		want   error
	}{
		{"unknown mana symbol", func(c *Card) { c.ManaCost = "{ZZ}" }, ErrUnsupported},
		{"unknown symbol in rules", func(c *Card) { c.OracleText = "{ZZ}: Draw." }, ErrUnsupported},
		{"unknown color", func(c *Card) { c.Colors = []string{"X"} }, ErrUnsupported},
		{"split mana cost", func(c *Card) { c.ManaCost = "{1}{R} // {2}{W}" }, ErrUnsupported},
		{"no name", func(c *Card) { c.Name = "" }, ErrInvalidCard},
		{"no type line", func(c *Card) { c.TypeLine = "" }, ErrInvalidCard},
		{"title cannot fit", func(c *Card) {
			c.Name = string(bytes.Repeat([]byte("W"), 4000))
		}, ErrTextOverflow},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := base
			tc.mutate(&c)
			img, err := Render(c, nil)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if img != nil {
				t.Error("image must be nil on error")
			}
		})
	}
}

func TestFrameAssetsScaledToCardSize(t *testing.T) {
	a := newAssets()
	for _, stem := range []string{"w", "u", "b", "r", "g", "m", "a", "c", "cAlt", "l", "wl", "ul", "bl", "rl", "gl"} {
		f, err := a.frame(stem, cardPxW, cardPxH)
		if err != nil {
			t.Fatal(err)
		}
		if b := f.Bounds(); b.Dx() != cardPxW || b.Dy() != cardPxH {
			t.Errorf("frame %s = %dx%d, want %dx%d", stem, b.Dx(), b.Dy(), cardPxW, cardPxH)
		}
		// The frame border is opaque in the middle of the left edge strip.
		if f.RGBAAt(10, cardPxH/2).A == 0 && f.RGBAAt(100, cardPxH/2).A == 0 {
			t.Errorf("frame %s looks empty at the left edge", stem)
		}
	}
}

func TestMasksCoverExpectedAreas(t *testing.T) {
	a := newAssets()
	const w, h = 1500, 2100
	at := func(stem string, x, y int) uint8 {
		m, err := a.mask(stem, w, h)
		if err != nil {
			t.Fatal(err)
		}
		return m[y*w+x]
	}
	tests := []struct {
		mask string
		x, y int
		on   bool
	}{
		{"frame", 40, 40, false},      // outer border is not part of the frame mask
		{"frame", 120, 120, true},     // frame between border and art
		{"frame", 750, 600, false},    // art hole
		{"frame", 750, 1500, false},   // text box hole
		{"frame", 750, 1220, true},    // type line bar
		{"border", 40, 40, true},      // outer border
		{"border", 750, 600, false},   // inside
		{"rules", 750, 1500, true},    // text box
		{"rules", 750, 600, false},    // art
		{"pinline", 93, 1000, true},   // outer pinline (evenodd ring)
		{"pinline", 750, 1000, false}, // inside
	}
	for _, tc := range tests {
		got := at(tc.mask, tc.x, tc.y)
		if (got > 127) != tc.on {
			t.Errorf("mask %s at (%d,%d) = %d, want on=%v", tc.mask, tc.x, tc.y, got, tc.on)
		}
	}
}

func TestSymbolsRasterize(t *testing.T) {
	for _, k := range []string{"w", "u", "b", "r", "g", "c", "t", "2", "3", "x", "wu", "2w", "wp"} {
		img, err := symbolImage(k, 60, 60)
		if err != nil {
			t.Errorf("symbol %s: %v", k, err)
			continue
		}
		if img.RGBAAt(30, 30).A == 0 || img.RGBAAt(0, 0).A != 0 {
			t.Errorf("symbol %s: center must be opaque and corner transparent", k)
		}
	}
}

func TestExplicitArcs(t *testing.T) {
	in := `<path d="M0 0A5 5 0 0 1 10 10 5 5 0 0 1 20 20z" fill="#fff"/><path d="M1 1A5 5 0 0 1 2 2z"/>`
	want := `<path d="M0 0A5 5 0 0 1 10 10 A5 5 0 0 1 20 20 z" fill="#fff"/><path d="M1 1A5 5 0 0 1 2 2z"/>`
	if got := explicitArcs(in); got != want {
		t.Errorf("explicitArcs =\n%s\nwant\n%s", got, want)
	}
}

func TestColorlessSymbolCenter(t *testing.T) {
	// The arcs of c.svg broke in oksvg before explicitArcs; the center must stay light.
	img, err := symbolImage("c", 60, 60)
	if err != nil {
		t.Fatal(err)
	}
	if c := img.RGBAAt(30, 30); c.R < 150 {
		t.Errorf("center of {C} = %v, want the light circle", c)
	}
}

func ExampleDPI() {
	fmt.Println(DPI(1500))
	// Output: 600
}

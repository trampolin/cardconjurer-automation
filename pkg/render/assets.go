package render

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font/opentype"
)

//go:embed assets/frames assets/fonts assets/symbols
var assetFS embed.FS

type fontID int

const (
	fontGoudy fontID = iota
	fontPlantin
	fontPlantinItalic
)

var fontFiles = map[fontID]string{
	fontGoudy:         "assets/fonts/goudy-medieval.ttf",
	fontPlantin:       "assets/fonts/mplantin.ttf",
	fontPlantinItalic: "assets/fonts/mplantin-i.ttf",
}

// Native card size in pixels: the size of nearly all frame PNGs and of the mask SVGs
// (600 DPI on a 2.5 x 3.5 in card). Frames with another size (c.png is 2010 x 2814) are
// scaled to it.
const (
	cardPxW = 1500
	cardPxH = 2100
)

// onceCache computes each key at most once. The mutex only guards the map lookup, so
// different keys are computed concurrently and the same key is computed by one caller
// while the others wait for its result. Errors are cached on purpose: the inputs are
// embedded assets only, so a failure is deterministic and retrying cannot help.
type onceCache[K comparable, V any] struct {
	mu sync.Mutex
	m  map[K]*onceEntry[V]
}

type onceEntry[V any] struct {
	once sync.Once
	v    V
	err  error
}

func (c *onceCache[K, V]) get(k K, compute func() (V, error)) (V, error) {
	c.mu.Lock()
	if c.m == nil {
		c.m = map[K]*onceEntry[V]{}
	}
	e, ok := c.m[k]
	if !ok {
		e = &onceEntry[V]{}
		c.m[k] = e
	}
	c.mu.Unlock()
	e.once.Do(func() { e.v, e.err = compute() })
	return e.v, e.err
}

// assets caches parsed fonts, decoded frames, rasterized masks and rasterized symbols.
// It is safe for concurrent use.
type assets struct {
	frames  onceCache[frameKey, *image.RGBA]
	masks   onceCache[frameKey, []uint8]
	symbols onceCache[symKey, *image.RGBA]

	fontsOnce sync.Once
	fontMap   map[fontID]*opentype.Font
	fontErr   error
}

type frameKey struct {
	name string
	w, h int
}

// symbols caches rasterized symbols. It is bounded by the number of symbol keys times
// the font sizes in use, so it is never evicted.
type symKey struct {
	key  string
	w, h int
}

func newAssets() *assets { return &assets{} }

// fonts returns the parsed fonts, parsing them on first use. The fonts are read-only and
// safe for concurrent use; font faces are not and are created per render.
func (a *assets) fonts() (map[fontID]*opentype.Font, error) {
	a.fontsOnce.Do(func() {
		m := map[fontID]*opentype.Font{}
		for id, name := range fontFiles {
			data, err := assetFS.ReadFile(name)
			if err != nil {
				a.fontErr = fmt.Errorf("read font %q: %w", name, err)
				return
			}
			f, err := opentype.Parse(data)
			if err != nil {
				a.fontErr = fmt.Errorf("parse font %q: %w", name, err)
				return
			}
			m[id] = f
		}
		a.fontMap = m
	})
	return a.fontMap, a.fontErr
}

// symbol returns the symbol SVG rasterized at w x h (shared, read-only).
func (a *assets) symbol(key string, w, h int) (*image.RGBA, error) {
	return a.symbols.get(symKey{key, w, h}, func() (*image.RGBA, error) {
		return symbolImage(key, w, h)
	})
}

// frame returns the decoded frame PNG scaled to w x h (shared, read-only).
func (a *assets) frame(stem string, w, h int) (*image.RGBA, error) {
	return a.frames.get(frameKey{stem, w, h}, func() (*image.RGBA, error) {
		data, err := assetFS.ReadFile("assets/frames/" + stem + ".png")
		if err != nil {
			return nil, fmt.Errorf("frame %q: %w", stem, err)
		}
		src, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("decode frame %q: %w", stem, err)
		}
		rgba := image.NewRGBA(image.Rect(0, 0, w, h))
		if src.Bounds().Dx() == w && src.Bounds().Dy() == h {
			draw.Draw(rgba, rgba.Bounds(), src, src.Bounds().Min, draw.Src)
		} else {
			xdraw.CatmullRom.Scale(rgba, rgba.Bounds(), src, src.Bounds(), xdraw.Src, nil)
		}
		return rgba, nil
	})
}

// mask returns the alpha coverage (w*h bytes) of the mask SVG rasterized at w x h.
func (a *assets) mask(stem string, w, h int) ([]uint8, error) {
	return a.masks.get(frameKey{stem, w, h}, func() ([]uint8, error) {
		data, err := assetFS.ReadFile("assets/frames/" + stem + ".svg")
		if err != nil {
			return nil, fmt.Errorf("mask %q: %w", stem, err)
		}
		m, err := rasterizeMask(string(data), w, h)
		if err != nil {
			return nil, fmt.Errorf("rasterize mask %q: %w", stem, err)
		}
		return m, nil
	})
}

var (
	shapeRe   = regexp.MustCompile(`<(?:path|rect)\b[^>]*>`)
	pathDRe   = regexp.MustCompile(`\sd="([^"]*)"`)
	contourRe = regexp.MustCompile(`[^Zz]*[Zz]`)
)

// rasterizeMask rasterizes the mask SVG with even-odd filling. The SVG rasterizer
// (rasterx ScannerGV) only supports non-zero winding, but the masks are authored with
// fill-rule:evenodd (rings with holes). Each contour is therefore rasterized on its own
// and the contours of one path are combined with XOR (valid for nested, non-crossing
// contours); separate elements are combined as a union.
func rasterizeMask(svg string, w, h int) ([]uint8, error) {
	shapes := shapeRe.FindAllStringIndex(svg, -1)
	if len(shapes) == 0 {
		return nil, errors.New("no shapes in mask")
	}
	out := make([]uint8, w*h)
	for si, loc := range shapes {
		el := svg[loc[0]:loc[1]]
		contours := []string{el}
		if dm := pathDRe.FindStringSubmatch(el); dm != nil {
			contours = contours[:0]
			for _, c := range contourRe.FindAllString(dm[1], -1) {
				contours = append(contours, pathDRe.ReplaceAllLiteralString(el, ` d="`+c+`"`))
			}
		}
		acc := make([]uint8, w*h)
		for _, contour := range contours {
			// Keep only this contour: drop every other shape element.
			var doc strings.Builder
			prev := 0
			for sj, l := range shapes {
				doc.WriteString(svg[prev:l[0]])
				if sj == si {
					doc.WriteString(contour)
				}
				prev = l[1]
			}
			doc.WriteString(svg[prev:])
			img, err := rasterizeSVG([]byte(doc.String()), w, h)
			if err != nil {
				return nil, err
			}
			for i := range acc {
				a, c := int(acc[i]), int(img.Pix[i*4+3])
				acc[i] = uint8(a + c - (2*a*c+127)/255) // XOR of coverages
			}
		}
		for i := range out {
			a, c := int(out[i]), int(acc[i])
			out[i] = uint8(a + c - (a*c+127)/255) // union
		}
	}
	return out, nil
}

// rasterizeSVG draws an SVG scaled to w x h pixels.
func rasterizeSVG(data []byte, w, h int) (*image.RGBA, error) {
	// IgnoreErrorMode skips unsupported elements (editor metadata) silently; WarnErrorMode
	// would print them with the standard logger.
	icon, err := oksvg.ReadIconStream(bytes.NewReader(data), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, err
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	icon.SetTarget(0, 0, float64(w), float64(h))
	scanner := rasterx.NewScannerGV(w, h, img, img.Bounds())
	icon.Draw(rasterx.NewDasher(w, h, scanner), 1)
	return img, nil
}

// symbolImage rasterizes a symbol SVG at w x h pixels.
func symbolImage(key string, w, h int) (*image.RGBA, error) {
	data, err := assetFS.ReadFile("assets/symbols/" + key + ".svg")
	if err != nil {
		return nil, fmt.Errorf("symbol %q: %w", key, err)
	}
	svg := explicitArcs(string(data))
	var img *image.RGBA
	if strings.HasPrefix(key, "old/") {
		img, err = rasterizeEvenOddSymbol(svg, w, h)
	} else {
		img, err = rasterizeSVG([]byte(svg), w, h)
	}
	if err != nil {
		return nil, fmt.Errorf("rasterize symbol %q: %w", key, err)
	}
	return img, nil
}

var (
	circleRe  = regexp.MustCompile(`<circle\b[^>]*/>`)
	fillRGBRe = regexp.MustCompile(`fill:\s*rgb\((\d+),\s*(\d+),\s*(\d+)\)`)
)

// rasterizeEvenOddSymbol draws the old-style mana symbols: a dark disc with a light ring
// whose glyph is a hole of an even-odd compound path (see rasterizeMask for why this
// needs special handling). The path shapes become a coverage mask filled with the path's
// own color over everything else in the SVG (the disc).
//
// Limits: it is meant for the embedded old/*.svg only. The glyph color is the first
// path/rect fill and is read only from a `fill:rgb(r,g,b)` declaration in its style
// (otherwise black); the disc is whatever rasterizeSVG draws after removing the path and
// rect shapes, and only self-closing <circle .../> elements are ignored by the mask.
func rasterizeEvenOddSymbol(svg string, w, h int) (*image.RGBA, error) {
	shapes := shapeRe.FindAllStringIndex(svg, -1)
	if len(shapes) == 0 {
		return rasterizeSVG([]byte(svg), w, h)
	}
	fill := color.NRGBA{A: 0xff}
	if m := fillRGBRe.FindStringSubmatch(svg[shapes[0][0]:shapes[0][1]]); m != nil {
		var rgb [3]uint8
		for i := range rgb {
			v, err := strconv.Atoi(m[i+1])
			if err != nil || v > 255 {
				return nil, fmt.Errorf("bad fill color %q", m[0])
			}
			rgb[i] = uint8(v)
		}
		fill = color.NRGBA{rgb[0], rgb[1], rgb[2], 0xff}
	}
	var rest strings.Builder
	prev := 0
	for _, l := range shapes {
		rest.WriteString(svg[prev:l[0]])
		prev = l[1]
	}
	rest.WriteString(svg[prev:])
	img, err := rasterizeSVG([]byte(rest.String()), w, h)
	if err != nil {
		return nil, err
	}
	mask, err := rasterizeMask(circleRe.ReplaceAllString(svg, ""), w, h)
	if err != nil {
		return nil, err
	}
	for i, a := range mask {
		if a == 0 {
			continue
		}
		o := i * 4
		inv := 255 - uint32(a)
		// img holds premultiplied color; composite the opaque fill over it.
		img.Pix[o] = uint8((uint32(fill.R)*uint32(a) + uint32(img.Pix[o])*inv + 127) / 255)
		img.Pix[o+1] = uint8((uint32(fill.G)*uint32(a) + uint32(img.Pix[o+1])*inv + 127) / 255)
		img.Pix[o+2] = uint8((uint32(fill.B)*uint32(a) + uint32(img.Pix[o+2])*inv + 127) / 255)
		img.Pix[o+3] = uint8(uint32(a) + (uint32(img.Pix[o+3])*inv+127)/255)
	}
	return img, nil
}

var (
	arcCmdRe = regexp.MustCompile(`([Aa])([^A-Za-z]*)`)
	numberRe = regexp.MustCompile(`[-+]?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?`)
)

// explicitArcs repeats the command letter for every arc segment of a path ("A r r 0 0 0
// x y x y..." becomes "A ... A ..."). oksvg mis-renders arcs with implicit repetition
// (the colorless mana symbol c.svg is built that way).
func explicitArcs(svg string) string {
	return pathDRe.ReplaceAllStringFunc(svg, func(attr string) string {
		open := strings.IndexByte(attr, '"') + 1
		inner := attr[open : len(attr)-1]
		inner = arcCmdRe.ReplaceAllStringFunc(inner, func(m string) string {
			cmd := m[:1]
			nums := numberRe.FindAllString(m[1:], -1)
			if len(nums) <= 7 || len(nums)%7 != 0 {
				return m
			}
			var b strings.Builder
			for i := 0; i < len(nums); i += 7 {
				b.WriteString(cmd)
				b.WriteString(strings.Join(nums[i:i+7], " "))
				b.WriteByte(' ')
			}
			return b.String()
		})
		return attr[:open] + inner + `"`
	})
}

package render

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

type alignment int

const (
	alignLeft alignment = iota
	alignCenter
	alignRight
)

// minFontSize is the smallest size (in pixels) the shrink loop tries.
const minFontSize = 8.0

// fieldStyle describes one text field of the frame.
type fieldStyle struct {
	box     fbox
	size    float64 // font size, fraction of the card height
	font    fontID
	color   color.Color
	shadowX float64 // shadow offset, fraction of the card width
	shadowY float64 // shadow offset, fraction of the card height
	align   alignment
	oneLine bool
}

type faceKey struct {
	id   fontID
	size float64
}

// env holds the per-render font faces. It is not safe for concurrent use; the parsed
// fonts and rasterized symbols come from the shared assets.
type env struct {
	a         *assets
	fonts     map[fontID]*opentype.Font
	faces     map[faceKey]font.Face
	modernTap bool
	w, h      int
	err       error // first font error, checked after layout
}

func newEnv(a *assets, w, h int, modernTap bool) (*env, error) {
	fonts, err := a.fonts()
	if err != nil {
		return nil, err
	}
	return &env{
		a:         a,
		fonts:     fonts,
		faces:     map[faceKey]font.Face{},
		modernTap: modernTap,
		w:         w, h: h,
	}, nil
}

func (e *env) face(id fontID, size float64) font.Face {
	k := faceKey{id, size}
	if f, ok := e.faces[k]; ok {
		return f
	}
	f, err := opentype.NewFace(e.fonts[id], &opentype.FaceOptions{
		Size: size, DPI: 72, Hinting: font.HintingNone,
	})
	if err != nil {
		if e.err == nil {
			e.err = fmt.Errorf("font face (size %.1f): %w", size, err)
		}
		// Fall back to a fixed size so layout can finish; the error is reported by
		// drawField. A size of 12 is always valid, so this cannot fail again.
		f, _ = opentype.NewFace(e.fonts[id], &opentype.FaceOptions{Size: 12, DPI: 72})
	}
	e.faces[k] = f
	return f
}

func fix(v float64) fixed.Int26_6 { return fixed.Int26_6(math.Round(v * 64)) }

// segFont returns the font for a segment inside a field using base font id.
func segFont(base fontID, seg segment) fontID {
	if seg.Italic && base == fontPlantin {
		return fontPlantinItalic
	}
	return base
}

// symbolMetrics returns symbol width, height and horizontal spacing at a font size
// (creator-23.js:3755-3757).
func symbolMetrics(key string, size float64) (w, h, spacing float64) {
	sw, sh := symbolScale(key)
	return sw * size * 0.78, sh * size * 0.78, size * 0.04
}

func (e *env) measurer(base fontID) measureFunc {
	return func(seg segment, size float64) float64 {
		if seg.Kind == segSymbol {
			w, _, sp := symbolMetrics(seg.Symbol, size)
			return w + 2*sp
		}
		text := seg.Text
		if seg.Kind == segSpace {
			text = " "
		}
		adv := font.MeasureString(e.face(segFont(base, seg), size), text)
		return float64(adv) / 64
	}
}

// drawField lays out and draws paragraphs in the field box, shrinking the font size
// until everything fits.
func (e *env) drawField(dst *image.RGBA, st fieldStyle, paras []paragraph) error {
	box := st.box.px(e.w, e.h)
	measure := e.measurer(st.font)
	params := layoutParams{
		Width:    box.w,
		NoWrap:   st.oneLine,
		FlavorUp: flavorUpFraction * float64(e.h),
	}
	if !st.oneLine {
		params.MaxHeight = box.h
	}
	size, ok := shrinkToFit(st.size*float64(e.h), minFontSize, 1, func(sz float64) bool {
		params.Size = sz
		return layoutText(paras, params, measure).Fits
	})
	if e.err != nil {
		return e.err
	}
	if !ok {
		return fmt.Errorf("field at y=%.0f: %w", box.y, ErrTextOverflow)
	}
	params.Size = size
	lay := layoutText(paras, params, measure)

	vAdj := (box.h - lay.Height + size*0.15) / 2
	shadowDX := st.shadowX * float64(e.w)
	shadowDY := st.shadowY * float64(e.h)
	for _, ln := range lay.Lines {
		offX := 0.0
		switch st.align {
		case alignCenter:
			offX = (box.w - ln.Width) / 2
		case alignRight:
			offX = box.w - ln.Width
		}
		lineTop := box.y + vAdj + ln.Y
		for _, it := range ln.Items {
			x := box.x + offX + it.X
			switch it.Seg.Kind {
			case segWord:
				face := e.face(segFont(st.font, it.Seg), size)
				base := lineTop + size*textFontHeightRatio
				if shadowDX != 0 || shadowDY != 0 {
					drawString(dst, face, it.Seg.Text, x+shadowDX, base+shadowDY, color.Black)
				}
				drawString(dst, face, it.Seg.Text, x, base, st.color)
			case segSymbol:
				if err := e.drawSymbol(dst, it.Seg.Symbol, x, lineTop, size); err != nil {
					return err
				}
			}
		}
	}
	return e.err
}

func drawString(dst *image.RGBA, face font.Face, text string, x, baseline float64, c color.Color) {
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(c),
		Face: face,
		Dot:  fixed.Point26_6{X: fix(x), Y: fix(baseline)},
	}
	d.DrawString(text)
}

// drawSymbol draws a mana symbol into a line whose top is lineTop, placed like
// CardConjurer (creator-23.js:3755-3759). The rasterized symbol is cached per key and
// pixel size, so the cache is bounded by symbol keys x font sizes.
func (e *env) drawSymbol(dst *image.RGBA, key string, x, lineTop, size float64) error {
	w, h, sp := symbolMetrics(key, size)
	pw, ph := int(math.Round(w)), int(math.Round(h))
	img, err := e.a.symbol(e.symbolFile(key), pw, ph)
	if err != nil {
		return err
	}
	px := int(math.Round(x + sp))
	py := int(math.Round(lineTop + size*0.34 - h/2))
	r := image.Rect(px, py, px+pw, py+ph)
	draw.Draw(dst, r, img, image.Point{}, draw.Over)
	return nil
}

// symbolFile maps a symbol key to the embedded file stem: the tap symbol is drawn in the
// old style unless modern is requested.
func (e *env) symbolFile(key string) string {
	if key == "t" && !e.modernTap {
		return "oldtap"
	}
	return key
}

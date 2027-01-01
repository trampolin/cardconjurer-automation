package render

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"

	xdraw "golang.org/x/image/draw"
)

// Renderer draws cards. It is safe for concurrent use; decoded frames and rasterized
// masks are cached and shared.
type Renderer struct {
	a *assets
}

// New returns a Renderer.
func New() *Renderer { return &Renderer{a: newAssets()} }

var defaultRenderer = New()

// Render draws c with art using a shared default Renderer. See Renderer.Render.
func Render(c Card, art image.Image, opts ...Option) (*image.RGBA, error) {
	return defaultRenderer.Render(c, art, opts...)
}

// Render draws the card with MPC bleed (0.12 in per side) and returns the image.
// art may be nil; the art box is then filled with a neutral color. The card is drawn at
// the native resolution of the frame PNGs (1500 x 2100, i.e. 600 DPI, so the result is
// 1644 x 2244 pixels). Unsupported input returns an error wrapping ErrUnsupported,
// ErrInvalidCard or ErrTextOverflow.
func (r *Renderer) Render(c Card, art image.Image, opts ...Option) (*image.RGBA, error) {
	o := options{artFill: color.NRGBA{0x30, 0x30, 0x30, 0xff}}
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	var card *image.RGBA
	var err error
	if c.Halves != nil {
		if art != nil {
			return nil, fmt.Errorf("split card %q: art must be nil, use WithSplitArt: %w", c.Name, ErrInvalidCard)
		}
		if c.Face != (Face{}) {
			return nil, fmt.Errorf("split card %q: face data on the outer card: %w", c.Name, ErrInvalidCard)
		}
		card, err = r.renderSplit(c, o)
	} else {
		card, err = r.renderCard(c, art, o)
	}
	if err != nil {
		return nil, err
	}
	cw, ch := cardPxW, cardPxH
	bx, by := bleedPx(cw, ch)
	out := image.NewRGBA(image.Rect(0, 0, cw+2*bx, ch+2*by))
	draw.Draw(out, out.Bounds(), image.Black, image.Point{}, draw.Src)
	draw.Draw(out, image.Rect(bx, by, bx+cw, by+ch), card, card.Bounds().Min, draw.Src)
	return out, nil
}

// renderCard draws one normal card (cardPxW x cardPxH, no bleed).
func (r *Renderer) renderCard(c Card, art image.Image, o options) (*image.RGBA, error) {
	if strings.TrimSpace(c.Name) == "" {
		return nil, fmt.Errorf("card has no name: %w", ErrInvalidCard)
	}
	if strings.TrimSpace(c.TypeLine) == "" {
		return nil, fmt.Errorf("card %q has no type line: %w", c.Name, ErrInvalidCard)
	}

	if err := c.Face.validate(); err != nil {
		return nil, fmt.Errorf("card %q: %w", c.Name, err)
	}
	if IsSaga(c.TypeLine) {
		return r.renderSaga(c, art, o)
	}

	spec, err := selectFrame(c)
	if err != nil {
		return nil, fmt.Errorf("card %q: %w", c.Name, err)
	}
	basicSym, isBasic := basicLandSymbol(c.TypeLine)
	text, err := buildTexts(c, o, spec, isBasic)
	if err != nil {
		return nil, fmt.Errorf("card %q: %w", c.Name, err)
	}
	var pwBody *pwCard
	if isPlaneswalker(c.TypeLine) {
		var err error
		if pwBody, err = buildPlaneswalker(c); err != nil {
			return nil, fmt.Errorf("card %q: %w", c.Name, err)
		}
	}

	layers := spec.layers()
	cw, ch := cardPxW, cardPxH
	frames := make([]*image.RGBA, len(layers))
	for i, l := range layers {
		if frames[i], err = r.a.frame(l.File, cw, ch); err != nil {
			return nil, fmt.Errorf("card %q: %w", c.Name, err)
		}
	}

	card := image.NewRGBA(image.Rect(0, 0, cw, ch))
	draw.Draw(card, card.Bounds(), image.Black, image.Point{}, draw.Src)
	drawArt(card, art, artBox.rect(cw, ch), o.artFill)

	for i, l := range layers {
		m, err := r.a.mask(l.Mask, cw, ch)
		if err != nil {
			return nil, fmt.Errorf("card %q: %w", c.Name, err)
		}
		compositeLayer(card, frames[i], m, l.RightHalf)
	}

	e, err := newEnv(r.a, cw, ch, o.modernTap)
	if err != nil {
		return nil, fmt.Errorf("card %q: %w", c.Name, err)
	}
	if pwBody != nil {
		// The shields are filled with the rules box texture: the frame image of the
		// (left) rules layer.
		shieldTex := frames[0]
		for i, l := range layers {
			if l.Mask == "rules" {
				shieldTex = frames[i]
				break
			}
		}
		if err := e.drawPlaneswalker(card, pwBody, shieldTex); err != nil {
			return nil, fmt.Errorf("card %q: %w", c.Name, err)
		}
	}
	if isBasic {
		if err := r.drawBasicSymbol(card, basicSym); err != nil {
			return nil, fmt.Errorf("card %q: %w", c.Name, err)
		}
	}
	costW, err := limitTitle(e, text, c.Face, strings.TrimSpace(c.ManaCost))
	if err != nil {
		return nil, fmt.Errorf("card %q: %w", c.Name, err)
	}
	if c.Face.hasMarker() {
		drawFaceMarker(card, c.Face, costW)
	}
	if c.Face.hasHint() {
		if err := e.drawFaceHint(card, c.Face); err != nil {
			return nil, fmt.Errorf("card %q: %w", c.Name, err)
		}
	}
	for _, t := range text {
		if err := e.drawField(card, t.style, t.paras); err != nil {
			return nil, fmt.Errorf("card %q: %w", c.Name, err)
		}
	}

	return card, nil
}

// drawBasicSymbol draws the big glyph of a basic land (the mana symbol without its
// circle) centered in the rules box: a light highlight shifted up/left, a dark shadow
// shifted down/right, then the glyph filled with the land's color.
func (r *Renderer) drawBasicSymbol(dst *image.RGBA, sym string) error {
	fill, ok := basicGlyphColors[sym]
	if !ok {
		return fmt.Errorf("no glyph color for symbol %q", sym)
	}
	m, err := r.a.glyph(sym, int(math.Round(basicGlyphFitW*cardPxW)), int(math.Round(basicGlyphFitH*cardPxH)))
	if err != nil {
		return err
	}
	b := rulesBox.px(cardPxW, cardPxH)
	x := int(math.Round(b.x + (b.w-float64(m.Rect.Dx()))/2))
	y := int(math.Round(b.y + (b.h-float64(m.Rect.Dy()))/2))
	off := int(math.Round(basicEmbossOffset * cardPxW))
	paint := func(dx, dy int, c color.NRGBA) {
		rc := image.Rect(x+dx, y+dy, x+dx+m.Rect.Dx(), y+dy+m.Rect.Dy())
		draw.DrawMask(dst, rc, image.NewUniform(c), image.Point{}, m, m.Rect.Min, draw.Over)
	}
	paint(-off, -off, color.NRGBA{0xff, 0xff, 0xff, basicHighlightAlpha})
	paint(off, off, color.NRGBA{0, 0, 0, basicShadowAlpha})
	paint(0, 0, fill)
	return nil
}

type fieldText struct {
	style fieldStyle
	paras []paragraph
}

var (
	white = color.NRGBA{0xff, 0xff, 0xff, 0xff}
	black = color.NRGBA{0, 0, 0, 0xff}
)

// hasPT reports whether the card draws a P/T box: both values are set (not blank).
func hasPT(c Card) bool {
	return strings.TrimSpace(c.Power) != "" && strings.TrimSpace(c.Toughness) != ""
}

// darkTextFrame reports whether WithDarkTextOnWhite applies to the frame letter: white
// ("w") and colorless non-artifact ("c"). Artifacts ("a") and lands ("l") are excluded.
func darkTextFrame(frame string) bool {
	return frame == "w" || frame == "c"
}

// buildTexts tokenizes every text field of the card. Doing this before any drawing
// makes unsupported input fail early.
func buildTexts(c Card, o options, spec frameSpec, basic bool) ([]fieldText, error) {
	// Light text with a shadow like the original frame, or black text without shadow on
	// white and colorless non-artifact frames when requested (see darkTextFrame).
	light := color.Color(white)
	shade := 1.0
	hybridDark := spec.FrameRight != "" && o.darkTextOnWhite && (spec.Frame == "w" || spec.FrameRight == "w")
	if o.darkTextOnWhite && spec.FrameRight == "" && darkTextFrame(spec.Frame) {
		light, shade = black, 0
	}
	saga := IsSaga(c.TypeLine)
	one := func(text string, italic bool) ([]paragraph, error) {
		segs, err := tokenizeInline(text, italic)
		if err != nil {
			return nil, err
		}
		return []paragraph{{Segs: segs}}, nil
	}
	var out []fieldText
	add := func(st fieldStyle, paras []paragraph) {
		st.shadowX *= shade
		st.shadowY *= shade
		if hybridDark && st.color == color.Color(white) &&
			overWhiteHalf(st, spec.Frame == "w", spec.FrameRight == "w") {
			st.color, st.shadowX, st.shadowY = black, 0, 0
		}
		out = append(out, fieldText{st, paras})
	}

	if cost := strings.TrimSpace(c.ManaCost); cost != "" {
		segs, err := parseManaCost(cost)
		if err != nil {
			return nil, err
		}
		mBox := manaBox
		if saga {
			mBox = sagaManaBox
		}
		add(fieldStyle{box: mBox, size: manaSize, font: fontPlantin, color: black,
			align: alignRight, oneLine: true}, []paragraph{{Segs: segs}})
	}

	title, err := one(curlyQuotes(c.Name), false)
	if err != nil {
		return nil, err
	}
	tBox := titleBox
	if c.Face.hasMarker() {
		tBox = faceTitleBox(c.Face)
	}
	if saga {
		tBox.y = sagaTitleY
	}
	add(fieldStyle{box: tBox, size: titleSize, font: fontGoudy, color: light,
		shadowX: 0.002, shadowY: 0.0015, oneLine: true}, title)

	typ, err := one(curlyQuotes(c.TypeLine), false)
	if err != nil {
		return nil, err
	}
	tyBox := typeBox
	if saga {
		tyBox = sagaTypeBox
	}
	add(fieldStyle{box: tyBox, size: typeSize, font: fontPlantin, color: light,
		shadowX: 0.002, shadowY: 0.0015, oneLine: true}, typ)

	// Basic lands show a big mana symbol (drawn by Render) instead of rules text;
	// planeswalker abilities are laid out by drawPlaneswalker, saga text by drawSaga.
	pw := isPlaneswalker(c.TypeLine)
	if !basic && !pw && !saga {
		rules, err := buildRulesParagraphs(c.OracleText, c.FlavorText)
		if err != nil {
			return nil, err
		}
		if len(rules) > 0 {
			rBox := rulesBox
			if c.Face.hasHint() {
				rBox = hintRulesBox()
			}
			add(fieldStyle{box: rBox, size: rulesSize, font: fontPlantin, color: black}, rules)
		}
	}

	// A planeswalker has no P/T; its starting loyalty is drawn by drawPlaneswalker on a
	// shield (black MPlantin numbers on a rules-texture plate, whatever the text color
	// option is).
	if !pw && hasPT(c) {
		pt, err := one(c.Power+"/"+c.Toughness, false)
		if err != nil {
			return nil, err
		}
		add(fieldStyle{box: ptBox, size: ptSize, font: fontPlantin, color: light,
			shadowX: 0.002, shadowY: 0.0015, align: alignCenter, oneLine: true}, pt)
	}

	// On a planeswalker with a starting loyalty shield the footer lines use a narrower
	// centered box that ends left of the shield.
	artBoxF, botBoxF := artistBox, bottomBox
	if pw && strings.TrimSpace(c.Loyalty) != "" {
		artBoxF, botBoxF = pwFooterBox(artistBox), pwFooterBox(bottomBox)
	}
	// On a creature saga the footer lines end left of the P/T box.
	if saga && !pw && hasPT(c) {
		artBoxF, botBoxF = sagaFooterBox(artistBox), sagaFooterBox(bottomBox)
	}

	if artist := strings.TrimSpace(c.Artist); artist != "" && !o.noArtistLine {
		p, err := one("Illus. "+artist, false)
		if err != nil {
			return nil, err
		}
		add(fieldStyle{box: artBoxF, size: artistSize, font: fontPlantin, color: light,
			shadowX: 0.0021, shadowY: 0.0015, align: alignCenter, oneLine: true}, p)
	}

	if !o.noBottomLine {
		line := strings.TrimSpace(c.BottomLine)
		if line == "" {
			line = DefaultBottomLine
		}
		p, err := one(line, false)
		if err != nil {
			return nil, err
		}
		add(fieldStyle{box: botBoxF, size: bottomSize, font: fontPlantin, color: light,
			shadowX: 0.0014, shadowY: 0.001, align: alignCenter, oneLine: true}, p)
	}
	return out, nil
}

// drawArt scales art to cover the art box (centered crop) or fills the box.
func drawArt(dst *image.RGBA, art image.Image, box image.Rectangle, fill color.Color) {
	if art == nil || art.Bounds().Empty() {
		if fill == nil {
			fill = color.NRGBA{0x30, 0x30, 0x30, 0xff}
		}
		draw.Draw(dst, box, image.NewUniform(fill), image.Point{}, draw.Src)
		return
	}
	sb := art.Bounds()
	crop := coverRect(sb.Dx(), sb.Dy(), box.Dx(), box.Dy()).Add(sb.Min)
	xdraw.CatmullRom.Scale(dst, box, art, crop, xdraw.Src, nil)
}

// compositeLayer draws src through the mask (alpha 0-255 per pixel) over dst. With
// rightHalf the mask fades in over the middle of the card (a soft stand-in for
// CardConjurer's maskRightHalf.png, which is not part of our assets).
func compositeLayer(dst, src *image.RGBA, mask []uint8, rightHalf bool) {
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	var ramp []uint8
	if rightHalf {
		ramp = rightHalfRamp(w)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			m := uint32(mask[y*w+x])
			if rightHalf {
				m = (m*uint32(ramp[x]) + 127) / 255
			}
			if m == 0 {
				continue
			}
			si := src.PixOffset(x, y)
			di := dst.PixOffset(x, y)
			sp := src.Pix[si : si+4 : si+4]
			dp := dst.Pix[di : di+4 : di+4]
			sa := (uint32(sp[3])*m + 127) / 255
			inv := 255 - sa
			for k := 0; k < 3; k++ {
				s := (uint32(sp[k])*m + 127) / 255
				dp[k] = uint8(min(255, s+(uint32(dp[k])*inv+127)/255))
			}
			dp[3] = 255
		}
	}
}

// rightHalfRamp returns per-column alpha: 0 left of 40% of the width, 255 right of 60%,
// linear in between.
func rightHalfRamp(w int) []uint8 {
	ramp := make([]uint8, w)
	lo, hi := 0.4*float64(w), 0.6*float64(w)
	for x := range ramp {
		t := (float64(x) + 0.5 - lo) / (hi - lo)
		t = max(0, min(1, t))
		ramp[x] = uint8(t*255 + 0.5)
	}
	return ramp
}

package render

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Sagas (Scryfall layout "saga", Saga faces of transform cards, creature sagas) use
// CardConjurer's retro saga frame (packOldSaga.js + versionSaga.js): a full-card frame
// PNG per color (assets/frames/saga/<w|u|b|r|g|m|l>.png) with a tall art window on the
// right, a text box on the left with a sword-shaped banner along its left edge, and plain
// stone below for the type line. The reminder text sits at the top of the text box; the
// chapter blocks follow, each with hexagon markers (one per chapter numeral, stacked)
// on the banner and a thin divider above it. Decisions: docs/design-renderer.md, "Sagas".

// Layout values (fractions of card width / height) from packOldSaga.js / versionSaga.js.
var (
	sagaArtBox      = fbox{0.5334, 0.1091, 0.3734, 0.722}
	sagaManaBox     = fbox{0.1067, 0.0562, 0.8174, 72.0 / 2100}
	sagaTypeBox     = fbox{0.1074, 0.8391, 0.7852, 0.0543}
	sagaReminderBox = fbox{0.1, 0.1043, 0.3667, 0.1772}
)

const (
	sagaTitleY = 0.0505 // title box y (the normal one is 0.0481)

	sagaReminderSize     = 0.0281 // reminder font size, fraction of H
	sagaReminderMinScale = 0.80   // the reminder shrinks to this share of its size, then its area grows
	sagaReminderGap      = 0.010  // gap (H) between a grown reminder and the first chapter

	// The banner's curve needs room: its right edge (measured from the saga frames, see
	// sagabanner_test.go) is left of x 0.08 above y 0.238, then runs right to x 0.1227 at
	// y 0.2857 and stays at x <= 0.1247 below. More exactly (last blade pixel at 1500 x
	// 2100): x 187 down to row 615, 183 from row 643 to row 1649 (a run of about one pixel per
	// 7 rows between), then a taper to the tip, x 136 at row 1734 (see sagaBladeEdge).
	// The reminder column starts at x 0.1 (150 px
	// at 1500), where the edge is at x 143 at y 0.2619 and at x 149 at y 0.2667. The
	// reminder keeps that column only when the whole block ends above this y; otherwise
	// the whole block uses the chapter text column (x 0.1447, 30 px clear of the banner).
	sagaBannerFreeY = 0.2667

	sagaChapterX      = 0.1447 // chapter text box
	sagaChapterW      = 0.32
	sagaChapterTop    = 0.2896 // first divider / block top
	sagaChapterBottom = 0.825  // end of the chapter area (CardConjurer: 0.2896 + 3 x 0.1786)
	sagaSize          = 0.0305 // chapter font size
	sagaTextGap       = 0.5    // minimum gap between chapter text and a divider, times font size

	sagaDividerRight = 0.4841 // right end of the dividers (726 px at 1500)
	sagaDividerH     = 0.0029

	// Chapter markers: hexagons 0.0787 W x 0.0629 H from x 0.05, stacked 0.0716 H apart.
	sagaMarkerX       = 0.05
	sagaMarkerW       = 0.0787
	sagaMarkerH       = 0.0629
	sagaMarkerStep    = 0.0716
	sagaNumeralSize   = 0.0324 // numeral font size (times the marker scale)
	sagaMinMarkerSc   = 0.75   // smallest marker scale before the text shrinks
	sagaMarkerScaleSt = 0.05

	// The marker texture is a patch of the frame's text box, copied to the place
	// drawShield samples its fill from (pwSrcX, pwSrcY).
	sagaTexSrcX, sagaTexSrcY = 0.28, 0.5
	sagaTexHalfW             = 100
	sagaTexHalfH             = 110
)

// IsSaga is the exported form of isSaga, shared with pkg/scryfall so both agree on
// what a Saga is.
func IsSaga(typeLine string) bool {
	_, sub, ok := strings.Cut(typeLine, "\u2014")
	return ok && slices.Contains(strings.Fields(sub), "Saga")
}

// selectSagaFrame picks the saga frame: one color -> that letter, two or more -> m, a
// land -> l (from the color identity, like the other frames). A colorless non-land saga
// gets the artifact frame a when its type line has Artifact, else the colorless frame c.
func selectSagaFrame(c Card) (frameSpec, error) {
	isLand := strings.Contains(c.TypeLine, "Land")
	src := c.Colors
	if isLand {
		src = c.ColorIdentity
	}
	colors, err := normalizeColors(src)
	if err != nil {
		return frameSpec{}, err
	}
	var f string
	switch {
	case isLand:
		f = "l"
	case len(colors) == 1:
		f = strings.ToLower(colors[0])
	case len(colors) >= 2:
		f = "m"
	case isArtifact(c.TypeLine):
		f = "a"
	default:
		f = "c"
	}
	return frameSpec{Frame: f, Pinline: f, Rules: f}, nil
}

// isArtifact reports whether the card types (the type line before the em dash) contain
// Artifact; a subtype named Artifact does not count.
func isArtifact(typeLine string) bool {
	types, _, _ := strings.Cut(typeLine, "\u2014")
	return slices.Contains(strings.Fields(types), "Artifact")
}

// sagaFooterBox narrows a centered footer line box so that it ends left of the P/T box of
// a creature saga (pwFooterGap away). A box that is narrow enough stays as it is.
func sagaFooterBox(b fbox) fbox {
	half := ptBox.x - pwFooterGap - 0.5
	if 2*half >= b.w {
		return b
	}
	b.x, b.w = 0.5-half, 2*half
	return b
}

// sagaRomanNumerals lists the chapter numerals; the index is the number.
var sagaRomanNumerals = []string{"", "I", "II", "III", "IV", "V", "VI", "VII", "VIII", "IX", "X"}

// sagaRomans maps the chapter numerals to their number.
var sagaRomans = func() map[string]int {
	m := map[string]int{}
	for i, s := range sagaRomanNumerals[1:] {
		m[s] = i + 1
	}
	return m
}()

// sagaRoman returns the roman numeral of n (1-10; other values as decimal).
func sagaRoman(n int) string {
	if n >= 1 && n < len(sagaRomanNumerals) {
		return sagaRomanNumerals[n]
	}
	return strconv.Itoa(n)
}

// sagaChapterRe matches a chapter line: roman numerals separated by commas, an em dash,
// then the chapter text.
var sagaChapterRe = regexp.MustCompile(`^([IVX]+(?:\s*,\s*[IVX]+)*)\s+\x{2014}\s+(\S.*)$`)

// sagaChapter is one chapter block of the Oracle text: its numerals (in the written
// order, e.g. I and III for "I, III — ...") and its text lines (the first line without
// the numerals, then any bullet lines that follow it).
type sagaChapter struct {
	Numerals []int
	Text     []string
}

// sagaText is the Oracle text of a saga split into its parts.
type sagaText struct {
	Reminder []string // lines before the first chapter (the lore counter reminder, Read ahead)
	Chapters []sagaChapter
	Extra    []string // other lines after the first chapter (keyword lines of creature sagas)
}

// parseSagaText splits Oracle text into reminder lines, chapters and extra lines. The
// chapter numerals come from the text, not from counting, so "I, III —" and "II, IV —"
// work. A "•" line right after a chapter belongs to that chapter. Text without any chapter
// line is ErrInvalidCard.
func parseSagaText(oracle string) (sagaText, error) {
	var st sagaText
	inChapter := false
	for _, line := range strings.Split(oracle, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if m := sagaChapterRe.FindStringSubmatch(line); m != nil {
			var nums []int
			valid := true
			for _, tok := range strings.Split(m[1], ",") {
				n, ok := sagaRomans[strings.TrimSpace(tok)]
				if !ok {
					valid = false
					break
				}
				nums = append(nums, n)
			}
			if valid {
				st.Chapters = append(st.Chapters, sagaChapter{Numerals: nums, Text: []string{m[2]}})
				inChapter = true
				continue
			}
		}
		switch {
		case len(st.Chapters) == 0:
			st.Reminder = append(st.Reminder, line)
		case inChapter && strings.HasPrefix(line, "\u2022"):
			last := &st.Chapters[len(st.Chapters)-1]
			last.Text = append(last.Text, line)
		default:
			inChapter = false
			st.Extra = append(st.Extra, line)
		}
	}
	if len(st.Chapters) == 0 {
		return sagaText{}, fmt.Errorf("saga text has no chapter lines: %w", ErrInvalidCard)
	}
	return st, nil
}

// sagaBlock is one block of the left column: a chapter (with its numerals) or the flavor
// text (no numerals).
type sagaBlock struct {
	numerals []string
	paras    []paragraph
}

// sagaBody is the tokenized text of a saga.
type sagaBody struct {
	// reminder holds the reminder lines, then the extra (keyword) lines, as paragraphs.
	reminder []paragraph
	blocks   []sagaBlock
}

// buildSaga parses and tokenizes the Oracle and flavor text of a saga.
func buildSaga(c Card) (*sagaBody, error) {
	st, err := parseSagaText(c.OracleText)
	if err != nil {
		return nil, err
	}
	paras := func(lines []string) ([]paragraph, error) {
		var out []paragraph
		for i, l := range lines {
			segs, err := tokenizeRulesParagraph(l)
			if err != nil {
				return nil, err
			}
			p := paragraph{Segs: segs}
			if i < len(lines)-1 {
				p.Gap = gapParagraph
			}
			out = append(out, p)
		}
		return out, nil
	}
	b := &sagaBody{}
	if b.reminder, err = paras(append(slices.Clone(st.Reminder), st.Extra...)); err != nil {
		return nil, err
	}
	for _, ch := range st.Chapters {
		blk := sagaBlock{}
		for _, n := range ch.Numerals {
			blk.numerals = append(blk.numerals, sagaRoman(n))
		}
		if blk.paras, err = paras(ch.Text); err != nil {
			return nil, err
		}
		b.blocks = append(b.blocks, blk)
	}
	if strings.TrimSpace(c.FlavorText) != "" {
		fl, err := buildRulesParagraphs("", c.FlavorText)
		if err != nil {
			return nil, err
		}
		b.blocks = append(b.blocks, sagaBlock{paras: fl})
	}
	return b, nil
}

// sagaPlan is the solved layout (pixels).
type sagaPlan struct {
	remSize float64 // reminder font size
	remLay  layoutResult
	remY    float64 // top of the first reminder line
	remX    float64 // left edge of the reminder lines

	size    float64 // shared chapter font size
	scale   float64 // marker scale (1 = normal)
	lays    []layoutResult
	heights []float64 // block heights (include the share of the free space)
	tops    []float64
}

// sagaStackH is the height a stack of n markers needs at a marker scale, in pixels: the
// marker step per marker, so neighboring stacks keep the gap that the markers of one
// stack have.
func sagaStackH(n int, scale, H float64) float64 {
	return float64(n) * sagaMarkerStep * scale * H
}

// sagaSolve lays out the reminder and the chapter blocks.
//
// Reminder: the size starts at sagaReminderSize and shrinks to at most
// sagaReminderMinScale of it to fit the reminder box. If it still overflows (a long Read
// ahead line plus keyword lines), the text keeps that size, starts at the top of the box
// and the chapter area starts below it (lower than sagaChapterTop).
//
// Chapters: one shared font size shrinks 1 px at a time. At each size the markers are
// tried at full size, then shrunk step by step down to sagaMinMarkerSc, before the text
// shrinks. A block is as tall as its text plus the divider gaps (sagaTextGap), or its marker stack if
// that is taller; the free space of the chapter area is shared equally among the blocks
// so the blocks fill the area down to sagaChapterBottom.
func (e *env) sagaSolve(b *sagaBody) (sagaPlan, error) {
	W, H := float64(e.w), float64(e.h)
	measure := e.measurer(fontPlantin)
	var plan sagaPlan
	areaTop := sagaChapterTop * H

	if len(b.reminder) > 0 {
		box := sagaReminderBox.px(e.w, e.h)
		base := sagaReminderSize * H
		// Two passes. First the wide reminder column (x 0.1): kept when the whole block,
		// centered in the box, ends above sagaBannerFreeY (above the banner's curve).
		// Otherwise the whole block is laid out in the chapter text column, which the
		// banner never reaches; the usual shrink and grow rules apply there.
		centered := func(l layoutResult, s float64) float64 { return box.y + (box.h-l.Height+s*0.15)/2 }
		wide := layoutParams{Width: box.w, FlavorUp: flavorUpFraction * H}
		sz, okWide := shrinkToFit(base, sagaReminderMinScale*base, 1, func(s float64) bool {
			wide.Size = s
			l := layoutText(b.reminder, wide, measure)
			return l.Fits && l.Height <= box.h && centered(l, s)+l.Height <= sagaBannerFreeY*H
		})
		colX := box.x
		lp := wide
		if !okWide {
			colX = sagaChapterX * W
			lp.Width = sagaChapterW * W
			// The ok result is ignored on purpose: when even the smallest size does not
			// fit, shrinkToFit returns that minimum size and the reminder area grows below.
			sz, _ = shrinkToFit(base, sagaReminderMinScale*base, 1, func(s float64) bool {
				lp.Size = s
				l := layoutText(b.reminder, lp, measure)
				return l.Fits && l.Height <= box.h
			})
		}
		lp.Size = sz
		lay := layoutText(b.reminder, lp, measure)
		if e.err != nil {
			return sagaPlan{}, e.err
		}
		if !lay.Fits {
			return sagaPlan{}, fmt.Errorf("saga reminder text: %w", ErrTextOverflow)
		}
		top := box.y
		if lay.Height <= box.h {
			top = centered(lay, sz)
		} else {
			areaTop = max(areaTop, box.y+lay.Height+sagaReminderGap*H)
		}
		plan.remSize, plan.remLay, plan.remX, plan.remY = sz, lay, colX, top
	}

	areaH := sagaChapterBottom*H - areaTop
	n := len(b.blocks)
	_, ok := shrinkToFit(sagaSize*H, minFontSize, 1, func(sz float64) bool {
		lays := make([]layoutResult, n)
		for i, blk := range b.blocks {
			lays[i] = layoutText(blk.paras, layoutParams{
				Width: sagaChapterW * W, Size: sz, FlavorUp: flavorUpFraction * H,
			}, measure)
			if !lays[i].Fits {
				return false
			}
		}
		for scale := 1.0; scale >= sagaMinMarkerSc-1e-9; scale -= sagaMarkerScaleSt {
			hs := make([]float64, n)
			sum := 0.0
			for i, blk := range b.blocks {
				// Keep sagaTextGap x size of clear space between the text and the
				// dividers on both sides; the text is drawn pwTextRaise x size lower.
				hs[i] = lays[i].Height + 2*(sagaTextGap+pwTextRaise)*sz
				if m := len(blk.numerals); m > 0 {
					hs[i] = max(hs[i], sagaStackH(m, scale, H))
				}
				sum += hs[i]
			}
			if sum > areaH+1e-9 {
				continue
			}
			extra := (areaH - sum) / float64(n)
			tops := make([]float64, n)
			y := areaTop
			for i := range hs {
				hs[i] += extra
				tops[i] = y
				y += hs[i]
			}
			plan.size, plan.scale, plan.lays, plan.heights, plan.tops = sz, scale, lays, hs, tops
			return true
		}
		return false
	})
	if e.err != nil {
		return sagaPlan{}, e.err
	}
	if !ok || areaH <= 0 {
		return sagaPlan{}, fmt.Errorf("saga chapters: %w", ErrTextOverflow)
	}
	return plan, nil
}

// Blade breakpoints (fractions of the card; pixels at 1500 x 2100 in brackets). The x
// values are the first pixel right of the blade's outer outline, measured by
// bannerRightEdges (sagabanner_test.go): 188 down to row ~607, a linear run to 184 at row
// 643 (passing 187 at row 616), 184 down to row 1649, then a linear taper to the tip, 137 at row 1734.
const (
	sagaBladeY0, sagaBladeX0 = 0.28900, 0.12533 // row 606.9, x 188 (the run passes 187 at row 616)
	sagaBladeY1, sagaBladeX1 = 0.30619, 0.12266 // row 643, x 184
	sagaBladeY2, sagaBladeX2 = 0.78524, 0.12266 // row 1649, x 184
	sagaBladeY3, sagaBladeX3 = 0.82571, 0.09133 // row 1734, x 137
)

// sagaBladeEdge returns where the saga frames' sword-shaped banner ends on the right at
// height y (fraction of H): the x (fraction of W) of the first pixel right of its
// outline. It never increases with y.
func sagaBladeEdge(y float64) float64 {
	lerp := func(y0, x0, y1, x1 float64) float64 { return x0 + (x1-x0)*(y-y0)/(y1-y0) }
	switch {
	case y <= sagaBladeY0:
		return sagaBladeX0
	case y < sagaBladeY1:
		return lerp(sagaBladeY0, sagaBladeX0, sagaBladeY1, sagaBladeX1)
	case y <= sagaBladeY2:
		return sagaBladeX1
	case y < sagaBladeY3:
		return lerp(sagaBladeY2, sagaBladeX2, sagaBladeY3, sagaBladeX3)
	}
	return sagaBladeX3
}

// sagaDividerX0 returns the left pixel of a divider covering rows top .. top+th-1: the
// first pixel right of the blade on all of them (the edge never increases downwards, so
// the top row decides; the loop keeps that independent of the curve's shape).
func sagaDividerX0(top, th, w, h int) int {
	edge := 0.0
	for y := top; y < top+th; y++ {
		edge = max(edge, sagaBladeEdge(float64(y)/float64(h)))
	}
	return int(math.Ceil(edge * float64(w)))
}

// drawLayout draws laid-out text in black; x is the left edge of the text box and top the
// top of the first line.
func (e *env) drawLayout(dst *image.RGBA, lay layoutResult, x, top, size float64) error {
	for _, ln := range lay.Lines {
		lineTop := top + ln.Y
		for _, it := range ln.Items {
			px := x + it.X
			switch it.Seg.Kind {
			case segWord:
				face := e.face(segFont(fontPlantin, it.Seg), size)
				drawString(dst, face, it.Seg.Text, px, lineTop+size*textFontHeightRatio, black)
			case segSymbol:
				if err := e.drawSymbol(dst, it.Seg.Symbol, px, lineTop, size); err != nil {
					return err
				}
			}
		}
	}
	return e.err
}

// sagaShieldTex returns the card-size texture for the chapter markers: a patch of the
// frame's text box placed where drawShield samples its fill. It depends only on the
// frame, so it is built once per frame stem and shared read-only.
func (a *assets) sagaShieldTex(stem string, frame *image.RGBA) *image.RGBA {
	tex, _ := a.sagaTex.get(stem, func() (*image.RGBA, error) { return buildSagaShieldTex(frame), nil })
	return tex
}

func buildSagaShieldTex(frame *image.RGBA) *image.RGBA {
	b := frame.Bounds()
	W, H := float64(b.Dx()), float64(b.Dy())
	tex := image.NewRGBA(b)
	cx, cy := int(math.Round(pwSrcX*W)), int(math.Round(pwSrcY*H))
	sx, sy := int(math.Round(sagaTexSrcX*W)), int(math.Round(sagaTexSrcY*H))
	dst := image.Rect(cx-sagaTexHalfW, cy-sagaTexHalfH, cx+sagaTexHalfW, cy+sagaTexHalfH)
	draw.Draw(tex, dst, frame, image.Pt(sx-sagaTexHalfW, sy-sagaTexHalfH), draw.Src)
	return tex
}

// drawSaga lays out and draws the reminder, the chapter blocks, the dividers and the
// chapter markers.
func (e *env) drawSaga(dst, tex *image.RGBA, b *sagaBody) error {
	plan, err := e.sagaSolve(b)
	if err != nil {
		return err
	}
	W, H := float64(e.w), float64(e.h)

	if len(b.reminder) > 0 {
		if err := e.drawLayout(dst, plan.remLay, plan.remX, plan.remY, plan.remSize); err != nil {
			return err
		}
	}

	// A divider above every block (the first one separates the reminder from the
	// chapters), drawn before the markers so the markers cover its left end.
	x1 := int(math.Round(sagaDividerRight * W))
	t := max(1, int(math.Round(sagaDividerH*H)))
	line := image.NewUniform(color.NRGBA{0x30, 0x2a, 0x22, 0x90})
	for _, top := range plan.tops {
		y := int(math.Round(top)) - t/2
		x0 := sagaDividerX0(y, t, e.w, e.h)
		draw.Draw(dst, image.Rect(x0, y, x1, y+t), line, image.Point{}, draw.Over)
	}

	shift := pwTextRaise * plan.size
	mx := (sagaMarkerX + sagaMarkerW/2) * W
	for i, blk := range b.blocks {
		lay := plan.lays[i]
		textTop := plan.tops[i] + shift + (plan.heights[i]-lay.Height)/2
		if err := e.drawLayout(dst, lay, sagaChapterX*W, textTop, plan.size); err != nil {
			return err
		}
		n := len(blk.numerals)
		cy := plan.tops[i] + shift + plan.heights[i]/2
		for j, num := range blk.numerals {
			y := cy + (float64(j)-float64(n-1)/2)*sagaMarkerStep*plan.scale*H
			w, h := sagaMarkerW*W*plan.scale, sagaMarkerH*H*plan.scale
			drawShieldScaled(dst, tex, pwShapeHex, mx, y, w, h, plan.scale)
			if err := e.drawCenteredText(dst, num, mx, y, pwShieldFill*w, sagaNumeralSize*H*plan.scale, black); err != nil {
				return err
			}
		}
	}
	return e.err
}

// renderSaga draws a saga card (1500 x 2100, no bleed): the art under the transparent
// window of the saga frame, the frame, the saga body, the DFC marker, then the title,
// mana cost, type line, P/T and footer like a normal card.
func (r *Renderer) renderSaga(c Card, art image.Image, o options) (*image.RGBA, error) {
	spec, err := selectFrame(c)
	if err != nil {
		return nil, fmt.Errorf("card %q: %w", c.Name, err)
	}
	text, err := buildTexts(c, o, spec, false)
	if err != nil {
		return nil, fmt.Errorf("card %q: %w", c.Name, err)
	}
	body, err := buildSaga(c)
	if err != nil {
		return nil, fmt.Errorf("card %q: %w", c.Name, err)
	}
	cw, ch := cardPxW, cardPxH
	frame, err := r.a.frame("saga/"+spec.Frame, cw, ch)
	if err != nil {
		return nil, fmt.Errorf("card %q: %w", c.Name, err)
	}

	card := image.NewRGBA(image.Rect(0, 0, cw, ch))
	draw.Draw(card, card.Bounds(), image.Black, image.Point{}, draw.Src)
	drawArt(card, art, sagaArtBox.rect(cw, ch), o.artFill)
	draw.Draw(card, card.Bounds(), frame, image.Point{}, draw.Over)

	e, err := newEnv(r.a, cw, ch, o.modernTap)
	if err != nil {
		return nil, fmt.Errorf("card %q: %w", c.Name, err)
	}
	if err := e.drawSaga(card, r.a.sagaShieldTex("saga/"+spec.Frame, frame), body); err != nil {
		return nil, fmt.Errorf("card %q: %w", c.Name, err)
	}
	costW, err := limitTitle(e, text, c.Face, strings.TrimSpace(c.ManaCost))
	if err != nil {
		return nil, fmt.Errorf("card %q: %w", c.Name, err)
	}
	if c.Face.hasMarker() {
		drawFaceMarkerDY(card, c.Face, costW, (sagaTitleY-titleBox.y)*float64(ch))
	}
	for _, t := range text {
		if err := e.drawField(card, t.style, t.paras); err != nil {
			return nil, fmt.Errorf("card %q: %w", c.Name, err)
		}
	}
	return card, nil
}

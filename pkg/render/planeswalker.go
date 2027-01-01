package render

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"regexp"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Planeswalkers (Scryfall layout "normal" with "Planeswalker" in the type line) keep the
// normal 7th edition frame; the rules box holds the loyalty abilities, each with a
// vector shield for its cost at the left edge of the rules box (about 11 px at 1500 wide
// from the left frame edge) and a thin divider line between
// abilities. The starting loyalty is drawn on a shield at the P/T box, slightly raised. The geometry
// is ported from CardConjurer's versionPlaneswalker.js / packPlaneswalkerSeventh.js;
// ability heights are computed from the text instead of being entered by hand. The
// shields themselves are drawn by us (pwshield.go) in a vintage style.

// Layout values (fractions of card width / height).
const (
	pwTop       = 0.6067          // first ability y (packPlaneswalkerSeventh.js)
	pwBottom    = 0.6067 + 0.2724 // bottom of the rules box
	pwTextX     = 0.18            // text x of an ability with a cost shield
	pwWideX     = 0.18 - 0.044    // text x of an ability without cost
	pwRight     = 0.128 + 0.744   // right edge: the rules box (CardConjurer: 0.88)
	pwSize      = rulesSize       // base font size
	pwGapMin    = 0.45            // minimum gap between blocks, times font size
	pwTextRaise = 0.075           // glyph centering shift of a block, times font size
	pwLineW     = 0.002           // divider thickness x card width (3 px)
	pwLineInset = 0.02            // divider inset from the rules box edges
	// pwMinBlockH is the minimum height of a costed block: the shield plus a small gap
	// (0.003 H, about 6 px), so neighboring shields never overlap. The text is centered
	// in a block that is taller than its text.
	pwMinBlockH = pwCostShieldH + 0.003
)

// isPlaneswalker reports whether the type line has Planeswalker among the words before
// the type separator (em dash); the subtype part does not count.
func isPlaneswalker(typeLine string) bool {
	left, _, _ := strings.Cut(typeLine, "\u2014")
	for _, w := range strings.Fields(left) {
		if w == "Planeswalker" {
			return true
		}
	}
	return false
}

// pwAbility is one Oracle line of a planeswalker. Cost is empty for static lines.
type pwAbility struct {
	Cost string // "+1", "\u22122", "0", "\u2212X": the minus is always U+2212
	Text string // the line without the cost prefix
}

var pwCostRe = regexp.MustCompile(`^((?:[+\-\x{2212}\x{2013}](?:\d+|X))|0)\s*:\s*`)

// parsePWAbilities splits Oracle text into abilities. A line starting with a loyalty
// cost ("+1: ", "\u22122: ", "0: ", "-X: ") becomes a costed ability; ASCII hyphen and en
// dash are accepted for the minus and normalized to U+2212. Other lines are static.
func parsePWAbilities(oracle string) []pwAbility {
	var out []pwAbility
	for _, line := range strings.Split(oracle, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if m := pwCostRe.FindStringSubmatch(line); m != nil {
			cost := m[1]
			if r := []rune(cost)[0]; r == '-' || r == '\u2013' {
				cost = "\u2212" + string([]rune(cost)[1:])
			}
			out = append(out, pwAbility{Cost: cost, Text: line[len(m[0]):]})
			continue
		}
		out = append(out, pwAbility{Text: line})
	}
	return out
}

// hasGlyph reports whether f has a glyph for r.
func hasGlyph(f *opentype.Font, r rune) bool {
	var b sfnt.Buffer
	idx, err := f.GlyphIndex(&b, r)
	return err == nil && idx != 0
}

// substMinus replaces U+2212 in s by the first of en dash and hyphen that f has, when f
// has no glyph for U+2212 itself.
func substMinus(f *opentype.Font, s string) string {
	if !strings.ContainsRune(s, '\u2212') || hasGlyph(f, '\u2212') {
		return s
	}
	for _, r := range []rune{'\u2013', '-'} {
		if hasGlyph(f, r) {
			return strings.ReplaceAll(s, "\u2212", string(r))
		}
	}
	return s
}

// pwCostText returns the text of a cost or loyalty value as drawn on a shield. MPlantin
// has a U+2212 glyph entry that draws nothing, so the en dash is used outright when the
// font has it; otherwise substMinus decides.
func pwCostText(f *opentype.Font, s string) string {
	if hasGlyph(f, '\u2013') {
		return strings.ReplaceAll(s, "\u2212", "\u2013")
	}
	return substMinus(f, s)
}

// pwBlock is one text block: an ability with an optional cost, or the flavor text.
type pwBlock struct {
	cost   string // cost for the shield; empty when none is drawn
	paras  []paragraph
	x, w   float64 // text box, fractions of the card width
	flavor bool
}

type pwCard struct {
	blocks  []pwBlock
	loyalty string // starting loyalty, trimmed; empty = no shield
	// bottom is the bottom of the ability area (fraction of H); 0 = pwBottom.
	bottom float64
}

// buildPlaneswalker tokenizes the abilities and flavor of a planeswalker.
func buildPlaneswalker(c Card) (*pwCard, error) {
	pc := &pwCard{loyalty: strings.TrimSpace(c.Loyalty)}
	if c.Face.hasHint() {
		pc.bottom = hintTextBottom()
	}
	for _, ab := range parsePWAbilities(c.OracleText) {
		b := pwBlock{x: pwWideX, w: pwRight - pwWideX}
		if ab.Cost != "" {
			b.cost = ab.Cost
			b.x, b.w = pwTextX, pwRight-pwTextX
		}
		segs, err := tokenizeRulesParagraph(ab.Text)
		if err != nil {
			return nil, err
		}
		b.paras = []paragraph{{Segs: segs}}
		pc.blocks = append(pc.blocks, b)
	}
	if strings.TrimSpace(c.FlavorText) != "" {
		paras, err := buildRulesParagraphs("", c.FlavorText)
		if err != nil {
			return nil, err
		}
		pc.blocks = append(pc.blocks, pwBlock{paras: paras, x: pwWideX, w: pwRight - pwWideX, flavor: true})
	}
	return pc, nil
}

// pwPlace distributes blocks of the given heights over a box: the free space is split
// evenly above, between and below the blocks; if that leaves less than minGap between
// blocks, the blocks are packed with minGap and centered. ok is false when the blocks do
// not fit even packed.
func pwPlace(heights []float64, boxTop, boxH, minGap float64) (tops []float64, ok bool) {
	n := len(heights)
	if n == 0 {
		return nil, true
	}
	sum := 0.0
	for _, h := range heights {
		sum += h
	}
	if sum+float64(n-1)*minGap > boxH+1e-9 {
		return nil, false
	}
	gap := (boxH - sum) / float64(n+1)
	y := boxTop + gap
	if gap < minGap {
		gap = minGap
		y = boxTop + (boxH-sum-float64(n-1)*gap)/2
	}
	tops = make([]float64, n)
	for i, h := range heights {
		tops[i] = y
		y += h + gap
	}
	return tops, true
}

// pwDividerYs returns the y of one divider line in the middle of the gap between each
// pair of neighboring blocks: len(tops)-1 lines, none above the first or below the last.
func pwDividerYs(tops, heights []float64) []float64 {
	var ys []float64
	for i := 0; i+1 < len(tops); i++ {
		ys = append(ys, (tops[i]+heights[i]+tops[i+1])/2)
	}
	return ys
}

// pwPlan is the solved planeswalker layout.
type pwPlan struct {
	size    float64 // shared font size
	scale   float64 // scale of the ability shields (1 = normal)
	lays    []layoutResult
	heights []float64 // block heights (text height, or larger in the spacious layout)
	tops    []float64
}

// pwMinShieldScale is the smallest scale ability shields shrink to before the text shrinks
// further; pwShieldScaleStep is the step.
const (
	pwMinShieldScale  = 0.75
	pwShieldScaleStep = 0.05
)

// pwCenterGap is the minimum gap between neighboring shields (fraction of H).
const pwCenterGap = pwMinBlockH - pwCostShieldH

// The spacious layout (every costed block at least shield height + gap tall) is preferred
// over the tighter layouts when its text size is at least pwSpaciousMinShare of the rules
// default size, or at least pwSpaciousNearBest of the best size the tighter layouts give.
// Only a card where the spacious layout would make the text much smaller than necessary
// (a long static paragraph with several one-line abilities, like Tibalt) gets the tighter
// layouts.
const (
	pwSpaciousMinShare = 0.85
	pwSpaciousNearBest = 0.90
)

// pwPreferSpacious reports whether the spacious layout (text size spSize) wins over the
// tighter layouts (best text size othSize, if othOK) on a card of height h pixels.
func pwPreferSpacious(spSize, othSize float64, othOK bool, h float64) bool {
	return !othOK || spSize >= pwSpaciousMinShare*pwSize*h || spSize >= pwSpaciousNearBest*othSize
}

// pwSearch finds the largest font size at which the spacious layout (spaciousMode: costed
// blocks at least pwMinBlockH tall) or one of the tighter layouts (text-height blocks with
// shield centers a shield height plus gap apart, at full size, then with shields shrunk down
// to pwMinShieldScale) fits. ok is false when no size fits.
func (e *env) pwSearch(pc *pwCard, spaciousMode bool) (plan pwPlan, ok bool) {
	W, H := float64(e.w), float64(e.h)
	measure := e.measurer(fontPlantin)
	bottom := pwBottom
	limitBottom := pwBottom * H
	if pc.bottom != 0 {
		bottom = pc.bottom
		limitBottom = hintDividerY() * H
	}
	limitBottom -= pwDropPx
	boxTop, boxH := pwTop*H, (bottom-pwTop)*H

	_, ok = shrinkToFit(pwSize*H, minFontSize, 1, func(sz float64) bool {
		res := make([]layoutResult, len(pc.blocks))
		hs := make([]float64, len(pc.blocks))
		spacious := make([]float64, len(pc.blocks))
		costed := make([]bool, len(pc.blocks))
		for i, b := range pc.blocks {
			res[i] = layoutText(b.paras, layoutParams{
				Width: b.w * W, Size: sz, FlavorUp: flavorUpFraction * H,
			}, measure)
			if !res[i].Fits {
				return false
			}
			hs[i] = res[i].Height
			spacious[i] = hs[i]
			if b.cost != "" {
				costed[i] = true
				spacious[i] = max(hs[i], pwMinBlockH*H)
			}
		}
		if spaciousMode {
			tops, fit := pwPlace(spacious, boxTop, boxH, pwGapMin*sz)
			if !fit {
				return false
			}
			sh := pwCostShieldH * H
			for i := range tops {
				if !costed[i] {
					continue
				}
				c := tops[i] + pwTextRaise*sz + spacious[i]/2
				if c-sh/2 < boxTop-1e-9 || c+sh/2 > limitBottom+1e-9 {
					return false
				}
			}
			plan = pwPlan{sz, 1, res, spacious, tops}
			return true
		}
		for scale := 1.0; scale >= pwMinShieldScale-1e-9; scale -= pwShieldScaleStep {
			sh := pwCostShieldH * scale * H
			tops, fit := pwPlaceCenters(hs, costed, boxTop, boxH, pwGapMin*sz, pwTextRaise*sz,
				sh+pwCenterGap*H, sh, limitBottom)
			if fit {
				plan = pwPlan{sz, scale, res, hs, tops}
				return true
			}
		}
		return false
	})
	return plan, ok
}

// pwSolve finds the shared font size and places the blocks: the spacious layout if its
// text is large enough or close to the best (pwPreferSpacious), else the tighter layouts,
// else (last resort) plain text-height blocks where shields may touch, and then
// ErrTextOverflow.
func (e *env) pwSolve(pc *pwCard) (pwPlan, error) {
	H := float64(e.h)
	spPlan, spOK := e.pwSearch(pc, true)
	if spOK && spPlan.size >= pwSpaciousMinShare*pwSize*H {
		// The tighter layouts cannot win: skip their search.
		return spPlan, e.err
	}
	othPlan, othOK := e.pwSearch(pc, false)
	if e.err != nil {
		return pwPlan{}, e.err
	}
	switch {
	case spOK && pwPreferSpacious(spPlan.size, othPlan.size, othOK, H):
		return spPlan, nil
	case othOK:
		return othPlan, nil
	}
	// Last resort: text-height blocks, shields may touch.
	sz, lays, heights, tops, err := e.pwSolvePlain(pc)
	if err != nil {
		return pwPlan{}, err
	}
	return pwPlan{sz, 1, lays, heights, tops}, nil
}

// pwPlaceCenters places blocks of the given text heights in the box so that the shields
// of costed blocks (centered on the block, moved down by shift) are at least dist apart
// and lie inside [boxTop, limitBottom] (shield height sh), with at least minGap between
// blocks. Free space is spread evenly above, between and below the blocks when that keeps
// the constraints.
func pwPlaceCenters(hs []float64, costed []bool, boxTop, boxH, minGap, shift, dist, sh, limitBottom float64) ([]float64, bool) {
	n := len(hs)
	if n == 0 {
		return nil, true
	}
	tops := make([]float64, n)
	y := boxTop
	prevCenter := math.Inf(-1)
	for i := range hs {
		t := y
		if costed[i] {
			t = max(t, boxTop+sh/2-shift-hs[i]/2, prevCenter+dist-shift-hs[i]/2)
		}
		tops[i] = t
		y = t + hs[i] + minGap
		if costed[i] {
			prevCenter = t + shift + hs[i]/2
		}
	}
	verify := func(ts []float64) bool {
		if ts[n-1]+hs[n-1] > boxTop+boxH+1e-9 {
			return false
		}
		for i := range ts {
			if !costed[i] {
				continue
			}
			c := ts[i] + shift + hs[i]/2
			if c-sh/2 < boxTop-1e-9 || c+sh/2 > limitBottom+1e-9 {
				return false
			}
		}
		return true
	}
	if !verify(tops) {
		return nil, false
	}
	slack := (boxTop + boxH - tops[n-1] - hs[n-1]) / float64(n+1)
	spread := make([]float64, n)
	for i := range tops {
		spread[i] = tops[i] + slack*float64(i+1)
	}
	if verify(spread) {
		return spread, true
	}
	return tops, true
}

// pwSolvePlain is the last-resort layout: text-height blocks, shields may touch.
func (e *env) pwSolvePlain(pc *pwCard) (size float64, lays []layoutResult, heights, tops []float64, err error) {
	W, H := float64(e.w), float64(e.h)
	measure := e.measurer(fontPlantin)
	bottom := pwBottom
	if pc.bottom != 0 {
		bottom = pc.bottom
	}
	boxTop, boxH := pwTop*H, (bottom-pwTop)*H

	layouts := func(size float64) ([]layoutResult, []float64) {
		res := make([]layoutResult, len(pc.blocks))
		hs := make([]float64, len(pc.blocks))
		for i, b := range pc.blocks {
			res[i] = layoutText(b.paras, layoutParams{
				Width: b.w * W, Size: size, FlavorUp: flavorUpFraction * H,
			}, measure)
			hs[i] = res[i].Height
		}
		return res, hs
	}
	size, ok := shrinkToFit(pwSize*H, minFontSize, 1, func(sz float64) bool {
		res, hs := layouts(sz)
		for _, r := range res {
			if !r.Fits {
				return false
			}
		}
		_, fit := pwPlace(hs, boxTop, boxH, pwGapMin*sz)
		return fit
	})
	if e.err != nil {
		return 0, nil, nil, nil, e.err
	}
	if !ok {
		return 0, nil, nil, nil, fmt.Errorf("planeswalker abilities: %w", ErrTextOverflow)
	}
	lays, heights = layouts(size)
	tops, _ = pwPlace(heights, boxTop, boxH, pwGapMin*size)
	return size, lays, heights, tops, nil
}

// drawPlaneswalker lays out and draws the ability blocks, the dividers, the cost shields
// and the starting loyalty. tex is the rules box texture of the card (the frame image of
// the rules layer at card size), which fills the shields.
func (e *env) drawPlaneswalker(dst *image.RGBA, pc *pwCard, tex *image.RGBA) error {
	W, H := float64(e.w), float64(e.h)
	plan, err := e.pwSolve(pc)
	if err != nil {
		return err
	}
	size, lays, heights, tops := plan.size, plan.lays, plan.heights, plan.tops
	shift := pwTextRaise * size

	drawDividers(dst, pwDividerYs(tops, heights), W, H)

	// The shield numbers are black without shadow on every frame, like the rules text.
	ink := color.Color(black)
	for i, b := range pc.blocks {
		bx := b.x * W
		for _, ln := range lays[i].Lines {
			lineTop := tops[i] + shift + (heights[i]-lays[i].Height)/2 + ln.Y
			for _, it := range ln.Items {
				x := bx + it.X
				switch it.Seg.Kind {
				case segWord:
					face := e.face(segFont(fontPlantin, it.Seg), size)
					drawString(dst, face, it.Seg.Text, x, lineTop+size*textFontHeightRatio, black)
				case segSymbol:
					if err := e.drawSymbol(dst, it.Seg.Symbol, x, lineTop, size); err != nil {
						return err
					}
				}
			}
		}
		if b.cost == "" {
			continue
		}
		cy := tops[i] + shift + heights[i]/2
		if err := e.drawCostShield(dst, tex, b.cost, cy, plan.scale, ink); err != nil {
			return err
		}
	}
	if pc.loyalty != "" {
		if err := e.drawLoyalty(dst, tex, pc.loyalty, ink); err != nil {
			return err
		}
	}
	return e.err
}

// drawCostShield draws the ability shield for cost, vertically centered on cy, with the
// cost centered on its face.
func (e *env) drawCostShield(dst, tex *image.RGBA, cost string, cy, scale float64, ink color.Color) error {
	W, H := float64(e.w), float64(e.h)
	w, h := pwCostShieldW*W*scale, pwCostShieldH*H*scale
	shape := pwShapeFor(cost)
	cx := pwCostX * W
	drawShieldScaled(dst, tex, shape, cx, cy, w, h, scale)
	fx, fy := pwFaceCenter(shape, cx, cy, h)
	return e.drawCenteredText(dst, pwCostText(e.fonts[fontPlantin], cost), fx, fy, pwShieldFill*w, pwCostSize*H*scale, ink)
}

// pwLoyaltyCenter is the center of the starting loyalty shield: the P/T box center,
// moved up by pwLoyaltyRaise of the card height.
func pwLoyaltyCenter(w, h int) (cx, cy float64) {
	return (ptBox.x + ptBox.w/2) * float64(w), (ptBox.y + ptBox.h/2 - pwLoyaltyRaise) * float64(h)
}

// pwFooterGap is the gap between the footer lines and the left edge of the loyalty shield
// (10 px at 1500 wide).
const pwFooterGap = 10.0 / cardPxW

// pwFooterBox narrows a footer line box (artist, bottom line) so that it stays centered on
// the card and its right edge ends pwFooterGap left of the starting-loyalty shield
// (outline included): x 0.1926, w 0.6148 for the 0.1 / 0.8 boxes. A box that is already
// narrower stays as it is.
func pwFooterBox(b fbox) fbox {
	right := ptBox.x + ptBox.w/2 - pwLoyaltyShieldW/2 - pwFooterGap
	half := right - 0.5
	if 2*half >= b.w {
		return b
	}
	b.x, b.w = 0.5-half, 2*half
	return b
}

// drawLoyalty draws the starting loyalty on a flat shield at the P/T box center, raised by
// pwLoyaltyRaise (see pwLoyaltyCenter).
func (e *env) drawLoyalty(dst, tex *image.RGBA, loyalty string, ink color.Color) error {
	W, H := float64(e.w), float64(e.h)
	cx, cy := pwLoyaltyCenter(e.w, e.h)
	w, h := pwLoyaltyShieldW*W, pwLoyaltyShieldH*H
	drawShield(dst, tex, pwShapeNeutral, cx, cy, w, h)
	fx, fy := pwFaceCenter(pwShapeNeutral, cx, cy, h)
	return e.drawCenteredText(dst, pwCostText(e.fonts[fontPlantin], loyalty), fx, fy, pwShieldFill*w, pwLoyaltySize*H, ink)
}

// drawCenteredText draws text so that the middle of its ink bounds (glyph bounds, not the
// advance width or a baseline offset) lies on (cx, cy). The size starts at startSize and
// shrinks while the ink is wider than maxW; the bounds are always measured at the size
// that is drawn.
func (e *env) drawCenteredText(dst *image.RGBA, text string, cx, cy, maxW, startSize float64, ink color.Color) error {
	size := startSize
	var bounds fixed.Rectangle26_6
	for {
		bounds, _ = font.BoundString(e.face(fontPlantin, size), text)
		if float64(bounds.Max.X-bounds.Min.X)/64 <= maxW || size-1 < minFontSize {
			break
		}
		size--
	}
	x := cx - float64(bounds.Min.X+bounds.Max.X)/128
	y := cy - float64(bounds.Min.Y+bounds.Max.Y)/128
	face := e.face(fontPlantin, size)
	drawString(dst, face, text, x, y, ink)
	return e.err
}

// drawDividers draws a thin dark line at each y, inset from the rules box edges.
func drawDividers(dst *image.RGBA, ys []float64, W, H float64) {
	x0 := int(math.Round((rulesBox.x + pwLineInset) * W))
	x1 := int(math.Round((rulesBox.x + rulesBox.w - pwLineInset) * W))
	t := max(1, int(math.Round(pwLineW*W)))
	src := image.NewUniform(color.NRGBA{0x30, 0x2a, 0x22, 0xc0})
	for _, mid := range ys {
		y := int(math.Round(mid)) - t/2
		draw.Draw(dst, image.Rect(x0, y, x1, y+t), src, image.Point{}, draw.Over)
	}
}

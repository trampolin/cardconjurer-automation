package render

// Pure text layout: word wrapping, paragraph gaps and shrink-to-fit. No fonts or images
// are used here; widths come from a measure function so the logic is unit-testable.

type segKind int

const (
	segWord segKind = iota
	segSpace
	segSymbol
)

// segment is one inline item: a word, a space or a mana/tap symbol.
type segment struct {
	Kind   segKind
	Text   string // word or space text
	Italic bool
	Symbol string // symbol file stem for segSymbol, e.g. "w", "t", "2w"
}

type gapKind int

const (
	gapNone      gapKind = iota
	gapParagraph         // CardConjurer {line}: extra 0.35 * size after the paragraph
	gapFlavor            // CardConjurer {oldflavor}: one blank line pulled up by flavorUp
)

type paragraph struct {
	Segs []segment
	Gap  gapKind // spacing after this paragraph
}

// measureFunc returns the advance width of a segment at the given font size.
type measureFunc func(seg segment, size float64) float64

type placed struct {
	Seg segment
	X   float64
	W   float64
}

type line struct {
	Items []placed
	Y     float64 // top of the line, relative to the text box
	Width float64 // width without trailing spaces
}

type layoutParams struct {
	Width     float64
	MaxHeight float64 // 0 = no height limit
	Size      float64
	NoWrap    bool    // one-line field: never wrap
	FlavorUp  float64 // pixels the flavor gap is pulled up
}

type layoutResult struct {
	Lines  []line
	Height float64 // sum of line pitches including paragraph gaps
	Fits   bool
}

// layoutText wraps paragraphs into lines (greedy, word by word like CardConjurer's
// writeText) and reports whether the result fits the box.
func layoutText(paras []paragraph, p layoutParams, measure measureFunc) layoutResult {
	res := layoutResult{Fits: true}
	y := 0.0
	for pi, para := range paras {
		var cur line
		x := 0.0
		flush := func(extra float64) {
			for n := len(cur.Items); n > 0 && cur.Items[n-1].Seg.Kind == segSpace; n-- {
				cur.Items = cur.Items[:n-1]
			}
			if n := len(cur.Items); n > 0 {
				last := cur.Items[n-1]
				cur.Width = last.X + last.W
			}
			cur.Y = y
			res.Lines = append(res.Lines, cur)
			y += p.Size + extra
			cur = line{}
			x = 0
		}
		for _, seg := range para.Segs {
			w := measure(seg, p.Size)
			if seg.Kind == segSpace {
				if len(cur.Items) == 0 {
					continue
				}
				cur.Items = append(cur.Items, placed{seg, x, w})
				x += w
				continue
			}
			if x+w > p.Width {
				if p.NoWrap || len(cur.Items) == 0 {
					res.Fits = false
				} else {
					flush(0)
				}
			}
			cur.Items = append(cur.Items, placed{seg, x, w})
			x += w
		}
		extra := 0.0
		if pi < len(paras)-1 {
			switch para.Gap {
			case gapParagraph:
				extra = 0.35 * p.Size
			case gapFlavor:
				extra = p.Size - p.FlavorUp
			}
		}
		flush(extra)
	}
	res.Height = y
	if p.MaxHeight > 0 && res.Height > p.MaxHeight {
		res.Fits = false
	}
	return res
}

// shrinkToFit tries sizes start, start-step, ... down to min and returns the first one
// for which fits reports true. ok is false when even min does not fit. A step <= 0 is
// treated as 1 so the loop always ends.
func shrinkToFit(start, min, step float64, fits func(size float64) bool) (size float64, ok bool) {
	if step <= 0 {
		step = 1
	}
	for s := start; s >= min; s -= step {
		if fits(s) {
			return s, true
		}
	}
	return min, false
}

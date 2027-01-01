package render

// Saga frame generator (opt-in, writes files only when a flag is set).
//
//	go test ./pkg/render -run TestGenerateSagaFrames -sagaframes-out=<dir>
//	go test ./pkg/render -run TestGenerateSagaFrames -sagaframes        (default dir below)
//
// Method: the artifact (a) and colorless (c) saga frames are composed from the normal
// 7th edition frame N of the same letter and the structure of the existing saga frames.
// The generated frames were approved and copied to assets/frames/saga/a.png and c.png on
// 2027-01-01; the test asserts that its output still equals those embedded files exactly,
// so later edits of this generator cannot silently drift from the shipped frames.
//
//  1. Structure mask S: pixels identical in all 7 saga frames (black border, outlines of
//     the boxes, gold banner edge, transparent art window). Copied from saga/w.
//  2. Stone: the saga stone equals N wherever N has stone (checked against the existing
//     frames). Where N has its art window or rules box instead (the gap between the saga
//     boxes, the strips above and below them) stone is patched from elsewhere in N with
//     soft cross-fades or mirrored continuation, so no hard seams remain.
//  3. Text box: the N rules box texture rotated 90 degrees, scaled to the box width and
//     mirror-extended in height; the bevel lighting is the per-side luminance profile
//     averaged over the existing saga frames (left side = bottom profile).
//  4. Art window bevel: stone (patched where needed) multiplied by the per-side
//     luminance profile of N's own art window bevel.
//  5. Banner: the flood-filled banner body of saga/l is recolored with a gradient map
//     built from the mean stone color of N; the outline and gold edge stay (mask S).
//  6. Optional previews render full cards with the new frame injected into a private
//     Renderer cache under "saga/w" (no production code changes).

import (
	"bytes"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

var (
	sagaFramesOut = flag.String("sagaframes-out", "", "directory for TestGenerateSagaFrames output")
	sagaFramesRun = flag.Bool("sagaframes", false, "run TestGenerateSagaFrames into the default directory")
)

// Saga frame geometry at 1500 x 2100, measured from saga/w.png.
var (
	sgTBInner  = image.Rect(120, 209, 720, 1765) // text box inside its 2 px outline
	sgRingOut  = image.Rect(781, 210, 1379, 1764)
	sgRingIn   = image.Rect(799, 228, 1361, 1746) // inner outline and transparent window
	sgBevelLen = 20                               // profile length of the text box bevel
)

// Normal frame geometry (a.png / c.png at 1500 x 2100); outer rectangles incl. outline.
var (
	nWin = image.Rect(159, 188, 1351, 1158)
	nBox = image.Rect(158, 1253, 1348, 1863)
)

const sgW, sgH = cardPxW, cardPxH

func sgLumXY(m *image.RGBA, x, y int) float64 { return lumAt(m.Pix[m.PixOffset(x, y):]) }

func sgClamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func sgClamp8(v float64) uint8 {
	return uint8(math.Max(0, math.Min(255, v+0.5)))
}

func sgSetRGB(m *image.RGBA, x, y int, r, g, b float64) {
	i := m.PixOffset(x, y)
	m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = sgClamp8(r), sgClamp8(g), sgClamp8(b), 255
}

func sgGetRGB(m *image.RGBA, x, y int) (float64, float64, float64) {
	i := m.PixOffset(x, y)
	return float64(m.Pix[i]), float64(m.Pix[i+1]), float64(m.Pix[i+2])
}

func sgCloneRGBA(m *image.RGBA) *image.RGBA {
	c := image.NewRGBA(m.Bounds())
	copy(c.Pix, m.Pix)
	return c
}

func sgSavePNG(t *testing.T, dir, name string, img image.Image) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func sgMaskImage(w, h int, in func(x, y int) uint8) *image.Gray {
	g := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			g.Pix[y*g.Stride+x] = in(x, y)
		}
	}
	return g
}

// patch blends src(x, y) over dst with alpha(x, y) for every pixel of area.
func sgPatch(dst, orig *image.RGBA, area image.Rectangle, alpha func(x, y int) float64, src func(x, y int) (int, int)) {
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			a := alpha(x, y)
			if a <= 0 {
				continue
			}
			sx, sy := src(x, y)
			r1, g1, b1 := sgGetRGB(dst, x, y)
			r2, g2, b2 := sgGetRGB(orig, sx, sy)
			sgSetRGB(dst, x, y, r1+(r2-r1)*a, g1+(g2-g1)*a, b1+(b2-b1)*a)
		}
	}
}

// sgRectAlpha is 1 inside r and ramps to 0 over fx / fy pixels outside it (0 = hard edge).
func sgRectAlpha(r image.Rectangle, fx, fy float64) func(x, y int) float64 {
	ramp := func(v, lo, hi int, f float64) float64 {
		d := 0
		if v < lo {
			d = lo - v
		} else if v >= hi {
			d = v - hi + 1
		}
		if d == 0 {
			return 1
		}
		if f <= 0 {
			return 0
		}
		return math.Max(0, 1-float64(d)/f)
	}
	return func(x, y int) float64 {
		return math.Min(ramp(x, r.Min.X, r.Max.X, fx), ramp(y, r.Min.Y, r.Max.Y, fy))
	}
}

// sgSideProfile averages the luminance of rows/columns at depth d = 0..n-1 from an edge,
// relative to the mean at depths 40..59 (the flat interior).
func sgSideProfile(m *image.RGBA, n int, at func(d, k int) (int, int), ks []int) []float64 {
	mean := func(d int) float64 {
		s := 0.0
		for _, k := range ks {
			x, y := at(d, k)
			s += sgLumXY(m, x, y)
		}
		return s / float64(len(ks))
	}
	ref := 0.0
	for d := 40; d < 60; d++ {
		ref += mean(d)
	}
	ref /= 20
	out := make([]float64, n)
	for d := range out {
		out[d] = mean(d) / ref
	}
	return out
}

func sgSeq(a, b int) []int {
	var s []int
	for i := a; i < b; i++ {
		s = append(s, i)
	}
	return s
}

// bevelProfiles: top, right, bottom, left.
type bevelProfiles [4][]float64

// sagaBevelProfiles averages the text box bevel profile of the given saga frames.
func sagaBevelProfiles(frames []*image.RGBA) bevelProfiles {
	var acc bevelProfiles
	for s := range acc {
		acc[s] = make([]float64, sgBevelLen)
	}
	for _, f := range frames {
		top := sgSideProfile(f, sgBevelLen, func(d, k int) (int, int) { return k, sgTBInner.Min.Y + d }, sgSeq(220, 690))
		right := sgSideProfile(f, sgBevelLen, func(d, k int) (int, int) { return sgTBInner.Max.X - 1 - d, k }, sgSeq(300, 1700))
		bottom := sgSideProfile(f, sgBevelLen, func(d, k int) (int, int) { return k, sgTBInner.Max.Y - 1 - d }, sgSeq(220, 690))
		for d := 0; d < sgBevelLen; d++ {
			acc[0][d] += top[d]
			acc[1][d] += right[d]
			acc[2][d] += bottom[d]
			acc[3][d] += bottom[d] // the left bevel is hidden by the banner: use the bottom one
		}
	}
	for s := range acc {
		for d := range acc[s] {
			acc[s][d] /= float64(len(frames))
		}
	}
	return acc
}

// nRingProfiles measures N's own art window bevel: ratio of the ring luminance at each
// depth to the stone just outside the window. The ring is taken from the ring band
// [outer+2 .. outer+2+ringT) of nWin (the outline is 2 px).
func nRingProfiles(n *image.RGBA, ringT int) bevelProfiles {
	var p bevelProfiles
	ref := func(at func(i, k int) (int, int), ks []int) float64 {
		s, c := 0.0, 0
		for i := 6; i < 40; i++ {
			for _, k := range ks {
				x, y := at(i, k)
				s += sgLumXY(n, x, y)
				c++
			}
		}
		return s / float64(c)
	}
	ring := func(at func(i, k int) (int, int), ks []int, outside func(i, k int) (int, int)) []float64 {
		r := ref(outside, ks)
		out := make([]float64, ringT)
		for d := range out {
			s := 0.0
			for _, k := range ks {
				x, y := at(d, k)
				s += sgLumXY(n, x, y)
			}
			out[d] = s / float64(len(ks)) / r
		}
		return out
	}
	w := nWin
	p[0] = ring(func(d, k int) (int, int) { return k, w.Min.Y + 2 + d }, sgSeq(400, 1100),
		func(i, k int) (int, int) { return k, w.Min.Y - i })
	p[1] = ring(func(d, k int) (int, int) { return w.Max.X - 3 - d, k }, sgSeq(300, 1000),
		func(i, k int) (int, int) { return w.Max.X + i, k })
	p[2] = ring(func(d, k int) (int, int) { return k, w.Max.Y - 3 - d }, sgSeq(400, 1100),
		func(i, k int) (int, int) { return k, w.Max.Y + i })
	p[3] = ring(func(d, k int) (int, int) { return w.Min.X + 2 + d, k }, sgSeq(300, 1000),
		func(i, k int) (int, int) { return w.Min.X - i, k })
	return p
}

// sgSideDepth returns the nearest side (0 top, 1 right, 2 bottom, 3 left) and the depth of
// (x, y) inside r.
func sgSideDepth(r image.Rectangle, x, y int) (int, int) {
	d := [4]int{y - r.Min.Y, r.Max.X - 1 - x, r.Max.Y - 1 - y, x - r.Min.X}
	side := 0
	for s := 1; s < 4; s++ {
		if d[s] < d[side] {
			side = s
		}
	}
	return side, d[side]
}

// texture90 samples the crop rotated 90 degrees clockwise, uniformly scaled by s and
// mirror-extended (ping-pong) along its long side.
func texture90(crop *image.RGBA, s float64, u, v int) (float64, float64, float64) {
	cb := crop.Bounds()
	cw, ch := float64(cb.Dx()), float64(cb.Dy())
	// rotated image: width ch, height cw; rotated(u, v) = crop(x = v, y = ch-1-u)
	fu, fv := float64(u)/s, float64(v)/s
	period := 2 * cw
	fv = math.Mod(fv, period)
	if fv >= cw {
		fv = period - 1 - fv
	}
	fu = math.Max(0, math.Min(ch-1, fu))
	sx, sy := fv, ch-1-fu
	x0, y0 := int(sx), int(sy)
	x1, y1 := min(x0+1, cb.Dx()-1), min(y0+1, cb.Dy()-1)
	tx, ty := sx-float64(x0), sy-float64(y0)
	var out [3]float64
	for k := 0; k < 3; k++ {
		c := func(x, y int) float64 { return float64(crop.Pix[crop.PixOffset(cb.Min.X+x, cb.Min.Y+y)+k]) }
		out[k] = (c(x0, y0)*(1-tx)+c(x1, y0)*tx)*(1-ty) + (c(x0, y1)*(1-tx)+c(x1, y1)*tx)*ty
	}
	return out[0], out[1], out[2]
}

type sagaGenInput struct {
	sagaFr   map[string]*image.RGBA
	structur []bool
	outline  []uint8 // buildOutlineMask
	body     []bool  // banner body pixels, set by buildSagaFrame
	pure     []bool  // body pixels with an all-body 5 x 5 neighborhood
	stoneEq  []uint8
	bevel    bevelProfiles
}

func sgFlood(seeds []image.Point, ok func(x, y int) bool) map[int]bool {
	seen := map[int]bool{}
	var q []image.Point
	for _, s := range seeds {
		if ok(s.X, s.Y) && !seen[s.Y*sgW+s.X] {
			seen[s.Y*sgW+s.X] = true
			q = append(q, s)
		}
	}
	for len(q) > 0 {
		p := q[len(q)-1]
		q = q[:len(q)-1]
		for _, d := range []image.Point{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
			n := p.Add(d)
			if n.X < 0 || n.Y < 0 || n.X >= sgW || n.Y >= sgH || seen[n.Y*sgW+n.X] || !ok(n.X, n.Y) {
				continue
			}
			seen[n.Y*sgW+n.X] = true
			q = append(q, n)
		}
	}
	return seen
}

// buildSagaFrame composes the saga frame for the normal frame n (a or c). It returns the
// frame and the banner pixel set.
func buildSagaFrame(in *sagaGenInput, n *image.RGBA) (*image.RGBA, map[int]bool) {
	R := sgCloneRGBA(n)

	// 1. Stone patches where N has its boxes.
	// Bottom strip: stone from 100 rows further down (source rows stay above N's bottom
	// border outline at y 2006), cross-faded into the real stone below N's rules box.
	sgPatch(R, n, image.Rect(60, 1766, 1440, 1896), func(x, y int) float64 {
		a := sgRectAlpha(image.Rect(118, 1766, 1381, 1896), 40, 0)(x, y)
		if y > 1872 {
			a *= math.Max(0, 1-float64(y-1872)/24)
		}
		return a
	}, func(x, y int) (int, int) { return x, y + 100 })
	// Gap column between the boxes: stone of the left band. Its top is covered by the
	// strip patch below, its sides by the box outlines, its bottom cross-fades into the
	// mirrored bottom strip.
	gap := image.Rect(722, 186, 780, 1810)
	sgPatch(R, n, gap, func(x, y int) float64 {
		if x < 722 || x >= 780 {
			return 0
		}
		switch {
		case y < 186:
			return 0
		case y < 1767:
			return 1
		case y < 1807:
			return 1 - float64(y-1766)/40
		}
		return 0
	}, func(x, y int) (int, int) { return x - 626, y })
	// Strip above the boxes (N's art window top bevel): stone of the band between N's
	// window and rules box.
	sgPatch(R, n, image.Rect(120, 150, 1400, 250), sgRectAlpha(image.Rect(152, 186, 1359, 208), 25, 25),
		func(x, y int) (int, int) { return x, y + 1009 })

	// 2. Art window bevel.
	ringT := 18
	ringP := nRingProfiles(n, ringT)
	ringSrc := func(side int, x, y int) (int, int) {
		switch side {
		case 3:
			return x + 580, y
		case 0:
			return x, y + 1009
		case 2:
			return x, y + 130
		}
		return x, y
	}
	for y := sgRingOut.Min.Y; y < sgRingOut.Max.Y; y++ {
		for x := sgRingOut.Min.X; x < sgRingOut.Max.X; x++ {
			if image.Pt(x, y).In(sgRingIn) {
				continue
			}
			side, d := sgSideDepth(sgRingOut, x, y)
			sx, sy := ringSrc(side, x, y)
			r, g, b := sgGetRGB(n, sx, sy)
			k := ringP[side][min(d, ringT-1)]
			sgSetRGB(R, x, y, r*k, g*k, b*k)
		}
	}

	// 3. Text box: rotated N rules box texture with the saga bevel lighting.
	crop := image.Rect(nBox.Min.X+34, nBox.Min.Y+34, nBox.Max.X-34, nBox.Max.Y-34)
	sub := n.SubImage(crop).(*image.RGBA)
	scale := float64(sgTBInner.Dx()) / float64(crop.Dy())
	for y := sgTBInner.Min.Y; y < sgTBInner.Max.Y; y++ {
		for x := sgTBInner.Min.X; x < sgTBInner.Max.X; x++ {
			r, g, b := texture90(sub, scale, x-sgTBInner.Min.X, y-sgTBInner.Min.Y)
			side, d := sgSideDepth(sgTBInner, x, y)
			k := 1.0
			if d < sgBevelLen {
				k = in.bevel[side][d]
				if k > 1 { // highlights saturate on light textures: keep them subtle
					k = 1 + (k-1)*0.4
				}
			}
			sgSetRGB(R, x, y, r*k, g*k, b*k)
		}
	}

	// 4. Banner: flood fill the body in saga/l and recolor it. Pure body pixels are
	// gradient-mapped by their luma. Pixels next to the gold edge are rebuilt as a soft
	// blend of the new body color and the source gold: the weight is the projection of the
	// source pixel onto the line between the gold and the nearest pure body pixel of the
	// same row, so the source's antialiasing carries over instead of a binary recolor.
	lf := in.sagaFr["l"]
	body := sgFlood([]image.Point{{130, 1000}, {100, 315}}, func(x, y int) bool {
		i := y*sgW + x
		return x < 200 && y > 190 && y < 1750 && !in.structur[i] && in.stoneEq[i] < 5
	})
	in.body = make([]bool, sgW*sgH)
	for i := range body {
		in.body[i] = true
	}
	var ls []float64
	for i := range body {
		ls = append(ls, sgLumXY(lf, i%sgW, i/sgW))
	}
	sort.Float64s(ls)
	lo, hi := ls[len(ls)*3/100], ls[len(ls)*97/100]
	var mr, mg, mb, cnt float64
	for y := 100; y < 180; y++ {
		for x := 200; x < 1300; x++ {
			r, g, b := sgGetRGB(n, x, y)
			mr, mg, mb, cnt = mr+r, mg+g, mb+b, cnt+1
		}
	}
	mr, mg, mb = mr/cnt, mg/cnt, mb/cnt
	stops := [3][3]float64{{mr * 0.38, mg * 0.38, mb * 0.38}, {mr * 0.75, mg * 0.75, mb * 0.75}, {mr * 1.3, mg * 1.3, mb * 1.3}}
	mapBody := func(l float64) [3]float64 {
		t := sgClamp01((l - lo) / (hi - lo))
		a, b, u := stops[0], stops[1], t*2
		if t >= 0.5 {
			a, b, u = stops[1], stops[2], (t-0.5)*2
		}
		return [3]float64{a[0] + (b[0]-a[0])*u, a[1] + (b[1]-a[1])*u, a[2] + (b[2]-a[2])*u}
	}
	// Pure body pixels: body pixels whose 5 x 5 neighborhood is all body.
	pure := make([]bool, sgW*sgH)
	for i := range body {
		x, y := i%sgW, i/sgW
		ok := true
		for dy := -2; dy <= 2 && ok; dy++ {
			for dx := -2; dx <= 2; dx++ {
				if xx, yy := x+dx, y+dy; xx < 0 || yy < 0 || xx >= sgW || yy >= sgH || !in.body[yy*sgW+xx] {
					ok = false
					break
				}
			}
		}
		pure[i] = ok
	}
	in.pure = pure
	// nearestInRow returns the x of the nearest pixel of the row that satisfies ok within
	// max px of x.
	nearestInRow := func(x, y, max int, ok func(x, y int) bool) (int, bool) {
		for d := 0; d <= max; d++ {
			for _, xx := range []int{x - d, x + d} {
				if xx >= 0 && xx < sgW && ok(xx, y) {
					return xx, true
				}
			}
		}
		return 0, false
	}
	for i := range body {
		x, y := i%sgW, i/sgW
		sr, sg, sb := sgGetRGB(lf, x, y)
		res := mapBody(sgLumXY(lf, x, y))
		if l := sgLumXY(lf, x, y); l < lo { // the black outline pixels that the source has inside the body
			k := sgClamp01(l / lo)
			res = [3]float64{res[0] * k, res[1] * k, res[2] * k}
		}
		if gx, okG := nearestInRow(x, y, 7, in.isGold); okG {
			if bx, by, okB := in.nearestPure(x, y, 14); okB {
				gr, gg, gb := sgGetRGB(lf, gx, y)
				br, bg, bb := sgGetRGB(lf, bx, by)
				d := [3]float64{br - gr, bg - gg, bb - gb}
				dd := d[0]*d[0] + d[1]*d[1] + d[2]*d[2]
				alpha := 1.0
				if dd >= 300 {
					alpha = sgClamp01(((sr-gr)*d[0] + (sg-gg)*d[1] + (sb-gb)*d[2]) / dd)
				}
				nb := mapBody(sgLumXY(lf, bx, by))
				res = [3]float64{alpha*nb[0] + (1-alpha)*gr, alpha*nb[1] + (1-alpha)*gg, alpha*nb[2] + (1-alpha)*gb}
			}
		}
		sgSetRGB(R, x, y, res[0], res[1], res[2])
	}

	// 5. Shared structure from saga/w.
	w := in.sagaFr["w"]
	for i, s := range in.structur {
		if s {
			x, y := i%sgW, i/sgW
			o := R.PixOffset(x, y)
			copy(R.Pix[o:o+4], w.Pix[o:o+4])
		}
	}
	// 6. Outline pass (applied last): see buildOutlineMask and applyOutline.
	applyOutline(R, in)
	return R, body
}

// isGold reports whether (x, y) is a pure gold pixel of the banner edge: shared by all
// frames, not part of the body, and golden (R well above B).
func (in *sagaGenInput) isGold(x, y int) bool {
	i := y*sgW + x
	if x >= 200 || y < 190 || y > 1750 || !in.structur[i] || in.body[i] || in.outline[i] != 0 {
		return false
	}
	p := in.sagaFr["l"].Pix[in.sagaFr["l"].PixOffset(x, y):]
	return int(p[0])-int(p[2]) >= 60
}

// nearestPure returns the nearest pure body pixel within r px.
func (in *sagaGenInput) nearestPure(x, y, r int) (int, int, bool) {
	best, bx, by := 1<<30, 0, 0
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			xx, yy := x+dx, y+dy
			if xx < 0 || yy < 0 || xx >= sgW || yy >= sgH || !in.pure[yy*sgW+xx] {
				continue
			}
			if d := dx*dx + dy*dy; d < best {
				best, bx, by = d, xx, yy
			}
		}
	}
	return bx, by, best < 1<<30
}

// nearestRegion returns the nearest pixel within 3 px that is not part of the outline
// mask (neither outline core nor fringe).
func (in *sagaGenInput) nearestRegion(x, y int) (int, int, bool) {
	best, bx, by := 1<<30, 0, 0
	for dy := -3; dy <= 3; dy++ {
		for dx := -3; dx <= 3; dx++ {
			xx, yy := x+dx, y+dy
			if xx < 0 || yy < 0 || xx >= sgW || yy >= sgH || in.outline[yy*sgW+xx] != 0 {
				continue
			}
			if d := dx*dx + dy*dy; d < best {
				best, bx, by = d, xx, yy
			}
		}
	}
	return bx, by, best < 1<<30
}

var sagaLetters = []string{"w", "u", "b", "r", "g", "m", "l"}

// buildOutlineMask marks the black outlines shared by the saga frames: 1 = dark (opaque,
// luma < outlineDark) in at least 5 of the 7 source frames and in saga/w (the light
// white frame, whose stone and bevels are never that dark; without this test the dark
// stone of the b/g/r/u frames makes bevel specks count as outline), 2 = the 1 px
// antialiasing fringe around those pixels. The structure mask alone misses outline
// pixels whose antialiasing differs by more than 2 between the color frames.
func buildOutlineMask(in *sagaGenInput) []uint8 {
	core := make([]uint8, sgW*sgH)
	for y := 0; y < sgH; y++ {
		for x := 0; x < sgW; x++ {
			if in.darkCount(x, y) >= 5 && isDark(in.sagaFr["w"], x, y) {
				core[y*sgW+x] = 1
			}
		}
	}
	mask := append([]uint8(nil), core...)
	for y := 1; y < sgH-1; y++ {
		for x := 1; x < sgW-1; x++ {
			if core[y*sgW+x] == 1 {
				continue
			}
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					if core[(y+dy)*sgW+x+dx] == 1 {
						mask[y*sgW+x] = 2
					}
				}
			}
		}
	}
	return mask
}

func (in *sagaGenInput) darkCount(x, y int) int {
	n := 0
	for _, c := range sagaLetters {
		if isDark(in.sagaFr[c], x, y) {
			n++
		}
	}
	return n
}

// applyOutline rebuilds the outline pixels from the neutral light source saga/w, so
// that the lines are as thin as in the reference and carry no tint of the colored
// sources. Each outline pixel becomes (1 - beta) times the color of the nearest region
// pixel, where beta is its blackness in saga/w relative to that region pixel in saga/w
// (1 = black, 0 = untouched region). Near-black core pixels are copied from saga/w.
// Core pixels are forced to stay dark (the assertion of the test).
func applyOutline(R *image.RGBA, in *sagaGenInput) {
	w := in.sagaFr["w"]
	for y := 0; y < sgH; y++ {
		for x := 0; x < sgW; x++ {
			k := in.outline[y*sgW+x]
			if k == 0 || in.body[y*sgW+x] {
				continue
			}
			o := R.PixOffset(x, y)
			wl := lumAt(w.Pix[o:])
			if k == 1 && wl <= 25 {
				copy(R.Pix[o:o+4], w.Pix[o:o+4])
				continue
			}
			qx, qy, ok := in.nearestRegion(x, y)
			if !ok {
				if k == 1 {
					copy(R.Pix[o:o+4], w.Pix[o:o+4])
				}
				continue
			}
			qo := R.PixOffset(qx, qy)
			wq := lumAt(w.Pix[qo:])
			if wq < 1 {
				continue
			}
			beta := sgClamp01(1 - wl/wq)
			for ch := 0; ch < 3; ch++ {
				R.Pix[o+ch] = sgClamp8(float64(R.Pix[qo+ch]) * (1 - beta))
			}
			R.Pix[o+3] = 255
			if l := lumAt(R.Pix[o:]); k == 1 && l >= outlineDark-2 {
				for ch := 0; ch < 3; ch++ {
					R.Pix[o+ch] = sgClamp8(float64(R.Pix[o+ch]) * (outlineDark - 3) / l)
				}
			}
		}
	}
}

// outlineViolations counts pixels that are outline (dark in >= 5 sources) but not dark
// in out.
func outlineViolations(out *image.RGBA, in *sagaGenInput) int {
	n := 0
	for y := 0; y < sgH; y++ {
		for x := 0; x < sgW; x++ {
			if in.outline[y*sgW+x] == 1 && !in.body[y*sgW+x] && !isDark(out, x, y) {
				n++
			}
		}
	}
	return n
}

// straightRun is a 2 px thick outline line; a gap is a position along it where neither
// pixel of the pair is dark.
type straightRun struct {
	name     string
	vertical bool
	at       int // first of the two pixel columns (vertical) or rows (horizontal)
	from, to int // run along the other axis, [from, to)
}

// sagaStraightRuns lists the straight outline runs of the text box and the art window.
func sagaStraightRuns() []straightRun {
	return []straightRun{
		{"textbox top", false, 207, 184, 720},
		{"textbox bottom", false, 1765, 184, 720},
		{"textbox right", true, 720, 210, 1765},
		{"window outer left", true, 779, 211, 1764},
		{"window outer right", true, 1379, 211, 1764},
		{"window inner left", true, 799, 230, 1744},
		{"window inner right", true, 1359, 230, 1744},
		{"window outer top", false, 208, 782, 1378},
		{"window outer bottom", false, 1764, 782, 1378},
		{"window inner top", false, 228, 802, 1358},
		{"window inner bottom", false, 1744, 802, 1358},
	}
}

// runGaps returns the positions along r where a pixel of the 2 px line is dark in the
// source saga/w but not in m (a hole in the line).
func runGaps(m, src *image.RGBA, r straightRun) []int {
	var gaps []int
	for p := r.from; p < r.to; p++ {
		for d := 0; d < 2; d++ {
			x, y := p, r.at+d
			if r.vertical {
				x, y = r.at+d, p
			}
			if isDark(src, x, y) && !isDark(m, x, y) {
				gaps = append(gaps, p)
				break
			}
		}
	}
	return gaps
}

// zoomCrops are the 150 x 150 regions written as 4x nearest-neighbour zoom images.
var zoomCrops = []struct {
	name string
	at   image.Point // top-left
}{
	{"tb-top-left", image.Pt(90, 180)},
	{"tb-top-right", image.Pt(600, 180)},
	{"tb-bottom-left", image.Pt(90, 1640)},
	{"tb-bottom-right", image.Pt(600, 1640)},
	{"tb-right-mid", image.Pt(640, 900)},
	{"banner-top", image.Pt(70, 520)},
	{"banner-curve", image.Pt(70, 300)},
	{"gold-mid", image.Pt(70, 900)},
	{"gold-mid-2", image.Pt(70, 1300)},
	{"banner-tip", image.Pt(60, 1580)},
	{"window-top-left", image.Pt(740, 190)},
	{"window-bottom-right", image.Pt(1270, 1640)},
}

func zoomCrop(m *image.RGBA, at image.Point) *image.RGBA {
	const size, k = 150, 4
	out := image.NewRGBA(image.Rect(0, 0, size*k, size*k))
	for y := 0; y < size*k; y++ {
		for x := 0; x < size*k; x++ {
			out.SetRGBA(x, y, m.RGBAAt(at.X+x/k, at.Y+y/k))
		}
	}
	return out
}

// logRowLuma reports, for the bottom stone strip (y 1772..2000, x 200..1300), the largest
// deviation of a row's mean luma from the mean of its 3 neighbors on each side, next to
// the same measure on untouched stone of the normal frame (y 95..182). A ghost line shows
// as a deviation well above the reference. The test fails when it is more than twice it.
func logRowLuma(t *testing.T, name string, out, n *image.RGBA) {
	dev := func(m *image.RGBA, y0, y1 int) (float64, int) {
		row := func(y int) float64 {
			s := 0.0
			for x := 200; x < 1300; x++ {
				s += sgLumXY(m, x, y)
			}
			return s / 1100
		}
		worst, at := 0.0, 0
		for y := y0 + 3; y < y1-3; y++ {
			nb := 0.0
			for d := 1; d <= 3; d++ {
				nb += row(y-d) + row(y+d)
			}
			if v := math.Abs(row(y) - nb/6); v > worst {
				worst, at = v, y
			}
		}
		return worst, at
	}
	wo, yo := dev(out, 1772, 2000)
	ws, ys := dev(n, 95, 182)
	t.Logf("row luma %s: bottom strip max deviation %.2f at y=%d; untouched stone (top strip) %.2f at y=%d", name, wo, yo, ws, ys)
	if wo > 2*ws {
		t.Errorf("row luma %s: ghost line at y=%d (deviation %.2f, untouched stone %.2f)", name, yo, wo, ws)
	}
	// Log the rows around the worst one.
	s := fmt.Sprintf("%s rows %d..:", name, yo-4)
	for y := yo - 4; y <= yo+4; y++ {
		v := 0.0
		for x := 200; x < 1300; x++ {
			v += sgLumXY(out, x, y)
		}
		s += fmt.Sprintf(" %.1f", v/1100)
	}
	t.Log(s)
}

// --- edge quality checks ---

func sgIsPink(r, g, b float64) bool { return r > g+15 && r > b+10 }

// sgChromaticity returns the color divided by its largest channel (hue and saturation
// without brightness, so a blend with black keeps it).
func sgChromaticity(r, g, b float64) [3]float64 {
	m := math.Max(r, math.Max(g, b))
	return [3]float64{r / m, g / m, b / m}
}

// fringeTintViolations checks the outline pixels that are not black (the fringe and the
// softer core pixels) against the region pixels next to them (outline mask 0, within
// 6 px). A pixel violates when its sgChromaticity is further than 0.16 from the
// sgChromaticity of every one of those region pixels (a tint that belongs to none of
// them, like the median of colored sources gave), or when it is pink while none of
// them is. Pixels darker than 40 are skipped (no meaningful hue). checked counts the
// examined pixels.
func fringeTintViolations(m *image.RGBA, in *sagaGenInput) (tint, pink, checked int) {
	for y := 0; y < sgH; y++ {
		for x := 0; x < sgW; x++ {
			i := y*sgW + x
			if in.outline[i] == 0 || in.body[i] {
				continue
			}
			r, g, b := sgGetRGB(m, x, y)
			if math.Max(r, math.Max(g, b)) < 40 {
				continue
			}
			pc := sgChromaticity(r, g, b)
			minD, anyPink, n := 9.0, false, 0
			for dy := -6; dy <= 6; dy++ {
				for dx := -6; dx <= 6; dx++ {
					xx, yy := x+dx, y+dy
					if xx < 0 || yy < 0 || xx >= sgW || yy >= sgH || in.outline[yy*sgW+xx] != 0 {
						continue
					}
					qr, qg, qb := sgGetRGB(m, xx, yy)
					if math.Max(qr, math.Max(qg, qb)) < 40 {
						continue
					}
					n++
					qc := sgChromaticity(qr, qg, qb)
					d := math.Sqrt((pc[0]-qc[0])*(pc[0]-qc[0]) + (pc[1]-qc[1])*(pc[1]-qc[1]) + (pc[2]-qc[2])*(pc[2]-qc[2]))
					minD = math.Min(minD, d)
					anyPink = anyPink || sgIsPink(qr, qg, qb)
				}
			}
			if n == 0 {
				continue
			}
			checked++
			if minD > 0.16 {
				tint++
			}
			if sgIsPink(r, g, b) && !anyPink {
				pink++
			}
		}
	}
	return
}

// seamViolations checks the body pixels next to the gold edge of the banner: each must
// lie within 14 (RGB distance) of the segment between the row's gold pixel and the
// nearest pure body pixel of the row, i.e. be a blend of the two region colors (no
// white halo, no tint). checked counts the examined pixels.
func seamViolations(m *image.RGBA, in *sagaGenInput) (bad, checked int) {
	near := func(x, y, max int, ok func(x, y int) bool) (int, bool) {
		for d := 0; d <= max; d++ {
			for _, xx := range []int{x - d, x + d} {
				if xx >= 0 && xx < sgW && ok(xx, y) {
					return xx, true
				}
			}
		}
		return 0, false
	}
	for y := 190; y < 1750; y++ {
		for x := 0; x < 200; x++ {
			i := y*sgW + x
			if !in.body[i] || in.pure[i] {
				continue
			}
			gx, okG := near(x, y, 7, in.isGold)
			bx, by, okB := in.nearestPure(x, y, 14)
			if !okG || !okB {
				continue
			}
			gr, gg, gb := sgGetRGB(m, gx, y)
			br, bg, bb := sgGetRGB(m, bx, by)
			pr, pg, pb := sgGetRGB(m, x, y)
			if 0.3*pr+0.6*pg+0.1*pb < 45 {
				continue // near-black: outline or groove, not a gold/body blend
			}
			d := [3]float64{br - gr, bg - gg, bb - gb}
			dd := d[0]*d[0] + d[1]*d[1] + d[2]*d[2]
			u := 0.0
			if dd > 0 {
				u = sgClamp01(((pr-gr)*d[0] + (pg-gg)*d[1] + (pb-gb)*d[2]) / dd)
			}
			cr, cg, cb := gr+u*d[0]-pr, gg+u*d[1]-pg, gb+u*d[2]-pb
			checked++
			if math.Sqrt(cr*cr+cg*cg+cb*cb) > 14 {
				bad++
			}
		}
	}
	return
}

// goldEdge describes a straight gold/body seam of the banner.
type goldEdge struct {
	name       string
	gold, body int // x of a pure gold pixel and of a pure body pixel
	y0, y1     int
	scanFrom   int // first x to scan, next to the gold
	scanDir    int // +1 or -1 towards the body
}

var goldEdges = []goldEdge{
	{"left gold edge", 85, 100, 640, 1540, 86, 1},
	{"right gold edge", 177, 160, 600, 1540, 176, -1},
}

// seamX returns, per row, the sub-pixel x where the body coverage crosses 0.5. The
// coverage is the projection of the pixel onto the line from the row's gold pixel to its
// body pixel. ok is false for rows without a crossing.
func seamX(m *image.RGBA, e goldEdge, y int) (float64, bool) {
	gr, gg, gb := sgGetRGB(m, e.gold, y)
	br, bg, bb := sgGetRGB(m, e.body, y)
	d := [3]float64{br - gr, bg - gg, bb - gb}
	dd := d[0]*d[0] + d[1]*d[1] + d[2]*d[2]
	if dd < 300 {
		return 0, false
	}
	cov := func(x int) float64 {
		r, g, b := sgGetRGB(m, x, y)
		return ((r-gr)*d[0] + (g-gg)*d[1] + (b-gb)*d[2]) / dd
	}
	prev := cov(e.scanFrom)
	for x := e.scanFrom + e.scanDir; x != e.body; x += e.scanDir {
		c := cov(x)
		if prev < 0.5 && c >= 0.5 {
			return float64(x-e.scanDir) + float64(e.scanDir)*(0.5-prev)/(c-prev), true
		}
		prev = c
	}
	return 0, false
}

// seamJumps returns the largest change of the seam x between adjacent rows and the
// number of rows where it exceeds 1 px, over both gold edges.
func seamJumps(m *image.RGBA) (maxJump float64, over int) {
	for _, e := range goldEdges {
		var last float64
		have := false
		for y := e.y0; y < e.y1; y++ {
			x, ok := seamX(m, e, y)
			if !ok {
				have = false
				continue
			}
			if have {
				j := math.Abs(x - last)
				maxJump = math.Max(maxJump, j)
				if j > 1 {
					over++
				}
			}
			last, have = x, true
		}
	}
	return
}

// weightDiff compares the number of black pixels (luma < 30) within 6 px of each
// straight outline run, sampled every 20 px along the run, between m and saga/w; it
// returns the largest difference.
func weightDiff(m, w *image.RGBA) int {
	worst := 0
	count := func(img *image.RGBA, r straightRun, p int) int {
		n := 0
		for d := -6; d <= 7; d++ {
			x, y := p, r.at+d
			if r.vertical {
				x, y = r.at+d, p
			}
			if lumAt(img.Pix[img.PixOffset(x, y):]) < 30 {
				n++
			}
		}
		return n
	}
	for _, r := range sagaStraightRuns() {
		for p := r.from + 10; p < r.to-10; p += 20 {
			d := count(m, r, p) - count(w, r, p)
			if d < 0 {
				d = -d
			}
			worst = max(worst, d)
		}
	}
	return worst
}

// reportEdgeChecks logs the edge quality numbers and, when assert is set, asserts them.
func reportEdgeChecks(t *testing.T, label string, m *image.RGBA, in *sagaGenInput, assert bool) {
	t.Helper()
	tint, pk, n := fringeTintViolations(m, in)
	sb, sn := seamViolations(m, in)
	mj, over := seamJumps(m)
	wd := weightDiff(m, in.sagaFr["w"])
	t.Logf("edge checks %s: fringe tint %d, pink %d (of %d fringe/soft pixels); seam blend violations %d (of %d); seam max jump %.2f px, rows >1 px: %d; outline weight max diff vs saga/w: %d",
		label, tint, pk, n, sb, sn, mj, over, wd)
	if !assert {
		return
	}
	if tint != 0 || pk != 0 {
		t.Errorf("%s: fringe hue check failed: %d tinted, %d pink pixels", label, tint, pk)
	}
	if sb != 0 {
		t.Errorf("%s: %d banner seam pixels are not a blend of gold and body", label, sb)
	}
	if mj > 1 {
		t.Errorf("%s: gold seam jumps %.2f px between rows", label, mj)
	}
	if wd > 1 {
		t.Errorf("%s: outline weight differs from saga/w by %d px", label, wd)
	}
}

// assertMatchesEmbedded fails when the generated frame differs from the approved frame
// embedded as assets/frames/saga/<letter>.png. The generated frame goes through a PNG
// round trip first, like the file it was copied from.
func assertMatchesEmbedded(t *testing.T, a *assets, letter string, gen *image.RGBA) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, gen); err != nil {
		t.Fatal(err)
	}
	dec, err := png.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	got := image.NewRGBA(dec.Bounds())
	draw.Draw(got, got.Bounds(), dec, dec.Bounds().Min, draw.Src)
	want, err := a.frame("saga/"+letter, cardPxW, cardPxH)
	if err != nil {
		t.Fatal(err)
	}
	if got.Bounds() != want.Bounds() {
		t.Fatalf("saga/%s: generated bounds %v, embedded %v", letter, got.Bounds(), want.Bounds())
	}
	// FMA on arm64 can round a channel differently from amd64: allow 1 per channel, but
	// no more than 0.01% of the pixels may differ at all.
	diff, worst := 0, 0
	for i := 0; i < len(got.Pix); i += 4 {
		px := false
		for k := 0; k < 4; k++ {
			d := int(got.Pix[i+k]) - int(want.Pix[i+k])
			if d < 0 {
				d = -d
			}
			worst = max(worst, d)
			px = px || d != 0
		}
		if px {
			diff++
		}
	}
	t.Logf("saga/%s: %d pixels differ from the embedded frame (largest channel difference %d)", letter, diff, worst)
	if worst > 1 {
		t.Errorf("saga/%s: a channel differs from the embedded approved frame by %d (allowed 1)", letter, worst)
	}
	if limit := len(got.Pix) / 4 / 10000; diff > limit {
		t.Errorf("saga/%s: %d pixels differ from the embedded approved frame (allowed %d)", letter, diff, limit)
	}
}

func TestGenerateSagaFrames(t *testing.T) {
	if *sagaFramesOut == "" && !*sagaFramesRun {
		t.Skip("set -sagaframes-out=<dir> or -sagaframes to generate the saga frames")
	}

	dir := *sagaFramesOut
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "sagaframes")
	}
	t.Logf("writing saga frame output to %s", dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	a := newAssets()
	load := func(s string) *image.RGBA {
		m, err := a.frame(s, cardPxW, cardPxH)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	letters := []string{"w", "u", "b", "r", "g", "m", "l"}
	in := &sagaGenInput{sagaFr: map[string]*image.RGBA{}}
	normal := map[string]*image.RGBA{}
	for _, c := range letters {
		in.sagaFr[c], normal[c] = load("saga/"+c), load(c)
	}

	// Observation 1: saga stone == normal stone (strips that are stone in both).
	strips := []image.Rectangle{image.Rect(100, 95, 1400, 180), image.Rect(100, 1885, 1400, 2000), image.Rect(1385, 240, 1410, 1700)}
	for _, c := range letters[:6] {
		for _, tol := range []int{0, 3} {
			n, eq := 0, 0
			for _, r := range strips {
				for y := r.Min.Y; y < r.Max.Y; y++ {
					for x := r.Min.X; x < r.Max.X; x++ {
						n++
						if pxClose(in.sagaFr[c], normal[c], x, y, tol) {
							eq++
						}
					}
				}
			}
			t.Logf("stone match %s tol %d: %.2f%%", c, tol, 100*float64(eq)/float64(n))
		}
	}

	// Masks.
	in.structur = make([]bool, sgW*sgH)
	in.stoneEq = make([]uint8, sgW*sgH)
	nS := 0
	for y := 0; y < sgH; y++ {
		for x := 0; x < sgW; x++ {
			same := true
			var cnt uint8
			for _, c := range letters {
				if !pxClose(in.sagaFr[c], in.sagaFr["w"], x, y, 2) {
					same = false
				}
				if pxClose(in.sagaFr[c], normal[c], x, y, 3) {
					cnt++
				}
			}
			in.structur[y*sgW+x] = same
			in.stoneEq[y*sgW+x] = cnt
			if same {
				nS++
			}
		}
	}
	t.Logf("structure mask: %.1f%% of the pixels", 100*float64(nS)/float64(sgW*sgH))

	var others []*image.RGBA
	for _, c := range []string{"u", "b", "r", "g", "m", "l"} {
		others = append(others, in.sagaFr[c])
	}
	in.bevel = sagaBevelProfiles(others)
	for s, name := range []string{"top", "right", "bottom", "left"} {
		t.Logf("saga bevel %s: %.2f", name, in.bevel[s])
	}

	// N geometry check.
	for _, c := range []string{"a", "c"} {
		n := load(c)
		col := func(x, y0, y1 int) string {
			s := fmt.Sprintf("%s col %d y %d..:", c, x, y0)
			for y := y0; y < y1; y++ {
				s += fmt.Sprintf(" %d", int(sgLumXY(n, x, y)))
			}
			return s
		}
		row := func(y, x0, x1 int) string {
			s := fmt.Sprintf("%s row %d x %d..:", c, y, x0)
			for x := x0; x < x1; x++ {
				s += fmt.Sprintf(" %d", int(sgLumXY(n, x, y)))
			}
			return s
		}
		t.Log(col(700, 183, 215))
		t.Log(col(700, 1150, 1165))
		t.Log(col(700, 1245, 1262))
		t.Log(col(700, 1855, 1870))
		t.Log(row(650, 148, 182))
		t.Log(row(650, 1338, 1360))
		t.Log(row(1500, 150, 170))
		t.Log(row(1500, 1338, 1352))
	}

	in.outline = buildOutlineMask(in)
	results := map[string]*image.RGBA{}
	for _, c := range []string{"a", "c"} {
		n := load(c)
		out, body := buildSagaFrame(in, n)
		if va := outlineViolations(out, in); va != 0 {
			t.Errorf("outline violations %s: %d outline pixels are not dark", c, va)
		}
		for _, r := range sagaStraightRuns() {
			if ga := runGaps(out, in.sagaFr["w"], r); len(ga) > 0 {
				t.Errorf("%s: %s has gaps at %v", c, r.name, ga)
			}
		}
		for _, z := range zoomCrops {
			sgSavePNG(t, dir, "zoom-"+c+"-"+z.name+".png", zoomCrop(out, z.at))
			if c == "a" {
				sgSavePNG(t, dir, "zoom-ref-"+z.name+".png", zoomCrop(in.sagaFr["w"], z.at))
				sgSavePNG(t, dir, "zoom-refl-"+z.name+".png", zoomCrop(in.sagaFr["l"], z.at))
			}
		}
		reportEdgeChecks(t, c, out, in, true)
		assertMatchesEmbedded(t, a, c, out)
		if c == "a" {
			reportEdgeChecks(t, "l (reference)", in.sagaFr["l"], in, false)
			reportEdgeChecks(t, "w (reference)", in.sagaFr["w"], in, false)
			sgSavePNG(t, dir, "mask-outline.png", sgMaskImage(sgW, sgH, func(x, y int) uint8 { return in.outline[y*sgW+x] * 120 }))
		}
		results[c] = out
		logRowLuma(t, c, out, n)
		sgSavePNG(t, dir, c+".png", out)
		if c == "a" {
			sgSavePNG(t, dir, "mask-banner.png", sgMaskImage(sgW, sgH, func(x, y int) uint8 {
				if body[y*sgW+x] {
					return 255
				}
				return 0
			}))
			sgSavePNG(t, dir, "mask-structure.png", sgMaskImage(sgW, sgH, func(x, y int) uint8 {
				if in.structur[y*sgW+x] {
					return 255
				}
				return 0
			}))
			sgSavePNG(t, dir, "mask-stone.png", sgMaskImage(sgW, sgH, func(x, y int) uint8 {
				p := image.Pt(x, y)
				switch {
				case in.structur[y*sgW+x]:
					return 0
				case p.In(sgTBInner) || (p.In(sgRingOut) && !p.In(sgRingIn)) || body[y*sgW+x]:
					return 60
				case in.stoneEq[y*sgW+x] >= 5:
					return 255 // stone taken directly from the normal frame
				}
				return 160 // patched stone
			}))
			sgSavePNG(t, dir, "mask-textbox.png", sgMaskImage(sgW, sgH, func(x, y int) uint8 {
				if image.Pt(x, y).In(sgTBInner) {
					return 255
				}
				return 0
			}))
			sgSavePNG(t, dir, "mask-bevel.png", sgMaskImage(sgW, sgH, func(x, y int) uint8 {
				p := image.Pt(x, y)
				if p.In(sgTBInner) {
					if _, d := sgSideDepth(sgTBInner, x, y); d < sgBevelLen {
						return 255
					}
				}
				if p.In(sgRingOut) && !p.In(sgRingIn) {
					return 160
				}
				return 0
			}))
		}
	}

	// Previews: the new frame is injected into a private Renderer cache under "saga/w";
	// the cards get the white color so that the normal code path picks that frame.
	preview := func(name string, frame *image.RGBA, card Card) {
		r := New()
		if _, err := r.a.frames.get(frameKey{"saga/w", cardPxW, cardPxH}, func() (*image.RGBA, error) { return frame, nil }); err != nil {
			t.Fatal(err)
		}
		card.Colors = []string{"W"}
		img, err := r.Render(card, portraitArt())
		if err != nil {
			t.Fatalf("preview %s: %v", name, err)
		}
		sgSavePNG(t, dir, name, img)
	}
	preview("preview-greatest-show.png", results["a"], sagaGreatestShow)
	preview("preview-bahamut.png", results["c"], sagaBahamut)

	// Side-by-side overview at reduced size.
	names := []*image.RGBA{in.sagaFr["w"], load("a"), results["a"], load("c"), results["c"]}
	const tw, th = 500, 700
	sheet := image.NewRGBA(image.Rect(0, 0, tw*len(names), th))
	for i, m := range names {
		for y := 0; y < th; y++ {
			for x := 0; x < tw; x++ {
				var r, g, b, n float64
				for dy := 0; dy < 3; dy++ {
					for dx := 0; dx < 3; dx++ {
						px := m.RGBAAt(x*3+dx, y*3+dy)
						r, g, b, n = r+float64(px.R), g+float64(px.G), b+float64(px.B), n+1
					}
				}
				sheet.SetRGBA(i*tw+x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(b / n), 255})
			}
		}
	}
	sgSavePNG(t, dir, "overview.png", sheet)
}

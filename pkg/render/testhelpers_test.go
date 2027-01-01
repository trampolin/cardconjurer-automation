package render

import "image"

// Pixel helpers shared by the saga frame tests (the banner measurement and the opt-in
// frame generator).

// outlineDark is the luma below which an opaque pixel counts as outline.
const outlineDark = 90

// lumAt returns the luma of the RGBA pixel at the start of p.
func lumAt(p []uint8) float64 { return 0.3*float64(p[0]) + 0.6*float64(p[1]) + 0.1*float64(p[2]) }

// isDark reports whether the pixel at (x, y) is opaque and darker than outlineDark.
func isDark(m *image.RGBA, x, y int) bool {
	i := m.PixOffset(x, y)
	return m.Pix[i+3] == 255 && lumAt(m.Pix[i:]) < outlineDark
}

// pxClose reports whether every channel of a and b at (x, y) differs by at most tol.
func pxClose(a, b *image.RGBA, x, y, tol int) bool {
	i := a.PixOffset(x, y)
	for k := 0; k < 4; k++ {
		d := int(a.Pix[i+k]) - int(b.Pix[i+k])
		if d < -tol || d > tol {
			return false
		}
	}
	return true
}

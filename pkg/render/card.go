// Package render draws Magic: The Gathering cards in the 7th edition frame, offline and
// deterministically, and returns the image with MPC print bleed.
//
// The layout follows CardConjurer's "Seventh" frame pack (packSeventh.js). Frames, masks,
// symbols and fonts are embedded; no network or browser is needed.
package render

import (
	"errors"
	"image/color"
)

var (
	// ErrUnsupported is returned (wrapped) for cards or card text the renderer cannot draw
	// yet, for example an unknown mana symbol.
	ErrUnsupported = errors.New("render: unsupported card")
	// ErrInvalidCard is returned (wrapped) when required card fields are missing.
	ErrInvalidCard = errors.New("render: invalid card")
	// ErrTextOverflow is returned (wrapped) when a text field does not fit its box even at
	// the smallest font size.
	ErrTextOverflow = errors.New("render: text does not fit")
)

// DefaultBottomLine is printed on the second bottom line (where the original frame has
// the Wizards of the Coast copyright) when Card.BottomLine is empty.
const DefaultBottomLine = "Proxy - not for sale"

// Card is the data needed to draw a normal single-faced card. The field values follow
// Scryfall's wording (mana cost "{3}{W}{W}", Oracle text with "\n" between abilities).
type Card struct {
	Name       string
	ManaCost   string // Scryfall form, e.g. "{3}{W}{W}"; empty for lands
	TypeLine   string // e.g. "Creature — Elf Druid"
	OracleText string // abilities separated by "\n", symbols like "{T}"
	FlavorText string
	Power      string
	Toughness  string
	// Colors are the card colors (W, U, B, R, G). Used for non-land frames.
	Colors []string
	// ColorIdentity is used instead of Colors to pick the frame of lands.
	ColorIdentity []string
	Artist        string
	// BottomLine is the second line at the bottom of the card. Empty means
	// DefaultBottomLine.
	BottomLine string
}

type options struct {
	noBottomLine    bool
	artFill         color.Color
	darkTextOnWhite bool
	modernTap       bool
	oldBasicSymbol  bool
}

// Option customizes Render.
type Option func(*options)

// WithoutBottomLine omits the second bottom line (the artist line is still drawn).
func WithoutBottomLine() Option {
	return func(o *options) { o.noBottomLine = true }
}

// WithArtFill sets the color of the art box when no art is given (default: dark gray).
// A nil color is ignored.
func WithArtFill(c color.Color) Option {
	return func(o *options) {
		if c != nil {
			o.artFill = c
		}
	}
}

// WithDarkTextOnWhite draws title, type line, power/toughness, artist and bottom line in
// black (without shadow) on white frames. The original 7th edition frame uses white text
// there, which is hard to read in print. Other frames are not affected; lands are
// excluded too (only the white frame letter "w" is changed).
func WithDarkTextOnWhite() Option {
	return func(o *options) { o.darkTextOnWhite = true }
}

// WithModernTapSymbol draws {T} with the modern tap symbol instead of the old-style one
// (the default).
func WithModernTapSymbol() Option {
	return func(o *options) { o.modernTap = true }
}

// WithOldBasicLandSymbol draws the big mana symbol of basic lands in the old style
// (symbols/old) instead of the modern one (the default). {C} (Wastes) has no old style
// and stays modern.
func WithOldBasicLandSymbol() Option {
	return func(o *options) { o.oldBasicSymbol = true }
}

// Package render draws Magic: The Gathering cards in the 7th edition frame, offline and
// deterministically, and returns the image with MPC print bleed.
//
// The layout follows CardConjurer's "Seventh" frame pack (packSeventh.js). Frames, masks,
// symbols and fonts are embedded; no network or browser is needed.
package render

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"strings"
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
	// Loyalty is the starting loyalty of a planeswalker ("3", "X"); ignored for other
	// cards.
	Loyalty string
	// Colors are the card colors (W, U, B, R, G). Used for non-land frames.
	Colors []string
	// ColorIdentity is used instead of Colors to pick the frame of lands.
	ColorIdentity []string
	Artist        string
	// BottomLine is the second line at the bottom of the card. Empty means
	// DefaultBottomLine.
	BottomLine string
	// Face describes a face of a double-faced card. The zero value is a normal
	// single-faced card.
	Face Face
	// Halves makes this a split card (Scryfall layout "split", also fuse cards and
	// Rooms): exactly two halves, the first one drawn at the bottom of the portrait
	// image and the second one at the top, both turned 90 degrees counter-clockwise. Each
	// half is a complete small card (own frame from the colors of its mana cost, see
	// splitHalfColors). Only Halves and BottomLine of the outer card are used (Name only
	// in error messages); the outer Face must be zero. The bottom line is the outer
	// BottomLine (a half's own BottomLine is ignored), drawn once, on the second half. A
	// half's Colors are the fallback when its mana cost has no colored symbol. Halves
	// must not have Halves or a Face themselves. Render returns ErrInvalidCard if the
	// art argument is not nil: art comes from WithSplitArt.
	Halves []Card
}

// FaceKind is the kind of double-faced card a face belongs to.
type FaceKind int

const (
	// FaceNone is a single-faced card.
	FaceNone FaceKind = iota
	// FaceTransform is a face of a transforming double-faced card (Scryfall layout
	// "transform"). The title gets the retro marker, a small grey triangle: pointing up
	// directly left of the title on the front, pointing down at the right end of the title
	// bar on the back (left of the mana cost, if any). With Face.DayNight the marker is a
	// grey sun (front) or crescent moon (back) left of the title instead.
	FaceTransform
	// FaceModal is a face of a modal double-faced card (layout "modal_dfc"): the title
	// gets a grey equilateral triangle, pointing right on the front and left on the back,
	// left of the title, and the rules box ends with a hint line naming the other face.
	FaceModal
)

// Face marks a card as one face of a double-faced card. Each face is rendered as its own
// normal card. Render returns ErrInvalidCard for Back or other-face data on FaceNone,
// for a FaceModal face without OtherTypeLine, and for an unknown Kind.
type Face struct {
	Kind FaceKind
	// Back is true for the back face.
	Back bool
	// DayNight selects the day/night marker (grey sun on the front, crescent moon on the
	// back, both left of the title) of werewolf cards instead of the retro triangle. Only
	// valid with FaceTransform.
	DayNight bool
	// OtherTypeLine and OtherManaCost describe the other face (Scryfall wording); used
	// for the hint line of FaceModal faces. OtherManaCost may be empty.
	OtherTypeLine string
	OtherManaCost string
}

// validate checks the combination of fields.
func (f Face) validate() error {
	switch f.Kind {
	case FaceNone:
		if f.Back || f.DayNight || f.OtherTypeLine != "" || f.OtherManaCost != "" {
			return fmt.Errorf("face data on a single-faced card: %w", ErrInvalidCard)
		}
	case FaceTransform:
	case FaceModal:
		if f.DayNight {
			return fmt.Errorf("day/night marker on a modal face: %w", ErrInvalidCard)
		}
		if strings.TrimSpace(f.OtherTypeLine) == "" {
			return fmt.Errorf("modal face without the other face's type line: %w", ErrInvalidCard)
		}
	default:
		return fmt.Errorf("unknown face kind %d: %w", f.Kind, ErrInvalidCard)
	}
	return nil
}

type options struct {
	noBottomLine    bool
	noArtistLine    bool
	artFill         color.Color
	darkTextOnWhite bool
	modernTap       bool
	splitArt        [2]image.Image
}

// WithSplitArt sets the art of the two halves of a split card (Card.Halves); nil means
// the art fill color. Ignored for other cards.
func WithSplitArt(first, second image.Image) Option {
	return func(o *options) { o.splitArt = [2]image.Image{first, second} }
}

// Option customizes Render.
type Option func(*options)

// WithoutBottomLine omits the second bottom line (the artist line is still drawn).
func WithoutBottomLine() Option {
	return func(o *options) { o.noBottomLine = true }
}

// WithoutArtistLine omits the "Illus. <artist>" line on every layout (both halves of a
// split card included). Nothing else moves: the bottom line stays where it is and the
// artist line's spot stays empty. Without this option the line is drawn when
// Card.Artist is set.
func WithoutArtistLine() Option {
	return func(o *options) { o.noArtistLine = true }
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
// black (without shadow) on white and colorless non-artifact frames. The original 7th
// edition frame uses white text there, which is hard to read in print. Other frames are
// not affected; artifacts and lands are excluded too (only the frame letters "w" and "c"
// are changed).
func WithDarkTextOnWhite() Option {
	return func(o *options) { o.darkTextOnWhite = true }
}

// WithModernTapSymbol draws {T} with the modern tap symbol instead of the old-style one
// (the default).
func WithModernTapSymbol() Option {
	return func(o *options) { o.modernTap = true }
}

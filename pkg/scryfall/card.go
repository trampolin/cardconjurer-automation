package scryfall

import (
	"fmt"
	"image"
	"image/draw"
	"slices"
	"strings"
	"unicode"

	"cardconjurer-automation/pkg/render"
)

// ImageURIs are the image URLs of a card or card face.
type ImageURIs struct {
	Small      string `json:"small,omitempty"`
	Normal     string `json:"normal,omitempty"`
	Large      string `json:"large,omitempty"`
	PNG        string `json:"png,omitempty"`
	ArtCrop    string `json:"art_crop,omitempty"`
	BorderCrop string `json:"border_crop,omitempty"`
}

// CardFace is one face of a multi-face card.
type CardFace struct {
	Object     string     `json:"object,omitempty"`
	Name       string     `json:"name,omitempty"`
	ManaCost   string     `json:"mana_cost,omitempty"`
	TypeLine   string     `json:"type_line,omitempty"`
	OracleText string     `json:"oracle_text,omitempty"`
	FlavorText string     `json:"flavor_text,omitempty"`
	Power      string     `json:"power,omitempty"`
	Toughness  string     `json:"toughness,omitempty"`
	Loyalty    string     `json:"loyalty,omitempty"`
	Colors     []string   `json:"colors,omitempty"`
	Artist     string     `json:"artist,omitempty"`
	ImageURIs  *ImageURIs `json:"image_uris,omitempty"`
	// OracleID and IllustrationID are set per face on double-faced cards, where
	// Scryfall has none at the top level.
	OracleID       string `json:"oracle_id,omitempty"`
	IllustrationID string `json:"illustration_id,omitempty"`
}

// Card is the subset of Scryfall's card object that this project needs.
type Card struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Lang            string     `json:"lang,omitempty"`
	Layout          string     `json:"layout"`
	Set             string     `json:"set"`
	CollectorNumber string     `json:"collector_number"`
	ManaCost        string     `json:"mana_cost,omitempty"`
	TypeLine        string     `json:"type_line,omitempty"`
	OracleText      string     `json:"oracle_text,omitempty"`
	FlavorText      string     `json:"flavor_text,omitempty"`
	Power           string     `json:"power,omitempty"`
	Toughness       string     `json:"toughness,omitempty"`
	Loyalty         string     `json:"loyalty,omitempty"`
	Colors          []string   `json:"colors,omitempty"`
	ColorIdentity   []string   `json:"color_identity,omitempty"`
	ProducedMana    []string   `json:"produced_mana,omitempty"`
	Artist          string     `json:"artist,omitempty"`
	Keywords        []string   `json:"keywords,omitempty"`
	Frame           string     `json:"frame,omitempty"`
	BorderColor     string     `json:"border_color,omitempty"`
	ImageURIs       *ImageURIs `json:"image_uris,omitempty"`
	CardFaces       []CardFace `json:"card_faces,omitempty"`
	// OracleID is the same for every printing of a card (absent at the top level
	// of some double-faced cards, see EffectiveOracleID). IllustrationID
	// identifies the artwork (absent on double-faced cards, see FrontIllustrationID).
	OracleID       string `json:"oracle_id,omitempty"`
	IllustrationID string `json:"illustration_id,omitempty"`
	SetName        string `json:"set_name,omitempty"`
	// ReleasedAt is YYYY-MM-DD as Scryfall gives it.
	ReleasedAt string `json:"released_at,omitempty"`
	// PromoTypes is Scryfall's promo_types (for example "datestamped", "stamped").
	PromoTypes []string `json:"promo_types,omitempty"`
}

// IsStamped reports whether the printing's art carries a stamp: a release date
// ("datestamped") or a promo-pack planeswalker symbol ("stamped").
func (c Card) IsStamped() bool {
	for _, p := range c.PromoTypes {
		if p == "datestamped" || p == "stamped" {
			return true
		}
	}
	return false
}

// EffectiveOracleID returns the top-level oracle id, else the one of the first face.
func (c Card) EffectiveOracleID() string {
	if c.OracleID != "" {
		return c.OracleID
	}
	if len(c.CardFaces) > 0 {
		return c.CardFaces[0].OracleID
	}
	return ""
}

// FrontIllustrationID returns the top-level illustration id, else the one of the
// first face.
func (c Card) FrontIllustrationID() string {
	if c.IllustrationID != "" {
		return c.IllustrationID
	}
	if len(c.CardFaces) > 0 {
		return c.CardFaces[0].IllustrationID
	}
	return ""
}

// FrontArtist returns the artist of the front face.
func (c Card) FrontArtist() string {
	if c.Artist != "" {
		return c.Artist
	}
	if len(c.CardFaces) > 0 {
		return c.CardFaces[0].Artist
	}
	return ""
}

// FrontImageNormal returns Scryfall's "normal" image URL of the front: the top-level
// one, else the one of the first face.
func (c Card) FrontImageNormal() string {
	if c.ImageURIs != nil && c.ImageURIs.Normal != "" {
		return c.ImageURIs.Normal
	}
	if len(c.CardFaces) > 0 && c.CardFaces[0].ImageURIs != nil {
		return c.CardFaces[0].ImageURIs.Normal
	}
	return ""
}

// BackImageNormal returns the "normal" image URL of the back face of a
// double-faced card, else "".
func (c Card) BackImageNormal() string {
	if len(c.CardFaces) >= 2 && c.CardFaces[1].ImageURIs != nil && (c.ImageURIs == nil || c.ImageURIs.Normal == "") {
		return c.CardFaces[1].ImageURIs.Normal
	}
	return ""
}

// Identifier names one printing. Compare identifiers only after Key. Key is
// case-insensitive, but Scryfall matches collector numbers case-sensitively (set codes
// are case-insensitive), so Lookup sends the collector number with its original casing
// and retries uppercased when that misses.
type Identifier struct {
	Set             string `json:"set"`
	CollectorNumber string `json:"collector_number"`
}

// Key returns the normalized identifier (trimmed, lowercased) used as map key, for
// dedup, cache paths and result maps. It is not what is sent to Scryfall.
func (i Identifier) Key() Identifier {
	return Identifier{
		Set:             strings.ToLower(strings.TrimSpace(i.Set)),
		CollectorNumber: strings.ToLower(strings.TrimSpace(i.CollectorNumber)),
	}
}

// ToRenderCard maps a Scryfall card to a render.Card. Only layouts "normal" (which
// includes basic lands) and "saga" (a single face like a normal card; the renderer
// detects the Saga subtype) are supported; every other layout returns an error wrapping
// render.ErrUnsupported.
func ToRenderCard(c Card) (render.Card, error) {
	if c.Layout != "normal" && c.Layout != "saga" {
		return render.Card{}, fmt.Errorf("%w: layout %q of card %q (%s %s)",
			render.ErrUnsupported, c.Layout, c.Name, c.Set, c.CollectorNumber)
	}
	return render.Card{
		Name:          c.Name,
		ManaCost:      c.ManaCost,
		TypeLine:      c.TypeLine,
		OracleText:    c.OracleText,
		FlavorText:    c.FlavorText,
		Power:         c.Power,
		Toughness:     c.Toughness,
		Loyalty:       c.Loyalty,
		Colors:        slices.Clone(c.Colors),
		ColorIdentity: slices.Clone(c.ColorIdentity),
		Artist:        c.Artist,
	}, nil
}

// toRenderSplit maps a Scryfall card of layout "split" (classic split, fuse, Rooms) to
// one render.Card that carries both halves. Aftermath cards and cards without exactly
// two faces are errors (Aftermath and more than two faces wrap render.ErrUnsupported).
// Split faces have no colors of their own; every half gets the card colors, which the
// renderer only uses when the half's mana cost has no colored symbol.
func toRenderSplit(c Card) (render.Card, error) {
	if slices.Contains(c.Keywords, "Aftermath") {
		return render.Card{}, fmt.Errorf("%w: aftermath split card %q (%s %s)",
			render.ErrUnsupported, c.Name, c.Set, c.CollectorNumber)
	}
	switch n := len(c.CardFaces); {
	case n > 2:
		return render.Card{}, fmt.Errorf("%w: split card %q (%s %s) has %d card_faces, only two are supported",
			render.ErrUnsupported, c.Name, c.Set, c.CollectorNumber, n)
	case n < 2:
		return render.Card{}, fmt.Errorf("card %q (%s %s, layout %q) has %d card_faces, want 2",
			c.Name, c.Set, c.CollectorNumber, c.Layout, n)
	}
	halves := make([]render.Card, 0, 2)
	for _, f := range c.CardFaces {
		artist := f.Artist
		if artist == "" {
			artist = c.Artist
		}
		colors := f.Colors
		if len(colors) == 0 {
			colors = c.Colors
		}
		halves = append(halves, render.Card{
			Name:          f.Name,
			ManaCost:      f.ManaCost,
			TypeLine:      f.TypeLine,
			OracleText:    f.OracleText,
			FlavorText:    f.FlavorText,
			Power:         f.Power,
			Toughness:     f.Toughness,
			Loyalty:       f.Loyalty,
			Colors:        slices.Clone(colors),
			ColorIdentity: slices.Clone(c.ColorIdentity),
			Artist:        artist,
		})
	}
	return render.Card{Name: c.Name, Halves: halves}, nil
}

// SplitArtHalves cuts the top-level art_crop of a split card, one wide image with the
// art of both halves side by side, into the art of the first (left) and second (right)
// half. The cut is in the middle; splitArtCenterTrim removes a strip there if Scryfall's
// crop turns out to have a seam.
func SplitArtHalves(img image.Image) (first, second image.Image) {
	b := img.Bounds()
	mid := b.Min.X + b.Dx()/2
	trim := int(float64(b.Dx()) * splitArtCenterTrim / 2)
	return subImage(img, image.Rect(b.Min.X, b.Min.Y, mid-trim, b.Max.Y)),
		subImage(img, image.Rect(mid+trim, b.Min.Y, b.Max.X, b.Max.Y))
}

// splitArtCenterTrim is the fraction of the art_crop width removed around the cut
// (0: none).
const splitArtCenterTrim = 0.0

// subImage returns the part r of img (sharing pixels when the image type supports it).
func subImage(img image.Image, r image.Rectangle) image.Image {
	if s, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	}); ok {
		return s.SubImage(r)
	}
	dst := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(dst, dst.Bounds(), img, r.Min, draw.Src)
	return dst
}

// unsupportedFaceWords are type line words of faces the renderer cannot draw yet.
// (Saga faces are drawn in the saga layout and are not listed.)
var unsupportedFaceWords = []string{"Battle", "Class", "Case"}

// ToRenderFaces maps a Scryfall card to the render.Cards of its printed faces:
// one for layout "normal" or "saga" (same as ToRenderCard), two (front, back) for
// "transform" and "modal_dfc", and one (carrying both halves in Halves, see
// toRenderSplit) for "split" unless it is an Aftermath card or has more than two faces.
// Every other layout returns an error wrapping
// render.ErrUnsupported, and so does a double-faced card with a face whose type line
// has the word Battle, Class or Case. A double-faced card without exactly two
// faces is an error too. Each face uses its own name, cost, type, text, flavor,
// P/T, loyalty, colors and artist (the card's artist if the face has none); the
// card-level color identity is used for all faces so land faces get their color.
// Face is set for double-faced cards (kind from the layout, side, and for modal_dfc the
// other face's type line and mana cost).
func ToRenderFaces(c Card) ([]render.Card, error) {
	switch c.Layout {
	case "normal", "saga":
		rc, err := ToRenderCard(c)
		if err != nil {
			return nil, err
		}
		return []render.Card{rc}, nil
	case "transform", "modal_dfc":
	case "split":
		rc, err := toRenderSplit(c)
		if err != nil {
			return nil, err
		}
		return []render.Card{rc}, nil
	default:
		return nil, fmt.Errorf("%w: layout %q of card %q (%s %s)",
			render.ErrUnsupported, c.Layout, c.Name, c.Set, c.CollectorNumber)
	}
	if len(c.CardFaces) != 2 {
		return nil, fmt.Errorf("card %q (%s %s, layout %q) has %d card_faces, want 2",
			c.Name, c.Set, c.CollectorNumber, c.Layout, len(c.CardFaces))
	}
	kind := render.FaceTransform
	if c.Layout == "modal_dfc" {
		kind = render.FaceModal
	}
	faces := make([]render.Card, 0, 2)
	dayNight := isDayNight(c)
	for i, f := range c.CardFaces {
		if w := unsupportedFaceWord(f.TypeLine); w != "" {
			return nil, fmt.Errorf("%w: face %q of card %q (%s %s, layout %q) is a %s (type line %q)",
				render.ErrUnsupported, f.Name, c.Name, c.Set, c.CollectorNumber, c.Layout, w, f.TypeLine)
		}
		artist := f.Artist
		if artist == "" {
			artist = c.Artist
		}
		face := render.Face{Kind: kind, Back: i == 1, DayNight: kind == render.FaceTransform && dayNight}
		if kind == render.FaceModal {
			other := c.CardFaces[1-i]
			face.OtherTypeLine, face.OtherManaCost = other.TypeLine, other.ManaCost
		}
		faces = append(faces, render.Card{
			Face:          face,
			Name:          f.Name,
			ManaCost:      f.ManaCost,
			TypeLine:      f.TypeLine,
			OracleText:    f.OracleText,
			FlavorText:    f.FlavorText,
			Power:         f.Power,
			Toughness:     f.Toughness,
			Loyalty:       f.Loyalty,
			Colors:        slices.Clone(f.Colors),
			ColorIdentity: slices.Clone(c.ColorIdentity),
			Artist:        artist,
		})
	}
	return faces, nil
}

// isDayNight reports whether a transform card is a werewolf: a face has the Werewolf
// subtype (a word after the em dash of its type line) or the card has the Daybound or
// Nightbound keyword.
func isDayNight(c Card) bool {
	if slices.Contains(c.Keywords, "Daybound") || slices.Contains(c.Keywords, "Nightbound") {
		return true
	}
	for _, f := range c.CardFaces {
		_, sub, ok := strings.Cut(f.TypeLine, "\u2014")
		if ok && slices.Contains(strings.Fields(sub), "Werewolf") {
			return true
		}
	}
	return false
}

// unsupportedFaceWord returns the first unsupported word found as a whole word in
// the type line, or "".
func unsupportedFaceWord(typeLine string) string {
	words := strings.FieldsFunc(typeLine, func(r rune) bool { return !unicode.IsLetter(r) })
	for _, u := range unsupportedFaceWords {
		if slices.Contains(words, u) {
			return u
		}
	}
	return ""
}

// FaceArtCard returns a copy of c whose Name and top-level ImageURIs are those of
// card face i, so ArtCrop fetches that face's art_crop (same cache, limits and URL
// checks). It fails if the face does not exist or has no art_crop.
func FaceArtCard(c Card, i int) (Card, error) {
	if i < 0 || i >= len(c.CardFaces) {
		return Card{}, fmt.Errorf("card %q (%s %s) has no card face %d", c.Name, c.Set, c.CollectorNumber, i)
	}
	f := c.CardFaces[i]
	if f.ImageURIs == nil || f.ImageURIs.ArtCrop == "" {
		return Card{}, fmt.Errorf("face %q of card %q (%s %s) has no art_crop image",
			f.Name, c.Name, c.Set, c.CollectorNumber)
	}
	out := c
	out.Name = f.Name
	out.ImageURIs = f.ImageURIs
	return out, nil
}

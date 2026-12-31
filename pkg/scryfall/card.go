package scryfall

import (
	"fmt"
	"slices"
	"strings"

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
	Frame           string     `json:"frame,omitempty"`
	ImageURIs       *ImageURIs `json:"image_uris,omitempty"`
	CardFaces       []CardFace `json:"card_faces,omitempty"`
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

// ToRenderCard maps a Scryfall card to a render.Card. Only layout "normal" (which
// includes basic lands) is supported; every other layout returns an error wrapping
// render.ErrUnsupported.
func ToRenderCard(c Card) (render.Card, error) {
	if c.Layout != "normal" {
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

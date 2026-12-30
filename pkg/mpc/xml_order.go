package mpc

import (
	"encoding/xml"
)

// brackets are the project sizes MakePlayingCards offers, ascending.
var brackets = []int{18, 36, 55, 72, 90, 108, 126, 144, 162, 180, 198, 216, 234, 396, 504, 612}

// maxBracket is the largest project size (MPC Autofill's PROJECT_MAX_SIZE).
var maxBracket = brackets[len(brackets)-1]

// defaultStock is the card stock written to every order.
const defaultStock = "(S30) Standard Smooth"

type Order struct {
	XMLName  xml.Name      `xml:"order"`
	Details  *OrderDetails `xml:"details"`
	Fronts   *XmlCards     `xml:"fronts"`
	Backs    *XmlCards     `xml:"backs"`
	CardBack string        `xml:"cardback,omitempty"`
}

func NewOrder() *Order {
	return &Order{
		Details: &OrderDetails{
			Quantity: 0,
			Bracket:  brackets[0],
			Stock:    defaultStock,
			Foil:     false,
		},
		Fronts: &XmlCards{},
		Backs:  &XmlCards{},
	}
}

// AddCard appends count slots with the given front image. If back is not nil
// the same slots get that back image; otherwise they use the common cardback.
// A count below 1 adds nothing.
func (o *Order) AddCard(count int, front image, back *image) {
	for i := 0; i < count; i++ {
		slot := o.Details.Quantity
		o.Fronts.add(front, slot)
		if back != nil {
			o.Backs.add(*back, slot)
		}
		o.Details.Quantity++
	}
	o.UpdateBracket()
}

// UpdateBracket sets the smallest bracket that holds the quantity. Above the
// largest bracket the bracket stays at the maximum and the quantity keeps its
// real value; MPC Autofill then splits the order (see Oversized).
func (o *Order) UpdateBracket() {
	qty := o.Details.Quantity
	for _, bracket := range brackets {
		if qty <= bracket {
			o.Details.Bracket = bracket
			return
		}
	}
	o.Details.Bracket = maxBracket
}

// Oversized reports whether the order has more slots than one MPC project holds.
func (o *Order) Oversized() bool {
	return o.Details.Quantity > maxBracket
}

func (o *Order) GetXml() ([]byte, error) {
	return xml.MarshalIndent(o, "", "  ")
}

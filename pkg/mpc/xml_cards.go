package mpc

import (
	"strconv"
	"strings"
)

// sourceTypeLocal tells MPC Autofill that <id> is a path on the local disk.
const sourceTypeLocal = "Local File"

// XmlCards is the content of <fronts> or <backs>: one XmlCard per distinct image
// id, in first-seen order.
type XmlCards struct {
	Cards []XmlCard `xml:"card"`

	index map[string]int // id -> position in Cards
}

// image identifies one rendered face image.
type image struct {
	ID    string // absolute path of the PNG
	Name  string // PNG file name
	Query string // face name
}

// add puts slot on the card with img.ID, creating the card on first use.
// Slots are expected in ascending order.
func (xc *XmlCards) add(img image, slot int) {
	if xc.index == nil {
		xc.index = make(map[string]int)
	}
	i, ok := xc.index[img.ID]
	if !ok {
		i = len(xc.Cards)
		xc.index[img.ID] = i
		xc.Cards = append(xc.Cards, XmlCard{
			ID:         img.ID,
			Name:       img.Name,
			Query:      img.Query,
			SourceType: sourceTypeLocal,
		})
	}
	c := &xc.Cards[i]
	c.slots = append(c.slots, slot)
	parts := make([]string, len(c.slots))
	for j, s := range c.slots {
		parts[j] = strconv.Itoa(s)
	}
	c.Slots = strings.Join(parts, ",")
}

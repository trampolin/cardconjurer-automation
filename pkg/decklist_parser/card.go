package decklist_parser

import (
	"fmt"
	"strings"
)

type Card struct {
	Count     int
	Name      string
	NameFront string
	// NameBack is the second face, or for cards with 3+ faces all faces after
	// the first joined with " // ". Empty for single-faced cards.
	NameBack        string
	Set             string
	CollectorNumber string
	// Line is the 1-based input line of a name-list row; 0 for CSV rows.
	Line int
}

func (c *Card) String() string {
	return c.GetFullName()
}

func (c *Card) GetFullName() string {
	if c.Set == "" && c.CollectorNumber == "" {
		return c.Name // name-list row without a printing yet
	}
	return fmt.Sprintf("%s (%s #%s)", c.Name, strings.ToUpper(c.Set), c.CollectorNumber)
}

func (c *Card) GetCount() int {
	return c.Count
}

func (c *Card) GetNameFront() string {
	return c.NameFront
}

func (c *Card) GetNameBack() string {
	return c.NameBack
}

func (c *Card) GetSet() string {
	return c.Set
}

func (c *Card) GetCollectorNumber() string {
	return c.CollectorNumber
}

package decklist_parser

import (
	"fmt"
	"strings"

	"cardconjurer-automation/pkg/common"
)

type Card struct {
	Count           int
	Name            string
	NameFront       string
	NameBack        string
	Set             string
	CollectorNumber string
}

func (c *Card) String() string {
	return c.GetFullName()
}

func (c *Card) GetFullName() string {
	return fmt.Sprintf("%s (%s #%s)", c.Name, strings.ToUpper(c.Set), c.CollectorNumber)
}

func (c *Card) getSanitizedName(name string) string {
	return common.SanitizeName(name)
}

func (c *Card) GetSanitizedNameFront() string {
	return c.getSanitizedName(c.NameFront)
}

func (c *Card) GetSanitizedNameBack() string {
	if c.NameBack == "" {
		return ""
	}
	return c.getSanitizedName(c.NameBack)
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

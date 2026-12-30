package mpc

import (
	"cardconjurer-automation/pkg/common"
	"strconv"
)

type XmlCards struct {
	projectName string
	Cards       []XmlCard `xml:"card"`
}

func (xc *XmlCards) AddCard(card common.CardInfo) {

	for i := 0; i < card.GetCount(); i++ {
		xc.Cards = append(xc.Cards, XmlCard{
			ID:    common.CardStem(card),
			Slots: strconv.Itoa(len(xc.Cards)),
			Name:  common.CardFileName(xc.projectName, card),
			Query: card.GetNameFront(),
		})
	}
}

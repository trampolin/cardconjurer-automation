package mpc

// XmlCard is one distinct image of an order with every slot it fills.
type XmlCard struct {
	ID         string `xml:"id"`
	Slots      string `xml:"slots"`
	Name       string `xml:"name"`
	Query      string `xml:"query"`
	SourceType string `xml:"sourceType"`

	slots []int
}

package render

import (
	"errors"
	"testing"
)

// A modal face whose other side has no mana cost (a land) draws the hint without
// symbols and still renders; a malformed cost is an error, not a panic.
func TestModalHintCostEdgeCases(t *testing.T) {
	r := New()
	withCost := mdfcShatterskullBack
	noCost := mdfcShatterskullBack
	noCost.Face.OtherManaCost = ""

	a, err := r.Render(withCost, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.Render(noCost, nil)
	if err != nil {
		t.Fatalf("empty OtherManaCost: %v", err)
	}
	if string(a.Pix) == string(b.Pix) {
		t.Error("hint without cost renders identically to hint with cost")
	}
	plain := noCost
	plain.Face = Face{}
	c, err := r.Render(plain, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(b.Pix) == string(c.Pix) {
		t.Error("hint without cost changed nothing")
	}

	bad := mdfcShatterskullBack
	bad.Face.OtherManaCost = "{Z"
	if _, err := r.Render(bad, nil); err == nil {
		t.Error("malformed OtherManaCost: want an error")
	} else if errors.Is(err, ErrUnsupported) {
		t.Logf("err = %v", err)
	}
}

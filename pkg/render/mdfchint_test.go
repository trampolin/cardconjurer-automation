package render

import "testing"

func TestHintGeometry(t *testing.T) {
	rb := rulesBox
	rules := hintRulesBox()
	zone := hintZone()
	div := hintDividerY()
	if rules.y != rb.y || rules.x != rb.x || rules.w != rb.w {
		t.Errorf("rules box moved: %+v", rules)
	}
	if rules.y+rules.h > div-hintTextGap+1e-9 {
		t.Errorf("rules text area ends at %.4f, want %.4f clear above the divider %.4f", rules.y+rules.h, hintTextGap, div)
	}
	if div >= zone.y {
		t.Errorf("divider %.4f not above the hint zone %.4f", div, zone.y)
	}
	if zone.y+zone.h > rb.y+rb.h || zone.x < rb.x || zone.x+zone.w > rb.x+rb.w {
		t.Errorf("hint zone %+v outside the rules box %+v", zone, rb)
	}
}

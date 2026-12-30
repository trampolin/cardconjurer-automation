package mpc

import (
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/report"
)

func parseSlots(t *testing.T, s string) []int {
	t.Helper()
	var out []int
	for _, p := range strings.Split(s, ",") {
		n, err := strconv.Atoi(p)
		if err != nil {
			t.Fatalf("slot %q not an int: %v", p, err)
		}
		out = append(out, n)
	}
	return out
}

func TestOrderStructureAndDFCEdgeCases(t *testing.T) {
	cards := []common.CardInfo{
		card(2, "Island", "lea", "1"),
		dfc(2, "Delver of Secrets", "Insectile Aberration", "isd", "51"),
		dfc(3, "Failed Front", "Failed Back", "isd", "1"),
		dfc(1, "Fire", "Ice", "apc", "128"), // HasBack=false: front only
	}
	rs := []report.Result{
		{Card: cards[0], Status: report.StatusRendered},
		{Card: cards[1], Status: report.StatusRendered, HasBack: true},
		{Card: cards[2], Status: report.StatusFailed, Err: errors.New("boom"), HasBack: true},
		{Card: cards[3], Status: report.StatusRendered},
	}
	dir := t.TempDir()
	cfg := testConfig(cards)
	cfg.ProjectPath = dir
	if written, err := New(cfg, zap.NewNop().Sugar()).Run(resultsChan(rs...)); err != nil || !written {
		t.Fatalf("Run = %v, %v", written, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "proj.xml"))
	if err != nil {
		t.Fatal(err)
	}

	var o Order
	if err := xml.Unmarshal(data, &o); err != nil {
		t.Fatalf("xml does not parse: %v\n%s", err, data)
	}
	if o.Details.Quantity != 5 || o.Details.Bracket != 18 {
		t.Errorf("details = %+v", o.Details)
	}
	seen := map[int]bool{}
	for _, c := range o.Fronts.Cards {
		if strings.Contains(c.Name, "failed") {
			t.Errorf("failed card in fronts: %+v", c)
		}
		for _, s := range parseSlots(t, c.Slots) {
			if s < 0 || s >= o.Details.Quantity || seen[s] {
				t.Errorf("bad or duplicate front slot %d", s)
			}
			seen[s] = true
		}
	}
	if len(seen) != o.Details.Quantity {
		t.Errorf("front slots cover %d of %d", len(seen), o.Details.Quantity)
	}
	if len(o.Backs.Cards) != 1 {
		t.Fatalf("backs = %+v, want only the Delver back", o.Backs.Cards)
	}
	if b := o.Backs.Cards[0]; b.Slots != "2,3" || strings.Contains(b.Name, "ice") || strings.Contains(b.Name, "failed") {
		t.Errorf("back = %+v", b)
	}
}

func TestOversizedKeepsQuantity(t *testing.T) {
	cards := []common.CardInfo{card(613, "Island", "lea", "1")}
	m := New(testConfig(cards), zap.NewNop().Sugar())
	o, err := m.buildOrder(rendered(cards...))
	if err != nil {
		t.Fatal(err)
	}
	if o.Details.Quantity != 613 || o.Details.Bracket != 612 || !o.Oversized() {
		t.Errorf("details = %+v", o.Details)
	}
}

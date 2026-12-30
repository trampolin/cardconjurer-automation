package mpc

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/report"
)

var update = flag.Bool("update", false, "update golden files")

func card(count int, name, set, num string) common.CardInfo {
	return &decklist_parser.Card{Count: count, Name: name, NameFront: name, Set: set, CollectorNumber: num}
}

func sampleCards() []common.CardInfo {
	return []common.CardInfo{
		card(2, "Island", "lea", "1"),
		card(1, "Urza's Tower", "atq", "1"),
	}
}

func TestNewOrderDefaults(t *testing.T) {
	o := NewOrder("proj")
	d := o.Details
	if d.Quantity != 0 || d.Bracket != 18 || d.Stock != "" || d.Foil {
		t.Errorf("unexpected defaults: %+v", d)
	}
	if len(o.Fronts.Cards) != 0 || len(o.Backs.Cards) != 0 || o.CardBack != "" {
		t.Errorf("expected empty order: %+v", o)
	}
}

func TestAddFront(t *testing.T) {
	o := NewOrder("proj")
	for _, c := range sampleCards() {
		o.AddFront(c)
	}
	if o.Details.Quantity != 3 {
		t.Errorf("Quantity = %d, want 3", o.Details.Quantity)
	}
	if len(o.Fronts.Cards) != 3 {
		t.Fatalf("got %d cards, want 3", len(o.Fronts.Cards))
	}
	for i, c := range o.Fronts.Cards {
		if c.Slots != strconv.Itoa(i) {
			t.Errorf("card %d slot = %q", i, c.Slots)
		}
	}
	if got := o.Fronts.Cards[2]; got.Name != "proj_urzas_tower_atq_1.png" || got.ID != "urzas_tower_atq_1" || got.Query != "Urza's Tower" {
		t.Errorf("unexpected card: %+v", got)
	}
}

func TestUpdateBracket(t *testing.T) {
	tests := []struct {
		qty, want int
	}{
		{0, 18},
		{18, 18},
		{19, 36},
		{36, 36},
		{37, 55},
		{612, 612},
		// Pins current behavior; known bug, see docs/backlog.md #9.
		{613, 612},
	}
	for _, tt := range tests {
		t.Run(strconv.Itoa(tt.qty), func(t *testing.T) {
			o := NewOrder("p")
			o.Details.Quantity = tt.qty
			o.UpdateBracket()
			if o.Details.Bracket != tt.want {
				t.Errorf("bracket(%d) = %d, want %d", tt.qty, o.Details.Bracket, tt.want)
			}
		})
	}
}

// Regression test for docs/backlog.md #3: different printings of the same card
// must get different ids and file names.
func TestDifferentPrintingsDistinctIDAndName(t *testing.T) {
	o := NewOrder("proj")
	o.AddFront(card(1, "Island", "lea", "1"))
	o.AddFront(card(1, "Island", "leb", "2"))
	a, b := o.Fronts.Cards[0], o.Fronts.Cards[1]
	if a.ID == b.ID || a.Name == b.Name {
		t.Errorf("expected distinct id/name, got %+v and %+v", a, b)
	}
	if a.ID != "island_lea_1" || a.Name != "proj_island_lea_1.png" {
		t.Errorf("unexpected id/name: %+v", a)
	}
}

func buildOrderXML(t *testing.T) []byte {
	t.Helper()
	o := NewOrder("proj")
	for _, c := range sampleCards() {
		o.AddFront(c)
	}
	got, err := o.GetXml()
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestGetXmlGolden(t *testing.T) {
	got := buildOrderXML(t)
	// Pins current behavior; known bug, see docs/backlog.md #9 (root is <Order>).
	if !strings.HasPrefix(string(got), "<Order>") {
		t.Errorf("root element changed: %.20s", got)
	}
	path := filepath.Join("testdata", "order.golden.xml")
	if *update {
		if err := os.WriteFile(path, append(got, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimRight(string(got), "\n") != strings.TrimRight(string(want), "\n") {
		t.Errorf("XML differs from golden file.\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestRunWritesXML(t *testing.T) {
	dir := t.TempDir()
	m := New(&Config{ProjectPath: dir, ProjectName: "proj"}, zap.NewNop().Sugar())

	ch := make(chan report.Result, 2)
	for _, c := range sampleCards() {
		ch <- report.Result{Card: c, Status: report.StatusRendered}
	}
	close(ch)

	if written, err := m.Run(ch); err != nil || !written {
		t.Fatalf("Run = %v, %v", written, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "proj.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(buildOrderXML(t)) {
		t.Errorf("written XML differs:\n%s", got)
	}
}

func TestUpdateBracketAllBoundaries(t *testing.T) {
	prev := 0
	for _, b := range brackets {
		for _, tt := range []struct{ qty, want int }{{prev + 1, b}, {b, b}} {
			o := NewOrder("p")
			o.Details.Quantity = tt.qty
			o.UpdateBracket()
			if o.Details.Bracket != tt.want {
				t.Errorf("bracket(%d) = %d, want %d", tt.qty, o.Details.Bracket, tt.want)
			}
		}
		prev = b
	}
}

func resultsChan(rs ...report.Result) <-chan report.Result {
	ch := make(chan report.Result, len(rs))
	for _, r := range rs {
		ch <- r
	}
	close(ch)
	return ch
}

// With nothing available no XML is written and an existing file is untouched.
func TestRunNothingAvailableWritesNothing(t *testing.T) {
	failed := report.Result{Card: card(1, "Island", "lea", "1"), Status: report.StatusFailed, Err: errors.New("boom")}
	notDone := report.Result{Card: card(1, "Swamp", "lea", "2"), Status: report.StatusNotProcessed}

	t.Run("no file created", func(t *testing.T) {
		dir := t.TempDir()
		m := New(&Config{ProjectPath: dir, ProjectName: "proj"}, zap.NewNop().Sugar())
		for _, ch := range []<-chan report.Result{resultsChan(), resultsChan(failed, notDone)} {
			if written, err := m.Run(ch); err != nil || written {
				t.Fatalf("Run = %v, %v", written, err)
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "proj.xml")); !os.IsNotExist(err) {
			t.Errorf("expected no file, stat err = %v", err)
		}
	})

	t.Run("existing file untouched", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "proj.xml")
		if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		m := New(&Config{ProjectPath: dir, ProjectName: "proj"}, zap.NewNop().Sugar())
		if _, err := m.Run(resultsChan(failed)); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(path); string(got) != "old" {
			t.Errorf("existing file changed: %q", got)
		}
	})
}

// Only rendered and skipped cards end up in the XML; no temp files remain.
func TestRunPartialXML(t *testing.T) {
	dir := t.TempDir()
	m := New(&Config{ProjectPath: dir, ProjectName: "proj"}, zap.NewNop().Sugar())
	cs := sampleCards()
	ch := resultsChan(
		report.Result{Card: cs[0], Status: report.StatusRendered},
		report.Result{Card: card(1, "Bad", "lea", "9"), Status: report.StatusFailed, Err: errors.New("x")},
		report.Result{Card: card(1, "Late", "lea", "8"), Status: report.StatusNotProcessed},
		report.Result{Card: cs[1], Status: report.StatusSkipped},
	)
	if written, err := m.Run(ch); err != nil || !written {
		t.Fatalf("Run = %v, %v", written, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "proj.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(buildOrderXML(t)) {
		t.Errorf("XML should contain exactly the two available cards:\n%s", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("unexpected files in dir: %v", entries)
	}
}

func TestRunWriteErrorReturned(t *testing.T) {
	m := New(&Config{ProjectPath: filepath.Join(t.TempDir(), "missing"), ProjectName: "proj"}, zap.NewNop().Sugar())
	written, err := m.Run(resultsChan(report.Result{Card: sampleCards()[0], Status: report.StatusRendered}))
	if err == nil || written {
		t.Fatalf("Run = %v, %v; want error", written, err)
	}
}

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
	"go.uber.org/zap/zaptest/observer"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/report"
)

var update = flag.Bool("update", false, "update golden files")

func card(count int, name, set, num string) common.CardInfo {
	return &decklist_parser.Card{Count: count, Name: name, NameFront: name, Set: set, CollectorNumber: num}
}

func dfc(count int, front, back, set, num string) common.CardInfo {
	return &decklist_parser.Card{Count: count, Name: front + " // " + back, NameFront: front, NameBack: back, Set: set, CollectorNumber: num}
}

func sampleCards() []common.CardInfo {
	return []common.CardInfo{
		card(2, "Island", "lea", "1"),
		card(1, "Urza's Tower", "atq", "1"),
	}
}

// fakeAbs makes <id> independent of the machine and the working directory.
func fakeAbs(p string) (string, error) { return "/abs/" + p, nil }

func testConfig(cards []common.CardInfo) *Config {
	return &Config{ProjectName: "proj", CardsFolder: "cards", Cards: cards, AbsPath: fakeAbs}
}

func rendered(cards ...common.CardInfo) []report.Result {
	var rs []report.Result
	for _, c := range cards {
		rs = append(rs, report.Result{Card: c, Status: report.StatusRendered})
	}
	return rs
}

func withBack(r report.Result) report.Result {
	r.HasBack = true
	return r
}

func withBackName(r report.Result, name string) report.Result {
	r.HasBack = true
	r.BackName = name
	return r
}

func orderXML(t *testing.T, cfg *Config, rs []report.Result) []byte {
	t.Helper()
	m := New(cfg, zap.NewNop().Sugar())
	o, err := m.buildOrder(rs)
	if err != nil {
		t.Fatal(err)
	}
	got, err := o.GetXml()
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func checkGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden.xml")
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
		t.Errorf("XML differs from %s.\ngot:\n%s\nwant:\n%s", path, got, want)
	}
}

func TestNewOrderDefaults(t *testing.T) {
	o := NewOrder()
	d := o.Details
	if d.Quantity != 0 || d.Bracket != 18 || d.Stock != "(S30) Standard Smooth" || d.Foil {
		t.Errorf("unexpected defaults: %+v", d)
	}
	if len(o.Fronts.Cards) != 0 || len(o.Backs.Cards) != 0 || o.CardBack != "" {
		t.Errorf("expected empty order: %+v", o)
	}
}

func TestOrderGolden(t *testing.T) {
	island := card(2, "Island", "lea", "1")
	tower := card(1, "Urza's Tower", "atq", "1")
	delver := dfc(2, "Delver of Secrets", "Insectile Aberration", "isd", "51")
	fire := dfc(1, "Fire", "Ice", "apc", "128")
	amp := card(1, "Fire & Ice", "mh2", "290")

	tests := []struct {
		name  string
		cfg   *Config
		cards []common.CardInfo
		rs    func(cs []common.CardInfo) []report.Result
	}{
		{"order", nil, sampleCards(), func(cs []common.CardInfo) []report.Result { return rendered(cs...) }},
		{"two_printings", nil, []common.CardInfo{
			card(2, "Island", "lea", "1"), card(1, "Island", "leb", "2"), card(1, "Island", "lea", "1")},
			func(cs []common.CardInfo) []report.Result { return rendered(cs...) }},
		{"escaping", nil, []common.CardInfo{tower, amp}, func(cs []common.CardInfo) []report.Result { return rendered(cs...) }},
		{"dfc_with_back_and_cardback", &Config{CardBack: "/art/back.png"}, []common.CardInfo{island, delver, tower},
			func(cs []common.CardInfo) []report.Result {
				rs := rendered(cs...)
				rs[1] = withBack(rs[1])
				return rs
			}},
		{"split_without_back", nil, []common.CardInfo{fire, island}, func(cs []common.CardInfo) []report.Result { return rendered(cs...) }},
		// Rows naming only the front: the back face name comes from Scryfall (Result.BackName).
		{"dfc_front_only_row", &Config{CardBack: "/art/back.png"}, []common.CardInfo{
			island, card(3, "Delver of Secrets", "isd", "51"), card(1, "Shatterskull Smashing", "znr", "161")},
			func(cs []common.CardInfo) []report.Result {
				rs := rendered(cs...)
				rs[1] = withBackName(rs[1], "Insectile Aberration")
				rs[2] = withBackName(rs[2], "Shatterskull, the Hammer Pass")
				return rs
			}},
		// The decklist's back name differs from Scryfall's: Scryfall's wins.
		{"dfc_back_name_from_scryfall", nil, []common.CardInfo{dfc(1, "Delver of Secrets", "Wrong Name", "isd", "51")},
			func(cs []common.CardInfo) []report.Result {
				return []report.Result{withBackName(rendered(cs...)[0], "Insectile Aberration")}
			}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testConfig(tc.cards)
			if tc.cfg != nil {
				cfg.CardBack = tc.cfg.CardBack
			}
			checkGolden(t, tc.name, orderXML(t, cfg, tc.rs(tc.cards)))
		})
	}
}

// Two decklist rows resolving to the same file become one <card> with combined slots.
func TestDuplicateRowsMerged(t *testing.T) {
	cards := []common.CardInfo{card(2, "Island", "lea", "1"), card(1, "Mountain", "lea", "2"), card(1, "Island", "lea", "1")}
	m := New(testConfig(cards), zap.NewNop().Sugar())
	o, err := m.buildOrder(rendered(cards...))
	if err != nil {
		t.Fatal(err)
	}
	if o.Details.Quantity != 4 || len(o.Fronts.Cards) != 2 {
		t.Fatalf("quantity=%d cards=%+v", o.Details.Quantity, o.Fronts.Cards)
	}
	if got := o.Fronts.Cards[0].Slots; got != "0,1,3" {
		t.Errorf("Island slots = %q, want 0,1,3", got)
	}
	if got := o.Fronts.Cards[1].Slots; got != "2" {
		t.Errorf("Mountain slots = %q, want 2", got)
	}
	checkGolden(t, "duplicate_rows_merged", orderXML(t, testConfig(cards), rendered(cards...)))
}

// Slots follow the decklist, not the order in which results arrive.
func TestSlotsIgnoreResultOrder(t *testing.T) {
	cards := []common.CardInfo{
		card(2, "Alpha", "lea", "1"),
		dfc(1, "Delver of Secrets", "Insectile Aberration", "isd", "51"),
		card(3, "Charlie", "lea", "3"),
	}
	inOrder := rendered(cards...)
	inOrder[1] = withBack(inOrder[1])
	want := orderXML(t, testConfig(cards), inOrder)

	perms := [][]int{{2, 1, 0}, {1, 2, 0}, {2, 0, 1}}
	for _, p := range perms {
		var shuffled []report.Result
		for _, i := range p {
			shuffled = append(shuffled, inOrder[i])
		}
		if got := orderXML(t, testConfig(cards), shuffled); string(got) != string(want) {
			t.Errorf("order %v changed the XML:\n%s\nwant:\n%s", p, got, want)
		}
	}
	checkGolden(t, "out_of_order_results", want)
}

// Only the cards that are available take slots; the others leave no gap.
func TestSlotsSkipUnavailable(t *testing.T) {
	cards := []common.CardInfo{card(1, "A", "s", "1"), card(1, "B", "s", "2"), card(1, "C", "s", "3")}
	dir := t.TempDir()
	cfg := testConfig(cards)
	cfg.ProjectPath = dir
	m := New(cfg, zap.NewNop().Sugar())
	ch := resultsChan(
		report.Result{Card: cards[2], Status: report.StatusSkipped},
		report.Result{Card: cards[1], Status: report.StatusFailed, Err: errors.New("x")},
		report.Result{Card: cards[0], Status: report.StatusRendered},
	)
	if written, err := m.Run(ch); err != nil || !written {
		t.Fatalf("Run = %v, %v", written, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "proj.xml"))
	if err != nil {
		t.Fatal(err)
	}
	want := orderXML(t, testConfig(cards), []report.Result{
		{Card: cards[0], Status: report.StatusRendered},
		{Card: cards[2], Status: report.StatusSkipped},
	})
	if string(data) != string(want) {
		t.Errorf("got:\n%s\nwant:\n%s", data, want)
	}
	if !strings.Contains(string(data), "<slots>0</slots>") || !strings.Contains(string(data), "<slots>1</slots>") {
		t.Errorf("slots should be 0 and 1:\n%s", data)
	}
}

func TestBackSlotsEqualFrontSlots(t *testing.T) {
	cards := []common.CardInfo{
		card(1, "Island", "lea", "1"),
		dfc(2, "Delver of Secrets", "Insectile Aberration", "isd", "51"),
		dfc(1, "Delver of Secrets", "Insectile Aberration", "isd", "51"),
	}
	rs := rendered(cards...)
	rs[1], rs[2] = withBack(rs[1]), withBack(rs[2])
	o, err := New(testConfig(cards), zap.NewNop().Sugar()).buildOrder(rs)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Backs.Cards) != 1 || len(o.Fronts.Cards) != 2 {
		t.Fatalf("fronts=%+v backs=%+v", o.Fronts.Cards, o.Backs.Cards)
	}
	front, back := o.Fronts.Cards[1], o.Backs.Cards[0]
	if front.Slots != "1,2,3" || back.Slots != front.Slots {
		t.Errorf("front slots %q, back slots %q", front.Slots, back.Slots)
	}
	if back.Name != "proj_insectile_aberration_isd_51.png" || back.Query != "Insectile Aberration" ||
		back.ID != "/abs/cards/proj_insectile_aberration_isd_51.png" || back.SourceType != "Local File" {
		t.Errorf("unexpected back: %+v", back)
	}
}

func TestQuantityAndBracket(t *testing.T) {
	tests := []struct {
		qty         int
		wantBracket int
		oversized   bool
	}{
		{1, 18, false},
		{18, 18, false},
		{19, 36, false},
		{36, 36, false},
		{37, 55, false},
		{612, 612, false},
		{613, 612, true},
		{700, 612, true},
	}
	for _, tt := range tests {
		t.Run(strconv.Itoa(tt.qty), func(t *testing.T) {
			cards := []common.CardInfo{card(tt.qty, "Island", "lea", "1")}
			o, err := New(testConfig(cards), zap.NewNop().Sugar()).buildOrder(rendered(cards...))
			if err != nil {
				t.Fatal(err)
			}
			if o.Details.Quantity != tt.qty || o.Details.Bracket != tt.wantBracket || o.Oversized() != tt.oversized {
				t.Errorf("details = %+v oversized=%v, want quantity %d bracket %d oversized %v",
					o.Details, o.Oversized(), tt.qty, tt.wantBracket, tt.oversized)
			}
			if len(o.Fronts.Cards) != 1 {
				t.Fatalf("cards = %d", len(o.Fronts.Cards))
			}
			slots := strings.Split(o.Fronts.Cards[0].Slots, ",")
			if len(slots) != tt.qty || slots[0] != "0" || slots[tt.qty-1] != strconv.Itoa(tt.qty-1) {
				t.Errorf("slots wrong: %d entries, first %s, last %s", len(slots), slots[0], slots[len(slots)-1])
			}
			xml := string(orderXML(t, testConfig(cards), rendered(cards...)))
			for _, s := range []string{
				"<quantity>" + strconv.Itoa(tt.qty) + "</quantity>",
				"<bracket>" + strconv.Itoa(tt.wantBracket) + "</bracket>",
			} {
				if !strings.Contains(xml, s) {
					t.Errorf("XML lacks %s", s)
				}
			}
		})
	}
}

func TestUpdateBracketAllBoundaries(t *testing.T) {
	prev := 0
	for _, b := range brackets {
		for _, qty := range []int{prev + 1, b} {
			o := NewOrder()
			o.Details.Quantity = qty
			o.UpdateBracket()
			if o.Details.Bracket != b {
				t.Errorf("bracket(%d) = %d, want %d", qty, o.Details.Bracket, b)
			}
		}
		prev = b
	}
}

func TestZeroCountAddsNothing(t *testing.T) {
	o := NewOrder()
	o.AddCard(0, image{ID: "x"}, nil)
	if o.Details.Quantity != 0 || len(o.Fronts.Cards) != 0 {
		t.Errorf("unexpected: %+v", o)
	}
}

// Different printings of the same card must get different ids and file names (backlog #3).
func TestDifferentPrintingsDistinctIDAndName(t *testing.T) {
	cards := []common.CardInfo{card(1, "Island", "lea", "1"), card(1, "Island", "leb", "2")}
	o, err := New(testConfig(cards), zap.NewNop().Sugar()).buildOrder(rendered(cards...))
	if err != nil {
		t.Fatal(err)
	}
	a, b := o.Fronts.Cards[0], o.Fronts.Cards[1]
	if a.ID == b.ID || a.Name == b.Name {
		t.Errorf("expected distinct id/name, got %+v and %+v", a, b)
	}
	if a.ID != "/abs/cards/proj_island_lea_1.png" || a.Name != "proj_island_lea_1.png" || a.SourceType != "Local File" {
		t.Errorf("unexpected id/name: %+v", a)
	}
}

func TestCardBackOmittedWhenEmpty(t *testing.T) {
	cards := sampleCards()
	got := string(orderXML(t, testConfig(cards), rendered(cards...)))
	if strings.Contains(got, "cardback") {
		t.Errorf("empty cardback should be omitted:\n%s", got)
	}
	cfg := testConfig(cards)
	cfg.CardBack = "/x/back.png"
	if got := string(orderXML(t, cfg, rendered(cards...))); !strings.Contains(got, "<cardback>/x/back.png</cardback>") {
		t.Errorf("cardback missing:\n%s", got)
	}
}

func TestIDUsesAbsolutePath(t *testing.T) {
	cards := sampleCards()
	t.Run("default resolver on relative folder", func(t *testing.T) {
		wantDir, err := filepath.Abs("some/cards")
		if err != nil {
			t.Fatal(err)
		}
		cfg := &Config{ProjectName: "proj", CardsFolder: "some/cards", Cards: cards}
		o, err := New(cfg, zap.NewNop().Sugar()).buildOrder(rendered(cards...))
		if err != nil {
			t.Fatal(err)
		}
		id := o.Fronts.Cards[0].ID
		if !filepath.IsAbs(id) || id != filepath.Join(wantDir, "proj_island_lea_1.png") {
			t.Errorf("id = %q, want %q", id, filepath.Join(wantDir, "proj_island_lea_1.png"))
		}
	})
	t.Run("absolute folder unchanged", func(t *testing.T) {
		dir := t.TempDir()
		cfg := &Config{ProjectName: "proj", CardsFolder: dir, Cards: cards}
		o, err := New(cfg, zap.NewNop().Sugar()).buildOrder(rendered(cards...))
		if err != nil {
			t.Fatal(err)
		}
		if got := o.Fronts.Cards[0].ID; got != filepath.Join(dir, "proj_island_lea_1.png") {
			t.Errorf("id = %q", got)
		}
	})
	t.Run("resolver error", func(t *testing.T) {
		cfg := testConfig(cards)
		cfg.AbsPath = func(string) (string, error) { return "", errors.New("no cwd") }
		if _, err := New(cfg, zap.NewNop().Sugar()).buildOrder(rendered(cards...)); err == nil {
			t.Error("expected error")
		}
	})
}

func TestRunWritesXML(t *testing.T) {
	dir := t.TempDir()
	cards := sampleCards()
	cfg := testConfig(cards)
	cfg.ProjectPath = dir
	m := New(cfg, zap.NewNop().Sugar())

	if written, err := m.Run(resultsChan(rendered(cards...)...)); err != nil || !written {
		t.Fatalf("Run = %v, %v", written, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "proj.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(orderXML(t, testConfig(cards), rendered(cards...))) {
		t.Errorf("written XML differs:\n%s", got)
	}
	if !strings.HasPrefix(string(got), "<order>") {
		t.Errorf("root element = %.20s", got)
	}
}

func TestRunWarnsWhenOversized(t *testing.T) {
	core, logs := observer.New(zap.WarnLevel)
	cards := []common.CardInfo{card(613, "Island", "lea", "1")}
	cfg := testConfig(cards)
	cfg.ProjectPath = t.TempDir()
	m := New(cfg, zap.New(core).Sugar())
	if written, err := m.Run(resultsChan(rendered(cards...)...)); err != nil || !written {
		t.Fatalf("Run = %v, %v", written, err)
	}
	found := false
	for _, e := range logs.All() {
		if strings.Contains(e.Message, "split the order") {
			found = true
		}
	}
	if !found {
		t.Errorf("no oversize warning: %v", logs.All())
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
	cs := sampleCards()
	cfg := testConfig(cs)
	cfg.ProjectPath = dir
	m := New(cfg, zap.NewNop().Sugar())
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
	if string(got) != string(orderXML(t, testConfig(cs), rendered(cs...))) {
		t.Errorf("XML should contain exactly the two available cards:\n%s", got)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("unexpected files in dir: %v", entries)
	}
}

func TestRunWriteErrorReturned(t *testing.T) {
	cfg := testConfig(sampleCards())
	cfg.ProjectPath = filepath.Join(t.TempDir(), "missing")
	m := New(cfg, zap.NewNop().Sugar())
	written, err := m.Run(resultsChan(report.Result{Card: sampleCards()[0], Status: report.StatusRendered}))
	if err == nil || written {
		t.Fatalf("Run = %v, %v; want error", written, err)
	}
}

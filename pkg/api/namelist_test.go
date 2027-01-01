package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"cardconjurer-automation/pkg/resolver"
	"cardconjurer-automation/pkg/scryfall"
)

// nameSource is an editSource that also knows the oldest printings by name. With
// a gate, every OldestPrinting call blocks until the gate is closed or ctx ends.
type nameSource struct {
	*editSource
	oldest  map[string]scryfall.Card // by resolver.NameKey
	gate    chan struct{}
	started chan string
	mu      sync.Mutex
	calls   []string
}

func newNameSource(gated bool) *nameSource {
	s := &nameSource{
		editSource: newEditSource(),
		oldest: map[string]scryfall.Card{
			"sol ring": {Name: "Sol Ring", Set: "lea", CollectorNumber: "269"},
			"forest":   {Name: "Forest", Set: "lea", CollectorNumber: "294"},
		},
		started: make(chan string, 16),
	}
	if gated {
		s.gate = make(chan struct{})
	}
	return s
}

func (s *nameSource) OldestPrinting(ctx context.Context, name string) (scryfall.Card, error) {
	s.mu.Lock()
	s.calls = append(s.calls, name)
	s.mu.Unlock()
	s.started <- name
	if s.gate != nil {
		select {
		case <-s.gate:
		case <-ctx.Done():
			return scryfall.Card{}, ctx.Err()
		}
	}
	if c, ok := s.oldest[resolver.NameKey(name)]; ok {
		return c, nil
	}
	return scryfall.Card{}, &scryfall.NoPrintingError{Name: name}
}

func (s *nameSource) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

// nlView is the Job with the fields of the name-list feature.
type nlView struct {
	ID             string `json:"id"`
	State          string `json:"state"`
	Total          int    `json:"total"`
	Interrupted    bool   `json:"interrupted"`
	DecklistFormat string `json:"decklistFormat"`
	Resolving      bool   `json:"resolving"`
	Summary        map[string]int
	XML            struct {
		Written bool `json:"written"`
	} `json:"xml"`
	Cards []struct {
		Name            string  `json:"name"`
		Set             *string `json:"set"`
		CollectorNumber *string `json:"collectorNumber"`
		Count           int     `json:"count"`
		Status          string  `json:"status"`
		Error           *string `json:"error"`
	} `json:"cards"`
}

func decodeNL(t *testing.T, resp *http.Response) nlView {
	t.Helper()
	var v nlView
	decodeJSON(t, resp, &v)
	return v
}

func (e *env) nlJob(id string) nlView {
	e.t.Helper()
	return decodeNL(e.t, e.get("/api/jobs/"+id))
}

func (e *env) startJobNL(parts ...part) nlView {
	e.t.Helper()
	resp := e.post(parts...)
	if resp.StatusCode != http.StatusAccepted {
		e.wantError(resp, http.StatusAccepted, "")
		e.t.FailNow()
	}
	return decodeNL(e.t, resp)
}

func TestNameListJobFlow(t *testing.T) {
	src := newNameSource(true)
	e := newEnv(t, envOpts{source: src})
	const list = "sol ring\nNo Such Card\n4 forest\n"

	v := e.startJobNL(text("project", "deck"), text("decklistText", list))
	if v.DecklistFormat != "names" || !v.Resolving || v.State != "running" || v.Total != 3 {
		t.Fatalf("job = %+v", v)
	}
	if c := v.Cards[0]; c.Name != "sol ring" || c.Set != nil || c.CollectorNumber != nil || c.Status != "pending" {
		t.Errorf("card 0 before the lookup = %+v", c)
	}
	// The request did not wait for Scryfall: the first call is blocked on the gate.
	if name := <-src.started; name != "sol ring" {
		t.Fatalf("first lookup = %q", name)
	}
	if got := e.readFile(e.projectFile("deck.txt")); got != list {
		t.Errorf("deck.txt = %q", got)
	}
	e.mustExist(e.projectFile("deck.csv"), false)

	sse := e.get("/api/jobs/" + v.ID + "/events")
	defer sse.Body.Close()
	rd := newSSEReader(sse.Body)
	if it, ok := rd.next(); !ok || it.event != "snapshot" {
		t.Fatalf("first event = %+v", it)
	}
	close(src.gate)

	it, ok := rd.next()
	if !ok || it.event != "resolved" {
		t.Fatalf("event = %+v, want resolved", it)
	}
	var resolved nlView
	if err := json.Unmarshal([]byte(it.data), &resolved); err != nil {
		t.Fatal(err)
	}
	if resolved.Resolving || resolved.DecklistFormat != "names" {
		t.Errorf("resolved event = %+v", resolved)
	}
	c := resolved.Cards
	if c[0].Name != "Sol Ring" || *c[0].Set != "lea" || *c[0].CollectorNumber != "269" {
		t.Errorf("card 0 = %+v", c[0])
	}
	if c[1].Status != "failed" || c[1].Set != nil || c[1].CollectorNumber != nil || c[1].Error == nil ||
		*c[1].Error != `no paper printing of "No Such Card" found on Scryfall` {
		t.Errorf("card 1 = %+v", c[1])
	}
	if c[2].Name != "Forest" || c[2].Count != 4 || *c[2].Set != "lea" {
		t.Errorf("card 2 = %+v", c[2])
	}

	cardEvents := 0
	for {
		it, ok = rd.next()
		if !ok {
			t.Fatal("stream ended before done")
		}
		if it.event == "done" {
			break
		}
		if it.event != "card" {
			t.Fatalf("event = %+v, want card", it)
		}
		cardEvents++
	}
	if cardEvents != 2 {
		t.Errorf("%d card events, want 2 (none for the failed card)", cardEvents)
	}
	e.waitDone(v.ID)

	done := e.nlJob(v.ID)
	if done.State != "done" || done.Resolving || done.Summary["rendered"] != 2 || done.Summary["failed"] != 1 || !done.XML.Written {
		t.Fatalf("done = %+v", done)
	}
	if src.callCount() != 3 {
		t.Errorf("lookups = %d, want 3", src.callCount())
	}

	wantCSV := "count,name,set,collector\n1,Sol Ring,lea,269\n4,Forest,lea,294\n"
	if got := e.readFile(e.projectFile("deck.csv")); got != wantCSV {
		t.Errorf("csv = %q, want %q", got, wantCSV)
	}
	e.mustExist(e.cardPNG("sol_ring_lea_269"), true)
	e.mustExist(e.cardPNG("forest_lea_294"), true)
	if x := e.readFile(e.projectFile("deck.xml")); !strings.Contains(x, "deck_forest_lea_294.png") {
		t.Errorf("xml = %s", x)
	}

	// The printing switch updates the right CSV row (card 2 is data row 1).
	resp := e.switchTo(2, "m10", "147")
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, http.StatusOK, "")
		return
	}
	resp.Body.Close()
	wantCSV = "count,name,set,collector\n1,Sol Ring,lea,269\n4,Forest,m10,147\n"
	if got := e.readFile(e.projectFile("deck.csv")); got != wantCSV {
		t.Errorf("csv after the switch = %q, want %q", got, wantCSV)
	}
}

func TestNameListFilterKeepsWholeCSV(t *testing.T) {
	src := newNameSource(false)
	e := newEnv(t, envOpts{source: src})
	v := e.startJobNL(text("project", "deck"), text("decklistText", "sol ring\nforest\n"), text("cardsFilter", "forest"))
	e.waitDone(v.ID)
	done := e.nlJob(v.ID)
	if done.Total != 1 || len(done.Cards) != 1 || done.Cards[0].Name != "Forest" || done.Summary["rendered"] != 1 {
		t.Fatalf("job = %+v", done)
	}
	if src.callCount() != 2 {
		t.Errorf("lookups = %d, want both rows", src.callCount())
	}
	if got := e.readFile(e.projectFile("deck.csv")); got != "count,name,set,collector\n1,Sol Ring,lea,269\n1,Forest,lea,294\n" {
		t.Errorf("csv = %q", got)
	}
	resp := e.switchTo(0, "m10", "147")
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, http.StatusOK, "")
		return
	}
	resp.Body.Close()
	if got := e.readFile(e.projectFile("deck.csv")); got != "count,name,set,collector\n1,Sol Ring,lea,269\n1,Forest,m10,147\n" {
		t.Errorf("csv after the switch = %q", got)
	}
}

func TestNameListStopDuringLookup(t *testing.T) {
	src := newNameSource(true)
	e := newEnv(t, envOpts{source: src})
	v := e.startJobNL(text("project", "deck"), text("decklistText", "sol ring\nforest\n"))
	<-src.started // the first lookup is in flight

	resp := e.postPath("/api/jobs/" + v.ID + "/stop")
	if resp.StatusCode != http.StatusAccepted {
		e.wantError(resp, http.StatusAccepted, "")
		return
	}
	stopped := decodeNL(t, resp)
	if stopped.State != "stopping" || !stopped.Resolving {
		t.Errorf("stop response = %+v", stopped)
	}
	close(src.gate) // the lookup in flight finishes, no second one starts
	e.waitDone(v.ID)

	done := e.nlJob(v.ID)
	if done.State != "done" || done.Resolving || !done.Interrupted || done.Summary["notProcessed"] != 2 || done.XML.Written {
		t.Fatalf("done = %+v", done)
	}
	for i, c := range done.Cards {
		if c.Status != "not_processed" || c.Set != nil {
			t.Errorf("card %d = %+v", i, c)
		}
	}
	if src.callCount() != 1 {
		t.Errorf("lookups = %d, want 1", src.callCount())
	}
	e.mustExist(e.projectFile("deck.csv"), false)
	e.mustExist(e.projectFile("deck.xml"), false)
	e.mustExist(e.projectFile("deck.txt"), true)
	if len(e.rf.cards) != 0 {
		t.Errorf("%d cards rendered", len(e.rf.cards))
	}
}

func TestNameListShutdownDuringLookup(t *testing.T) {
	src := newNameSource(true)
	e := newEnv(t, envOpts{source: src})
	v := e.startJobNL(text("project", "deck"), text("decklistText", "sol ring\n"))
	<-src.started
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := e.api.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	done := e.nlJob(v.ID)
	if done.State != "done" || done.Summary["notProcessed"] != 1 || !done.Interrupted {
		t.Fatalf("done = %+v", done)
	}
	e.mustExist(e.projectFile("deck.csv"), false)
}

func TestNameListCSVWriteErrorIsNotInterrupted(t *testing.T) {
	e := newEnv(t, envOpts{source: newNameSource(false)})
	// A directory where the resolved CSV must go makes the write fail.
	if err := os.MkdirAll(e.projectFile("deck.csv"), 0o755); err != nil {
		t.Fatal(err)
	}
	v := e.startJobNL(text("project", "deck"), text("decklistText", "sol ring\n"))
	e.waitDone(v.ID)
	done := e.nlJob(v.ID)
	if done.State != "done" || done.Interrupted || done.Summary["notProcessed"] != 1 || done.Cards[0].Error == nil ||
		!strings.Contains(*done.Cards[0].Error, "resolved decklist") {
		t.Fatalf("done = %+v", done)
	}
	if len(e.rf.cards) != 0 {
		t.Errorf("%d cards rendered", len(e.rf.cards))
	}
}

func TestNameListInvalid(t *testing.T) {
	e := newEnv(t, envOpts{source: newNameSource(false)})
	ev := e.wantError(e.post(text("project", "deck"), text("decklistText", "sol ring\n0 Forest\n")), http.StatusBadRequest, "invalid_decklist")
	if !strings.Contains(ev.Error.Message, "line 2") {
		t.Errorf("message = %q, want the line number", ev.Error.Message)
	}
	e.wantError(e.post(text("project", "deck"), text("decklistText", "# only a comment\n")), http.StatusBadRequest, "invalid_decklist")
	e.mustExist(e.projectFile("deck.txt"), false)
}

func TestCSVJobQuantityHeaderIsCSV(t *testing.T) {
	e := newEnv(t, envOpts{})
	csvText := "Quantity,Name,Edition code,Collector number\n1,Card A,7ed,1\n1,Card B,7ed,2\n"
	v := e.startJobNL(text("project", "deck"), text("decklistText", csvText))
	if v.DecklistFormat != "csv" {
		t.Errorf("job = %+v", v)
	}
	e.waitDone(v.ID)
	got := e.nlJob(v.ID)
	if got.DecklistFormat != "csv" || len(got.Cards) != 2 || *got.Cards[0].Set != "7ed" {
		t.Errorf("done = %+v", got)
	}
}

func TestCSVJobFormatFields(t *testing.T) {
	e := newEnv(t, envOpts{})
	v := e.startJobNL(text("project", "deck"), text("decklistText", deck2))
	if v.DecklistFormat != "csv" || !v.Resolving {
		t.Errorf("job = %+v (every job starts with the lookup phase)", v)
	}
	e.waitDone(v.ID)
	if got := e.nlJob(v.ID); got.DecklistFormat != "csv" || got.Resolving || *got.Cards[0].Set != "7ed" {
		t.Errorf("done = %+v", got)
	}
	if _, err := os.Stat(e.projectFile("deck.txt")); err == nil {
		t.Error("a CSV job must not write deck.txt")
	}
}

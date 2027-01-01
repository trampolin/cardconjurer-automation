package api

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

const deckStamped = "count,name,set,number\n1,Card A,7ed,1\n1,Card B,7ed,s2\n2,Card C,7ed,3\n"

const deckTwoStamped = "count,name,set,number\n1,Card A,7ed,1\n1,Card B,7ed,s2\n2,Card C,7ed,s3\n"

// gatedStampedEnv starts a job on deckTwoStamped and returns once its first
// stamp search is in flight.
func gatedStampedEnv(t *testing.T) (*env, *editSource, nlView) {
	t.Helper()
	src := stampedSource()
	src.unstampGate = make(chan struct{})
	src.unstampStarted = make(chan string, 4)
	e := newEnv(t, envOpts{source: src})
	v := e.startJobNL(text("project", "deck"), text("decklistText", deckTwoStamped))
	<-src.unstampStarted
	return e, src, v
}

func TestCSVJobRowChangedOnDiskKeepsStampedCard(t *testing.T) {
	e, src, v := gatedStampedEnv(t)
	const edited = "count,name,set,number\n1,Card A,7ed,1\n1,Card B,7ed,zz\n2,Card C,7ed,s3\n"
	if err := os.WriteFile(e.projectFile("deck.csv"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	close(src.unstampGate)
	e.waitDone(v.ID)

	done := e.nlJob(v.ID)
	if done.Summary["rendered"] != 3 || *done.Cards[1].CollectorNumber != "s2" || *done.Cards[2].CollectorNumber != "3" {
		t.Fatalf("done = %+v", done)
	}
	if got := e.readFile(e.projectFile("deck.csv")); got != "count,name,set,number\n1,Card A,7ed,1\n1,Card B,7ed,zz\n2,Card C,7ed,3\n" {
		t.Errorf("csv = %q", got)
	}
	// The replaced card and the CSV agree, so an edit works.
	resp := e.switchTo(2, "7ed", "9")
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, http.StatusOK, "")
	}
}

func TestCSVJobUnwritableCSVKeepsStampedCards(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions are not enforced for root")
	}
	e, src, v := gatedStampedEnv(t)
	dir := e.projectFile()
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	restored := false
	restore := func() {
		if !restored {
			restored = true
			if err := os.Chmod(dir, 0o755); err != nil {
				t.Error(err)
			}
		}
	}
	t.Cleanup(restore)
	close(src.unstampGate)
	e.waitDone(v.ID)
	restore()

	done := e.nlJob(v.ID)
	if done.Summary["rendered"] != 3 || *done.Cards[1].CollectorNumber != "s2" || *done.Cards[2].CollectorNumber != "s3" {
		t.Fatalf("done = %+v", done)
	}
	if got := e.readFile(e.projectFile("deck.csv")); got != deckTwoStamped {
		t.Errorf("csv = %q", got)
	}
	resp := e.switchTo(1, "7ed", "9")
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, http.StatusOK, "")
	}
}

func TestCSVJobStopBeforeRewriteLeavesCSV(t *testing.T) {
	src := stampedSource()
	e := newEnv(t, envOpts{source: src})
	e.api.beforeStampRewrite = func(j *job) { j.requestStop() }
	v := e.startJobNL(text("project", "deck"), text("decklistText", deckStamped))
	e.waitDone(v.ID)

	done := e.nlJob(v.ID)
	if !done.Interrupted || done.Summary["notProcessed"] != 3 || done.XML.Written {
		t.Fatalf("done = %+v", done)
	}
	if got := e.readFile(e.projectFile("deck.csv")); got != deckStamped {
		t.Errorf("csv changed on a stop: %q", got)
	}
	if len(e.rf.cards) != 0 {
		t.Errorf("%d cards rendered", len(e.rf.cards))
	}
}

func stampedSource() *editSource {
	s := newEditSource()
	s.stamped = map[string]string{"s2": "2", "s3": "3"}
	return s
}

func TestCSVJobReplacesStampedRows(t *testing.T) {
	src := stampedSource()
	e := newEnv(t, envOpts{source: src})
	v := e.startJobNL(text("project", "deck"), text("decklistText", deckStamped))
	e.waitDone(v.ID)

	done := e.nlJob(v.ID)
	if done.Resolving || done.Summary["rendered"] != 3 {
		t.Fatalf("done = %+v", done)
	}
	if *done.Cards[1].CollectorNumber != "2" || done.Cards[1].Name != "Card B" || *done.Cards[0].CollectorNumber != "1" {
		t.Errorf("cards = %+v", done.Cards)
	}
	if got := e.readFile(e.projectFile("deck.csv")); got != "count,name,set,number\n1,Card A,7ed,1\n1,Card B,7ed,2\n2,Card C,7ed,3\n" {
		t.Errorf("csv = %q", got)
	}
	e.mustExist(e.cardPNG("card_b_7ed_2"), true)
	e.mustExist(e.cardPNG("card_b_7ed_s2"), false)
	if src.unstampCount() != 1 {
		t.Errorf("searches = %d, want 1", src.unstampCount())
	}
	if x := e.readFile(e.projectFile("deck.xml")); !strings.Contains(x, "deck_card_b_7ed_2.png") {
		t.Errorf("xml = %s", x)
	}
	// The printing switch still finds the replaced row.
	resp := e.switchTo(1, "7ed", "9")
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, http.StatusOK, "")
		return
	}
	resp.Body.Close()
	if got := e.readFile(e.projectFile("deck.csv")); got != "count,name,set,number\n1,Card A,7ed,1\n1,Card B,7ed,9\n2,Card C,7ed,3\n" {
		t.Errorf("csv after the switch = %q", got)
	}
}

func TestCSVJobWithoutStampsSearchesNothing(t *testing.T) {
	src := stampedSource()
	e := newEnv(t, envOpts{source: src})
	const csv = "count,name,set,number\n1,Card A,7ed,1\n1,Card B,7ed,2\n"
	v := e.startJobNL(text("project", "deck"), text("decklistText", csv))
	e.waitDone(v.ID)
	if src.unstampCount() != 0 {
		t.Errorf("searches = %d, want 0", src.unstampCount())
	}
	if got := e.readFile(e.projectFile("deck.csv")); got != csv {
		t.Errorf("csv = %q", got)
	}
}

func TestCSVJobFilterRewritesWholeFileRows(t *testing.T) {
	src := stampedSource()
	e := newEnv(t, envOpts{source: src})
	v := e.startJobNL(text("project", "deck"), text("decklistText", deckStamped), text("cardsFilter", "Card C"))
	e.waitDone(v.ID)
	done := e.nlJob(v.ID)
	if done.Total != 1 || *done.Cards[0].CollectorNumber != "3" {
		t.Fatalf("done = %+v", done)
	}
	// Every CSV row is checked, also the ones outside the filter.
	if got := e.readFile(e.projectFile("deck.csv")); got != "count,name,set,number\n1,Card A,7ed,1\n1,Card B,7ed,2\n2,Card C,7ed,3\n" {
		t.Errorf("csv = %q", got)
	}
}

func TestCSVJobResolvedEvent(t *testing.T) {
	src := stampedSource()
	src.unstampGate = make(chan struct{})
	src.unstampStarted = make(chan string, 4)
	e := newEnv(t, envOpts{source: src})
	v := e.startJobNL(text("project", "deck"), text("decklistText", deckStamped))
	if !v.Resolving {
		t.Fatalf("job = %+v", v)
	}
	<-src.unstampStarted
	sse := e.get("/api/jobs/" + v.ID + "/events")
	defer sse.Body.Close()
	rd := newSSEReader(sse.Body)
	if it, ok := rd.next(); !ok || it.event != "snapshot" {
		t.Fatalf("first event = %+v", it)
	}
	close(src.unstampGate)
	it, ok := rd.next()
	if !ok || it.event != "resolved" {
		t.Fatalf("event = %+v, want resolved", it)
	}
	var resolved nlView
	if err := json.Unmarshal([]byte(it.data), &resolved); err != nil {
		t.Fatal(err)
	}
	if resolved.Resolving || *resolved.Cards[1].CollectorNumber != "2" {
		t.Errorf("resolved event = %+v", resolved)
	}
	e.waitDone(v.ID)
}

func TestCSVJobStopDuringStampCheck(t *testing.T) {
	src := stampedSource()
	src.unstampGate = make(chan struct{})
	src.unstampStarted = make(chan string, 4)
	e := newEnv(t, envOpts{source: src})
	v := e.startJobNL(text("project", "deck"), text("decklistText", deckStamped))
	<-src.unstampStarted
	resp := e.postPath("/api/jobs/" + v.ID + "/stop")
	if resp.StatusCode != http.StatusAccepted {
		e.wantError(resp, http.StatusAccepted, "")
		return
	}
	resp.Body.Close()
	close(src.unstampGate)
	e.waitDone(v.ID)

	done := e.nlJob(v.ID)
	if done.State != "done" || done.Resolving || !done.Interrupted || done.Summary["notProcessed"] != 3 || done.XML.Written {
		t.Fatalf("done = %+v", done)
	}
	if got := e.readFile(e.projectFile("deck.csv")); got != deckStamped {
		t.Errorf("csv changed on a stop: %q", got)
	}
	if len(e.rf.cards) != 0 {
		t.Errorf("%d cards rendered", len(e.rf.cards))
	}
}

func TestCSVJobSearchFailureKeepsRows(t *testing.T) {
	src := stampedSource()
	src.unstampErr = http.ErrHandlerTimeout
	e := newEnv(t, envOpts{source: src})
	v := e.startJobNL(text("project", "deck"), text("decklistText", deckStamped))
	e.waitDone(v.ID)
	done := e.nlJob(v.ID)
	if done.Summary["rendered"] != 3 || *done.Cards[1].CollectorNumber != "s2" {
		t.Fatalf("done = %+v", done)
	}
	if got := e.readFile(e.projectFile("deck.csv")); got != deckStamped {
		t.Errorf("csv = %q", got)
	}
}

func TestOpenProjectReplacesStampedRows(t *testing.T) {
	src := stampedSource()
	e := newEnv(t, envOpts{source: src})
	e.mkProject("deck", deckStamped, time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	v := e.openOK("deck")
	e.waitDone(v.ID)
	done := e.nlJob(v.ID)
	if *done.Cards[1].CollectorNumber != "2" {
		t.Fatalf("done = %+v", done)
	}
	if got := e.readFile(e.projectFile("deck.csv")); got != "count,name,set,number\n1,Card A,7ed,1\n1,Card B,7ed,2\n2,Card C,7ed,3\n" {
		t.Errorf("csv = %q", got)
	}
}

func TestPutPrintingReplacesStampedChoice(t *testing.T) {
	src := stampedSource()
	e, _ := setupEdit(t, src, deckEdit)
	resp := e.switchTo(0, "7ed", "s3")
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, http.StatusOK, "")
		return
	}
	var got editView
	decodeJSON(t, resp, &got)
	if got.Cards[0].CollectorNumber != "3" {
		t.Errorf("card = %+v, want the unstamped printing", got.Cards[0])
	}
	if csv := e.readFile(e.projectFile("deck.csv")); csv != "count,name,set,number\n1,Card A,7ed,3\n1,Card B,7ed,2\n" {
		t.Errorf("csv = %q", csv)
	}
	e.mustExist(e.cardPNG("card_a_7ed_3"), true)
	e.mustExist(e.cardPNG("card_a_7ed_s3"), false)

	// A failing search keeps the chosen printing.
	src.unstampErr = http.ErrHandlerTimeout
	resp = e.switchTo(1, "7ed", "s3")
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, http.StatusOK, "")
		return
	}
	decodeJSON(t, resp, &got)
	if got.Cards[1].CollectorNumber != "s3" {
		t.Errorf("card = %+v, want the chosen printing", got.Cards[1])
	}
}

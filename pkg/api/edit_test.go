package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"cardconjurer-automation/pkg/render"
	"cardconjurer-automation/pkg/scryfall"
)

// editSource is a fake Scryfall source for the card edits. Every printing has the
// oracle id "oracle-1" unless oracle says otherwise, and the illustration id
// "ill-<collector number>". Collector numbers starting with "dfc" are transform cards.
type editSource struct {
	fakeSource
	mu           sync.Mutex
	oracle       map[string]string // collector number -> oracle id
	lookupFail   map[string]bool   // collector numbers whose lookup fails
	printings    []scryfall.Card
	printingsErr error
	searched     []string // oracle ids asked for

	// stamped maps a collector number to the collector number of its unstamped
	// replacement: Lookup marks such printings as datestamped and
	// UnstampedPrinting returns the replacement. unstampGate (optional) blocks
	// every UnstampedPrinting call until closed; unstampStarted gets a value per call.
	stamped        map[string]string
	unstampErr     error
	unstampGate    chan struct{}
	unstampStarted chan string
	unstampCalls   []string
}

func (s *editSource) unstampCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.unstampCalls)
}

func (s *editSource) UnstampedPrinting(ctx context.Context, c scryfall.Card) (scryfall.Card, bool, error) {
	s.mu.Lock()
	s.unstampCalls = append(s.unstampCalls, c.CollectorNumber)
	s.mu.Unlock()
	if s.unstampStarted != nil {
		s.unstampStarted <- c.CollectorNumber
	}
	if s.unstampGate != nil {
		select {
		case <-s.unstampGate:
		case <-ctx.Done():
			return c, false, ctx.Err()
		}
	}
	if s.unstampErr != nil {
		return c, false, s.unstampErr
	}
	repl, ok := s.stamped[c.CollectorNumber]
	if !ok {
		return c, false, nil
	}
	c.CollectorNumber, c.PromoTypes = repl, nil
	return c, true, nil
}

func newEditSource() *editSource { return &editSource{} }

func (s *editSource) Lookup(ctx context.Context, ids []scryfall.Identifier) (scryfall.LookupResult, error) {
	res := scryfall.LookupResult{Cards: map[scryfall.Identifier]scryfall.Card{}, Failed: map[scryfall.Identifier]error{}}
	for _, id := range ids {
		k := id.Key()
		if s.lookupFail[k.CollectorNumber] {
			res.Failed[k] = errors.New("boom")
			continue
		}
		base := k
		if strings.HasPrefix(k.CollectorNumber, "dfc") {
			base.CollectorNumber = "dfc"
		}
		inner, err := s.fakeSource.Lookup(ctx, []scryfall.Identifier{base})
		if err != nil {
			return res, err
		}
		if len(inner.NotFound) > 0 {
			res.NotFound = append(res.NotFound, k)
			continue
		}
		c := inner.Cards[base]
		c.Set, c.CollectorNumber = k.Set, k.CollectorNumber
		c.OracleID = "oracle-1"
		if o, ok := s.oracle[k.CollectorNumber]; ok {
			c.OracleID = o
		}
		c.IllustrationID = "ill-" + k.CollectorNumber
		if _, ok := s.stamped[k.CollectorNumber]; ok {
			c.PromoTypes = []string{"datestamped"}
		}
		res.Cards[k] = c
	}
	return res, nil
}

func (s *editSource) Printings(_ context.Context, oracleID string) ([]scryfall.Card, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.searched = append(s.searched, oracleID)
	return s.printings, s.printingsErr
}

// editView is the decoded Job with the fields the edits change.
type editView struct {
	ID      string         `json:"id"`
	State   string         `json:"state"`
	Summary map[string]int `json:"summary"`
	XML     struct {
		Written bool    `json:"written"`
		URL     *string `json:"url"`
		Error   *string `json:"error"`
	} `json:"xml"`
	Cards []struct {
		Index            int     `json:"index"`
		Name             string  `json:"name"`
		Set              string  `json:"set"`
		CollectorNumber  string  `json:"collectorNumber"`
		Status           string  `json:"status"`
		Error            *string `json:"error"`
		ImageURL         *string `json:"imageUrl"`
		ThumbnailURL     *string `json:"thumbnailUrl"`
		BackName         *string `json:"backName"`
		BackImageURL     *string `json:"backImageUrl"`
		BackThumbnailURL *string `json:"backThumbnailUrl"`
	} `json:"cards"`
}

const deckEdit = "count,name,set,number\n1,Card A,7ed,1\n1,Card B,7ed,2\n"

func setupEdit(t *testing.T, src *editSource, deck string, extra ...part) (*env, editView) {
	t.Helper()
	if src == nil {
		src = newEditSource()
	}
	e := newEnv(t, envOpts{source: src})
	parts := append([]part{text("project", "deck"), text("decklistText", deck)}, extra...)
	v := e.startJob(parts...)
	e.waitDone(v.ID)
	return e, e.editJob(v.ID)
}

func (e *env) editJob(id string) editView {
	e.t.Helper()
	var v editView
	decodeJSON(e.t, e.get("/api/jobs/"+id), &v)
	return v
}

func (e *env) do(method, path, ctype string, body io.Reader) *http.Response {
	e.t.Helper()
	req, err := http.NewRequest(method, e.srv.URL+path, body)
	if err != nil {
		e.t.Fatal(err)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp
}

func (e *env) putJSON(path, body string) *http.Response {
	e.t.Helper()
	return e.do(http.MethodPut, path, "application/json", strings.NewReader(body))
}

func (e *env) putArtwork(path string, parts ...part) *http.Response {
	e.t.Helper()
	body, ctype := multipartBody(e.t, parts)
	return e.do(http.MethodPut, path, ctype, body)
}

func (e *env) switchTo(card int, set, cn string) *http.Response {
	e.t.Helper()
	return e.putJSON(fmt.Sprintf("/api/jobs/job1/cards/%d/printing", card), fmt.Sprintf(`{"set":%q,"collectorNumber":%q}`, set, cn))
}

func (e *env) projectFile(parts ...string) string {
	return filepath.Join(append([]string{e.dir, "deck"}, parts...)...)
}

func (e *env) cardPNG(stem string) string { return e.projectFile("cards", "deck_"+stem+".png") }

func (e *env) mustExist(path string, want bool) {
	e.t.Helper()
	_, err := os.Stat(path)
	if (err == nil) != want {
		e.t.Errorf("%s exists = %v, want %v (%v)", path, err == nil, want, err)
	}
}

func (e *env) readFile(path string) string {
	e.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		e.t.Fatal(err)
	}
	return string(data)
}

func (e *env) thumbKeys(path string) int {
	c := e.api.thumbs
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for k := range c.m {
		if strings.HasPrefix(k, path+"|") {
			n++
		}
	}
	return n
}

func TestSwitchPrintingUpdatesEverything(t *testing.T) {
	e, before := setupEdit(t, nil, deckEdit)
	oldPNG, newPNG := e.cardPNG("card_a_7ed_1"), e.cardPNG("card_a_m10_146")
	e.mustExist(oldPNG, true)
	e.mustExist(newPNG, false)
	if before.Cards[0].ImageURL == nil || strings.Contains(*before.Cards[0].ImageURL, "?") {
		t.Fatalf("image url before the edit = %v", before.Cards[0].ImageURL)
	}
	renders := len(e.rf.cards)

	var v editView
	resp := e.switchTo(0, "m10", "146")
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	decodeJSON(t, resp, &v)
	c := v.Cards[0]
	if c.Set != "m10" || c.CollectorNumber != "146" || c.Status != "rendered" || c.Error != nil {
		t.Errorf("card = %+v", c)
	}
	for name, u := range map[string]*string{"image": c.ImageURL, "thumbnail": c.ThumbnailURL} {
		if u == nil || !strings.HasSuffix(*u, "?v=1") {
			t.Errorf("%s url = %v, want ?v=1", name, u)
		}
	}
	if other := v.Cards[1]; other.Set != "7ed" || strings.Contains(*other.ImageURL, "?") {
		t.Errorf("card 1 changed: %+v", other)
	}
	if v.Summary["rendered"] != 2 || v.State != "done" {
		t.Errorf("summary = %v state %s", v.Summary, v.State)
	}
	if len(e.rf.cards) != renders+1 {
		t.Errorf("renders = %d, want %d", len(e.rf.cards), renders+1)
	}
	e.mustExist(oldPNG, false)
	e.mustExist(newPNG, true)
	e.mustExist(e.cardPNG("card_b_7ed_2"), true)

	wantCSV := "count,name,set,number\n1,Card A,m10,146\n1,Card B,7ed,2\n"
	if got := e.readFile(e.projectFile("deck.csv")); got != wantCSV {
		t.Errorf("csv = %q, want %q", got, wantCSV)
	}
	xml := e.readFile(e.projectFile("deck.xml"))
	if !strings.Contains(xml, "deck_card_a_m10_146.png") || strings.Contains(xml, "deck_card_a_7ed_1.png") {
		t.Errorf("xml not rewritten:\n%s", xml)
	}
	if !v.XML.Written || v.XML.URL == nil || v.XML.Error != nil {
		t.Errorf("xml state = %+v", v.XML)
	}

	// The image endpoints ignore ?v= and serve the new file.
	for _, u := range []string{*c.ImageURL, *c.ThumbnailURL} {
		r := e.get(u)
		if r.StatusCode != http.StatusOK {
			t.Errorf("GET %s = %d", u, r.StatusCode)
		}
		r.Body.Close()
	}
	// A second edit counts on.
	var v2 editView
	decodeJSON(t, e.switchTo(1, "m10", "147"), &v2)
	if !strings.HasSuffix(*v2.Cards[1].ImageURL, "?v=2") || !strings.HasSuffix(*v2.Cards[0].ImageURL, "?v=1") {
		t.Errorf("versions: %v %v", *v2.Cards[0].ImageURL, *v2.Cards[1].ImageURL)
	}
	// The CSV of the Job matches a fresh GET.
	if got := e.editJob("job1"); got.Cards[0].CollectorNumber != "146" || got.Cards[1].CollectorNumber != "147" {
		t.Errorf("GET job after edits: %+v", got.Cards)
	}
}

func TestSwitchPrintingKeepsFileUsedByAnotherCard(t *testing.T) {
	deck := "count,name,set,number\n1,Card A,7ed,1\n2,Card A,7ed,1\n1,Card B,7ed,2\n"
	e, _ := setupEdit(t, nil, deck)
	old := e.cardPNG("card_a_7ed_1")
	resp := e.switchTo(0, "m10", "146")
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	resp.Body.Close()
	e.mustExist(old, true) // card 1 still uses it
	e.mustExist(e.cardPNG("card_a_m10_146"), true)
	want := "count,name,set,number\n1,Card A,m10,146\n2,Card A,7ed,1\n1,Card B,7ed,2\n"
	if got := e.readFile(e.projectFile("deck.csv")); got != want {
		t.Errorf("csv = %q, want %q", got, want)
	}
	// Now the second duplicate moves too: the old file is no longer used.
	resp = e.putJSON("/api/jobs/job1/cards/1/printing", `{"set":"m10","collectorNumber":"146"}`)
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	resp.Body.Close()
	e.mustExist(old, false)
	if got := e.readFile(e.projectFile("deck.csv")); got != "count,name,set,number\n1,Card A,m10,146\n2,Card A,m10,146\n1,Card B,7ed,2\n" {
		t.Errorf("csv = %q", got)
	}
}

func TestSwitchPrintingWithCardsFilter(t *testing.T) {
	deck := "count,name,set,number\n1,Card A,7ed,1\n1,Card B,7ed,2\n1,Card B,7ed,2\n"
	e, v := setupEdit(t, nil, deck, text("cardsFilter", "Card B"))
	if len(v.Cards) != 2 {
		t.Fatalf("job has %d cards, want 2", len(v.Cards))
	}
	resp := e.switchTo(1, "m10", "146") // the second Card B: CSV data row 2
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	resp.Body.Close()
	want := "count,name,set,number\n1,Card A,7ed,1\n1,Card B,7ed,2\n1,Card B,m10,146\n"
	if got := e.readFile(e.projectFile("deck.csv")); got != want {
		t.Errorf("csv = %q, want %q", got, want)
	}
	e.mustExist(e.cardPNG("card_b_7ed_2"), true) // card 0 of the job still uses it
}

func TestSwitchToCurrentPrintingRerenders(t *testing.T) {
	e, _ := setupEdit(t, nil, deckEdit)
	renders := len(e.rf.cards)
	var v editView
	decodeJSON(t, e.switchTo(0, "7ed", "1"), &v)
	if len(e.rf.cards) != renders+1 || !strings.HasSuffix(*v.Cards[0].ImageURL, "?v=1") {
		t.Errorf("renders %d->%d url %v", renders, len(e.rf.cards), v.Cards[0].ImageURL)
	}
	e.mustExist(e.cardPNG("card_a_7ed_1"), true)
	if got := e.readFile(e.projectFile("deck.csv")); got != deckEdit {
		t.Errorf("csv = %q", got)
	}
}

func TestSwitchPrintingDoubleFaced(t *testing.T) {
	deck := "count,name,set,number\n1,Delver of Secrets // Insectile Aberration,isd,dfc\n"
	e, v := setupEdit(t, nil, deck)
	if v.Cards[0].BackImageURL == nil {
		t.Fatalf("no back image: %+v", v.Cards[0])
	}
	e.mustExist(e.cardPNG("delver_of_secrets_isd_dfc"), true)
	e.mustExist(e.cardPNG("insectile_aberration_isd_dfc"), true)
	var got editView
	resp := e.switchTo(0, "m19", "dfc2")
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	decodeJSON(t, resp, &got)
	c := got.Cards[0]
	if c.BackImageURL == nil || !strings.HasSuffix(*c.BackImageURL, "?v=1") || !strings.HasSuffix(*c.BackThumbnailURL, "?v=1") {
		t.Errorf("back urls = %v %v", c.BackImageURL, c.BackThumbnailURL)
	}
	for stem, want := range map[string]bool{
		"delver_of_secrets_isd_dfc": false, "insectile_aberration_isd_dfc": false,
		"delver_of_secrets_m19_dfc2": true, "insectile_aberration_m19_dfc2": true,
	} {
		e.mustExist(e.cardPNG(stem), want)
	}
	r := e.get(*c.BackImageURL)
	if r.StatusCode != http.StatusOK {
		t.Errorf("back image = %d", r.StatusCode)
	}
	r.Body.Close()
	xml := e.readFile(e.projectFile("deck.xml"))
	if !strings.Contains(xml, "deck_insectile_aberration_m19_dfc2.png") {
		t.Errorf("xml lacks the new back:\n%s", xml)
	}
}

func TestSwitchPrintingErrors(t *testing.T) {
	src := newEditSource()
	src.oracle = map[string]string{"500": "oracle-2"}
	src.lookupFail = map[string]bool{"503": true}
	src.missing = map[string]bool{"999": true}
	e, _ := setupEdit(t, src, deckEdit)
	tests := []struct {
		name   string
		body   string
		status int
		code   string
	}{
		{"other card", `{"set":"m10","collectorNumber":"500"}`, 400, "invalid_printing"},
		{"unknown printing", `{"set":"m10","collectorNumber":"999"}`, 400, "invalid_printing"},
		{"malformed", `{"set":`, 400, "invalid_printing"},
		{"not json", `hello`, 400, "invalid_printing"},
		{"missing set", `{"collectorNumber":"1"}`, 400, "invalid_printing"},
		{"blank collector", `{"set":"m10","collectorNumber":"  "}`, 400, "invalid_printing"},
		{"scryfall failure", `{"set":"m10","collectorNumber":"503"}`, 502, "scryfall_unavailable"},
	}
	renders := len(e.rf.cards)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e.wantError(e.putJSON("/api/jobs/job1/cards/0/printing", tc.body), tc.status, tc.code)
		})
	}
	if len(e.rf.cards) != renders {
		t.Error("a rejected edit rendered")
	}
	if got := e.readFile(e.projectFile("deck.csv")); got != deckEdit {
		t.Errorf("csv changed: %q", got)
	}
	e.mustExist(e.cardPNG("card_a_7ed_1"), true)
	// The edit slot was released by every failure.
	resp := e.switchTo(0, "m10", "146")
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	resp.Body.Close()
}

func TestRenderFailureChangesNothing(t *testing.T) {
	e, _ := setupEdit(t, nil, deckEdit)
	j := e.api.jobByID("job1")
	j.plCfg.Render = func(render.Card, image.Image, ...render.Option) (*image.RGBA, error) {
		return nil, errors.New("no glyph\nfor this")
	}
	ev := e.wantError(e.switchTo(0, "m10", "146"), 500, "render_failed")
	if !strings.Contains(ev.Error.Message, "no glyph") || strings.Contains(ev.Error.Message, "\n") {
		t.Errorf("message = %q", ev.Error.Message)
	}
	e.mustExist(e.cardPNG("card_a_7ed_1"), true)
	e.mustExist(e.cardPNG("card_a_m10_146"), false)
	if got := e.readFile(e.projectFile("deck.csv")); got != deckEdit {
		t.Errorf("csv = %q", got)
	}
	if v := e.editJob("job1"); v.Cards[0].CollectorNumber != "1" || strings.Contains(*v.Cards[0].ImageURL, "?") {
		t.Errorf("job changed: %+v", v.Cards[0])
	}

	// An uploaded artwork stays saved, a cleared one stays removed.
	body := []part{file("artwork", "a.png", pngBytes(t))}
	e.wantError(e.putArtwork("/api/jobs/job1/cards/0/artwork/0", body...), 500, "render_failed")
	e.mustExist(e.projectFile("artworks", "Card A.png"), true)
	e.wantError(e.do(http.MethodDelete, "/api/jobs/job1/cards/0/artwork/0", "", nil), 500, "render_failed")
	e.mustExist(e.projectFile("artworks", "Card A.png"), false)

	// And the slot is free again.
	j.plCfg.Render = e.rf.Render
	resp := e.switchTo(0, "m10", "146")
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	resp.Body.Close()
}

func TestXMLErrorDoesNotFailTheEdit(t *testing.T) {
	e, _ := setupEdit(t, nil, deckEdit)
	xmlPath := e.projectFile("deck.xml")
	if err := os.Remove(xmlPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(xmlPath, 0o755); err != nil { // the rename onto a directory fails
		t.Fatal(err)
	}
	var v editView
	resp := e.switchTo(0, "m10", "146")
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	decodeJSON(t, resp, &v)
	if v.XML.Error == nil || v.XML.Written || v.XML.URL != nil {
		t.Errorf("xml = %+v, want an error and not written", v.XML)
	}
	if v.Cards[0].CollectorNumber != "146" {
		t.Errorf("edit not applied: %+v", v.Cards[0])
	}
}

func TestPrintingsList(t *testing.T) {
	src := newEditSource()
	src.printings = []scryfall.Card{
		{Set: "m10", SetName: "Magic 2010", CollectorNumber: "146", ReleasedAt: "2009-07-17", Artist: "Rob Alexander",
			IllustrationID: "ill-x", ImageURIs: &scryfall.ImageURIs{Normal: "https://cards.scryfall.io/normal/front/a.jpg"}},
		{Set: "7ed", SetName: "Seventh Edition", CollectorNumber: "1", ReleasedAt: "2001-04-11", Artist: "Jerry",
			IllustrationID: "ill-1", ImageURIs: &scryfall.ImageURIs{Normal: "https://cards.scryfall.io/normal/front/b.jpg"}},
		{Set: "isd", SetName: "Innistrad", CollectorNumber: "51", ReleasedAt: "2011-09-30", Layout: "transform",
			CardFaces: []scryfall.CardFace{
				{Artist: "Nils", IllustrationID: "ill-f", ImageURIs: &scryfall.ImageURIs{Normal: "https://cards.scryfall.io/normal/front/c.jpg"}},
				{Artist: "Nils", ImageURIs: &scryfall.ImageURIs{Normal: "https://cards.scryfall.io/normal/back/c.jpg"}},
			}},
		{Set: "none", CollectorNumber: "0"}, // no image: left out
	}
	e, _ := setupEdit(t, src, deckEdit)
	var out struct {
		Printings []struct {
			Set, SetName, CollectorNumber, ReleasedAt, Artist, ImageURL string
			BackImageURL                                                *string
			Current                                                     bool
		}
	}
	resp := e.get("/api/jobs/job1/cards/0/printings")
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	decodeJSON(t, resp, &out)
	if len(out.Printings) != 3 {
		t.Fatalf("printings = %+v", out.Printings)
	}
	p0, p1, p2 := out.Printings[0], out.Printings[1], out.Printings[2]
	if p0.Set != "m10" || p0.SetName != "Magic 2010" || p0.CollectorNumber != "146" || p0.ReleasedAt != "2009-07-17" ||
		p0.Artist != "Rob Alexander" || !strings.HasPrefix(p0.ImageURL, "https://cards.scryfall.io/") || p0.BackImageURL != nil || p0.Current {
		t.Errorf("p0 = %+v", p0)
	}
	if !p1.Current { // same illustration as the current printing 7ed 1
		t.Errorf("p1 not current: %+v", p1)
	}
	if p2.Artist != "Nils" || p2.ImageURL != "https://cards.scryfall.io/normal/front/c.jpg" ||
		p2.BackImageURL == nil || *p2.BackImageURL != "https://cards.scryfall.io/normal/back/c.jpg" || p2.Current {
		t.Errorf("p2 = %+v", p2)
	}
	if len(src.searched) != 1 || src.searched[0] != "oracle-1" {
		t.Errorf("searched = %v", src.searched)
	}
}

func TestPrintingsEmptyAndFailure(t *testing.T) {
	src := newEditSource()
	e, _ := setupEdit(t, src, deckEdit)
	var out struct {
		Printings []any `json:"printings"`
	}
	decodeJSON(t, e.get("/api/jobs/job1/cards/0/printings"), &out)
	if out.Printings == nil || len(out.Printings) != 0 {
		t.Errorf("printings = %#v, want an empty list", out.Printings)
	}
	src.mu.Lock()
	src.printingsErr = errors.New("scryfall: HTTP 429")
	src.mu.Unlock()
	e.wantError(e.get("/api/jobs/job1/cards/0/printings"), 502, "scryfall_unavailable")
	src.mu.Lock()
	src.printingsErr = nil
	src.lookupFail = map[string]bool{"1": true}
	src.mu.Unlock()
	e.wantError(e.get("/api/jobs/job1/cards/0/printings"), 502, "scryfall_unavailable")
}

func TestArtworkListUploadAndClear(t *testing.T) {
	e, _ := setupEdit(t, nil, deckEdit)
	type faces struct {
		Faces []struct {
			Face          int     `json:"face"`
			Name          string  `json:"name"`
			CustomArtwork *string `json:"customArtwork"`
		} `json:"faces"`
	}
	var f faces
	decodeJSON(t, e.get("/api/jobs/job1/cards/0/artwork"), &f)
	if len(f.Faces) != 1 || f.Faces[0].Name != "Card A" || f.Faces[0].CustomArtwork != nil {
		t.Fatalf("faces = %+v", f.Faces)
	}

	renders := len(e.rf.cards)
	thumb := e.cardPNG("card_a_7ed_1")
	r := e.get("/api/jobs/job1/cards/0/thumbnail")
	r.Body.Close()
	if e.thumbKeys(thumb) != 1 {
		t.Fatalf("thumbnail not cached: %d", e.thumbKeys(thumb))
	}

	var v editView
	resp := e.putArtwork("/api/jobs/job1/cards/0/artwork/0", file("artwork", "x.png", pngBytes(t)))
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	decodeJSON(t, resp, &v)
	if len(e.rf.cards) != renders+1 || !strings.HasSuffix(*v.Cards[0].ImageURL, "?v=1") {
		t.Errorf("renders %d->%d, url %v", renders, len(e.rf.cards), v.Cards[0].ImageURL)
	}
	if !bytes.Equal([]byte(e.readFile(e.projectFile("artworks", "Card A.png"))), pngBytes(t)) {
		t.Error("saved artwork differs from the upload")
	}
	if e.thumbKeys(thumb) != 0 {
		t.Error("the cached thumbnail of the card was not dropped")
	}
	r = e.get("/api/jobs/job1/cards/0/thumbnail")
	r.Body.Close()
	if r.StatusCode != http.StatusOK || e.thumbKeys(thumb) != 1 {
		t.Errorf("thumbnail after the edit: status %d, cached %d", r.StatusCode, e.thumbKeys(thumb))
	}
	decodeJSON(t, e.get("/api/jobs/job1/cards/0/artwork"), &f)
	if f.Faces[0].CustomArtwork == nil || *f.Faces[0].CustomArtwork != "Card A.png" {
		t.Errorf("custom artwork = %v", f.Faces[0].CustomArtwork)
	}

	// A JPEG is converted to PNG and replaces the file.
	resp = e.putArtwork("/api/jobs/job1/cards/0/artwork/0", file("artwork", "x.jpg", jpgBytes(t)))
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	resp.Body.Close()
	saved, err := os.Open(e.projectFile("artworks", "Card A.png"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(saved)
	saved.Close()
	if err != nil || img.Bounds().Dx() != 8 {
		t.Errorf("converted artwork: %v bounds %v", err, img)
	}

	// Clear removes the exact file and the sanitized match.
	if err := os.WriteFile(e.projectFile("artworks", "card_a.png"), pngBytes(t), 0o644); err != nil {
		t.Fatal(err)
	}
	renders = len(e.rf.cards)
	resp = e.do(http.MethodDelete, "/api/jobs/job1/cards/0/artwork/0", "", nil)
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	decodeJSON(t, resp, &v)
	if len(e.rf.cards) != renders+1 || !strings.HasSuffix(*v.Cards[0].ImageURL, "?v=3") {
		t.Errorf("renders %d->%d, url %v", renders, len(e.rf.cards), v.Cards[0].ImageURL)
	}
	for _, name := range []string{"Card A.png", "card_a.png"} {
		e.mustExist(e.projectFile("artworks", name), false)
	}
	e.wantError(e.do(http.MethodDelete, "/api/jobs/job1/cards/0/artwork/0", "", nil), 404, "not_found")
}

func TestArtworkDoubleFacedAndSplitFaces(t *testing.T) {
	deck := "count,name,set,number\n1,Delver of Secrets // Insectile Aberration,isd,dfc\n"
	e, _ := setupEdit(t, nil, deck)
	var f struct {
		Faces []struct {
			Face int
			Name string
		}
	}
	decodeJSON(t, e.get("/api/jobs/job1/cards/0/artwork"), &f)
	if len(f.Faces) != 2 || f.Faces[0].Name != "Delver of Secrets" || f.Faces[1].Name != "Insectile Aberration" || f.Faces[1].Face != 1 {
		t.Fatalf("faces = %+v", f.Faces)
	}
	resp := e.putArtwork("/api/jobs/job1/cards/0/artwork/1", file("artwork", "x.png", pngBytes(t)))
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	resp.Body.Close()
	e.mustExist(e.projectFile("artworks", "Insectile Aberration.png"), true)
	e.mustExist(e.projectFile("artworks", "Delver of Secrets.png"), false)
}

func TestArtworkUploadErrors(t *testing.T) {
	e, _ := setupEdit(t, nil, deckEdit)
	path := "/api/jobs/job1/cards/0/artwork/0"
	renders := len(e.rf.cards)
	t.Run("not an image", func(t *testing.T) {
		e.wantError(e.putArtwork(path, file("artwork", "a.png", []byte("hello world"))), 400, "invalid_artwork")
	})
	t.Run("truncated png", func(t *testing.T) {
		e.wantError(e.putArtwork(path, file("artwork", "a.png", pngBytes(t)[:40])), 400, "invalid_artwork")
	})
	t.Run("gif", func(t *testing.T) {
		e.wantError(e.putArtwork(path, file("artwork", "a.gif", []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"))), 400, "invalid_artwork")
	})
	t.Run("missing field", func(t *testing.T) {
		e.wantError(e.putArtwork(path, text("other", "x")), 400, "invalid_artwork")
	})
	t.Run("empty file", func(t *testing.T) {
		e.wantError(e.putArtwork(path, file("artwork", "a.png", nil)), 400, "invalid_artwork")
	})
	t.Run("not multipart", func(t *testing.T) {
		e.wantError(e.do(http.MethodPut, path, "application/json", strings.NewReader("{}")), 400, "invalid_request")
	})
	t.Run("too large", func(t *testing.T) {
		big := append(pngBytes(t), make([]byte, maxArtworkBytes+1)...)
		e.wantError(e.putArtwork(path, file("artwork", "a.png", big)), 413, "payload_too_large")
	})
	e.mustExist(e.projectFile("artworks", "Card A.png"), false)
	if len(e.rf.cards) != renders {
		t.Error("a rejected upload rendered")
	}
	// The slot is free.
	resp := e.putArtwork(path, file("artwork", "a.png", pngBytes(t)))
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	resp.Body.Close()
}

func TestEditPreconditions(t *testing.T) {
	src := newEditSource()
	src.missing = map[string]bool{"2": true} // Card B fails
	e, v := setupEdit(t, src, deckEdit)
	if v.Cards[1].Status != "failed" {
		t.Fatalf("card 1 = %+v", v.Cards[1])
	}
	body := file("artwork", "a.png", pngBytes(t))
	tests := []struct {
		name   string
		method string
		path   string
	}{
		{"unknown job artwork", http.MethodGet, "/api/jobs/nope/cards/0/artwork"},
		{"unknown job printings", http.MethodGet, "/api/jobs/nope/cards/0/printings"},
		{"unknown job printing", http.MethodPut, "/api/jobs/nope/cards/0/printing"},
		{"unknown job upload", http.MethodPut, "/api/jobs/nope/cards/0/artwork/0"},
		{"unknown job clear", http.MethodDelete, "/api/jobs/nope/cards/0/artwork/0"},
		{"index out of range", http.MethodGet, "/api/jobs/job1/cards/9/artwork"},
		{"index not a number", http.MethodGet, "/api/jobs/job1/cards/x/printings"},
		{"failed card artwork", http.MethodGet, "/api/jobs/job1/cards/1/artwork"},
		{"failed card printings", http.MethodGet, "/api/jobs/job1/cards/1/printings"},
		{"failed card printing", http.MethodPut, "/api/jobs/job1/cards/1/printing"},
		{"failed card upload", http.MethodPut, "/api/jobs/job1/cards/1/artwork/0"},
		{"face out of range upload", http.MethodPut, "/api/jobs/job1/cards/0/artwork/1"},
		{"face negative clear", http.MethodDelete, "/api/jobs/job1/cards/0/artwork/-1"},
		{"face not a number clear", http.MethodDelete, "/api/jobs/job1/cards/0/artwork/front"},
		{"clear without custom artwork", http.MethodDelete, "/api/jobs/job1/cards/0/artwork/0"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var resp *http.Response
			switch tc.method {
			case http.MethodPut:
				if strings.Contains(tc.path, "/artwork/") {
					resp = e.putArtwork(tc.path, body)
				} else {
					resp = e.putJSON(tc.path, `{"set":"m10","collectorNumber":"146"}`)
				}
			default:
				resp = e.do(tc.method, tc.path, "", nil)
			}
			e.wantError(resp, 404, "not_found")
		})
	}
}

func TestEditWrongMethods(t *testing.T) {
	e, _ := setupEdit(t, nil, deckEdit)
	tests := []struct{ method, path string }{
		{http.MethodPost, "/api/jobs/job1/cards/0/printing"},
		{http.MethodGet, "/api/jobs/job1/cards/0/printing"},
		{http.MethodDelete, "/api/jobs/job1/cards/0/printing"},
		{http.MethodPut, "/api/jobs/job1/cards/0/printings"},
		{http.MethodDelete, "/api/jobs/job1/cards/0/printings"},
		{http.MethodPost, "/api/jobs/job1/cards/0/artwork"},
		{http.MethodPut, "/api/jobs/job1/cards/0/artwork"},
		{http.MethodDelete, "/api/jobs/job1/cards/0/artwork"},
		{http.MethodGet, "/api/jobs/job1/cards/0/artwork/0"},
		{http.MethodPost, "/api/jobs/job1/cards/0/artwork/0"},
	}
	for _, tc := range tests {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			e.wantError(e.do(tc.method, tc.path, "", nil), 405, "invalid_request")
		})
	}
}

func TestEditWhileAnotherJobRuns(t *testing.T) {
	e, _ := setupEdit(t, nil, deckEdit)
	// Hold the renders of the next job.
	e.rf.gate = make(chan struct{})
	e.rf.once = sync.Once{}
	second := e.startJob(text("project", "other"), text("decklistText", deck2))

	ev := e.wantError(e.switchTo(0, "m10", "146"), 409, "job_running")
	if ev.Error.JobID == nil || *ev.Error.JobID != second.ID {
		t.Errorf("jobId = %v, want %s", ev.Error.JobID, second.ID)
	}
	e.wantError(e.putArtwork("/api/jobs/job1/cards/0/artwork/0", file("artwork", "a.png", pngBytes(t))), 409, "job_running")
	// Reading is allowed while a job runs.
	r := e.get("/api/jobs/job1/cards/0/artwork")
	if r.StatusCode != http.StatusOK {
		t.Errorf("GET artwork while a job runs = %d", r.StatusCode)
	}
	r.Body.Close()
	e.rf.release()
	e.waitDone(second.ID)
	e.mustExist(e.projectFile("artworks", "Card A.png"), false)
}

func TestEditOfOutdatedJob(t *testing.T) {
	e, _ := setupEdit(t, nil, deckEdit)
	second := e.startJob(text("project", "deck"), text("decklistText", deckEdit))
	e.waitDone(second.ID)
	e.wantError(e.switchTo(0, "m10", "146"), 409, "job_outdated")
	e.wantError(e.putArtwork("/api/jobs/job1/cards/0/artwork/0", file("artwork", "a.png", pngBytes(t))), 409, "job_outdated")
	e.wantError(e.do(http.MethodDelete, "/api/jobs/job1/cards/0/artwork/0", "", nil), 404, "not_found") // nothing to clear
	// The newest job can be edited.
	resp := e.putJSON("/api/jobs/"+second.ID+"/cards/0/printing", `{"set":"m10","collectorNumber":"146"}`)
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	resp.Body.Close()
}

func TestBusyDuringEdit(t *testing.T) {
	e, _ := setupEdit(t, nil, deckEdit)
	e.rf.gate = make(chan struct{})
	e.rf.once = sync.Once{}
	for len(e.rf.started) > 0 {
		<-e.rf.started
	}
	first := make(chan *http.Response, 1)
	go func() { first <- e.switchTo(0, "m10", "146") }()
	<-e.rf.started // the edit is rendering and holds the slot

	e.wantError(e.post(text("project", "third"), text("decklistText", deck2)), 409, "busy")
	e.wantError(e.switchTo(1, "m10", "147"), 409, "busy")
	e.wantError(e.putArtwork("/api/jobs/job1/cards/1/artwork/0", file("artwork", "a.png", pngBytes(t))), 409, "busy")
	// Reads are not blocked.
	r := e.get("/api/jobs/job1/cards/1/thumbnail")
	if r.StatusCode != http.StatusOK {
		t.Errorf("thumbnail during an edit = %d", r.StatusCode)
	}
	r.Body.Close()

	e.rf.release()
	resp := <-first
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	resp.Body.Close()
	// The slot is free again: a job can start.
	v := e.startJob(text("project", "third"), text("decklistText", deck2))
	e.waitDone(v.ID)
}

// A bad upload is answered before the edit slot matters (404, then 400/413, then 409),
// and an upload that is still being sent does not hold the slot.
func TestUploadIsReadBeforeTheEditSlot(t *testing.T) {
	e, _ := setupEdit(t, nil, deckEdit)
	e.rf.gate = make(chan struct{})
	e.rf.once = sync.Once{}
	for len(e.rf.started) > 0 {
		<-e.rf.started
	}
	first := make(chan *http.Response, 1)
	go func() { first <- e.switchTo(0, "m10", "146") }()
	<-e.rf.started // an edit holds the slot

	path := "/api/jobs/job1/cards/1/artwork/0"
	e.wantError(e.putArtwork(path, file("artwork", "a.png", []byte("not an image"))), 400, "invalid_artwork")
	e.wantError(e.putArtwork(path, file("artwork", "a.png", pngBytes(t))), 409, "busy")
	e.rf.release()
	resp := <-first
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	resp.Body.Close()

	// A half-sent upload does not occupy the slot: a job can start meanwhile.
	pr, pw := io.Pipe()
	req, err := http.NewRequest(http.MethodPut, e.srv.URL+path, pr)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "multipart/form-data; boundary=xyz")
	done := make(chan struct{})
	go func() {
		defer close(done)
		if r, err := http.DefaultClient.Do(req); err == nil {
			r.Body.Close()
		}
	}()
	if _, err := pw.Write([]byte("--xyz\r\nContent-Disposition: form-data; name=\"artwork\"; filename=\"a.png\"\r\n\r\npartial")); err != nil {
		t.Fatal(err)
	}
	v := e.startJob(text("project", "third"), text("decklistText", deck2))
	e.waitDone(v.ID)
	pw.CloseWithError(errors.New("client gone"))
	<-done
}

// Card image and thumbnail endpoints ignore ?v= and serve the re-rendered file.
func TestImagesAfterEditServeNewPixels(t *testing.T) {
	e, _ := setupEdit(t, nil, deckEdit)
	grey := func(resp *http.Response) uint8 {
		t.Helper()
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		img, _, err := image.Decode(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		r, _, _, _ := img.At(5, 5).RGBA()
		return uint8(r >> 8)
	}
	if g := grey(e.get("/api/jobs/job1/cards/0/image")); g < 0x70 {
		t.Fatalf("before: grey %#x", g)
	}
	grey(e.get("/api/jobs/job1/cards/0/thumbnail")) // fill the thumbnail cache
	e.api.jobByID("job1").plCfg.Render = func(render.Card, image.Image, ...render.Option) (*image.RGBA, error) {
		img := image.NewRGBA(image.Rect(0, 0, 164, 224))
		for i := range img.Pix {
			img.Pix[i] = 0x10
		}
		return img, nil
	}
	resp := e.switchTo(0, "m10", "146")
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	resp.Body.Close()
	for _, u := range []string{
		"/api/jobs/job1/cards/0/image", "/api/jobs/job1/cards/0/image?v=1", "/api/jobs/job1/cards/0/image?v=999",
		"/api/jobs/job1/cards/0/thumbnail", "/api/jobs/job1/cards/0/thumbnail?v=1",
	} {
		if g := grey(e.get(u)); g > 0x30 {
			t.Errorf("GET %s: grey %#x, want the new image", u, g)
		}
	}
	// The untouched card keeps its old image.
	if g := grey(e.get("/api/jobs/job1/cards/1/image")); g < 0x70 {
		t.Errorf("card 1 grey %#x", g)
	}
}

// Clearing removes the exact and the sanitized file of the face and nothing else.
func TestClearArtworkLeavesOtherFiles(t *testing.T) {
	e, _ := setupEdit(t, nil, deckEdit)
	dir := e.projectFile("artworks")
	for _, n := range []string{"Card A.png", "card_a.png", "Card B.png", "Card AB.png", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, n), pngBytes(t), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	resp := e.do(http.MethodDelete, "/api/jobs/job1/cards/0/artwork/0", "", nil)
	if resp.StatusCode != http.StatusOK {
		e.wantError(resp, 200, "")
		return
	}
	resp.Body.Close()
	for n, want := range map[string]bool{
		"Card A.png": false, "card_a.png": false, "Card B.png": true, "Card AB.png": true, "notes.txt": true,
	} {
		e.mustExist(filepath.Join(dir, n), want)
	}
}

// A card that is still pending (job running) cannot be edited or read: 404.
func TestEditOfPendingCard(t *testing.T) {
	e := newEnv(t, envOpts{gated: true, source: newEditSource()})
	resp := e.post(text("project", "deck"), text("decklistText", deckEdit))
	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK {
		e.wantError(resp, 202, "")
		return
	}
	resp.Body.Close()
	<-e.rf.started // renders are held, cards are pending
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/jobs/job1/cards/0/artwork"},
		{http.MethodGet, "/api/jobs/job1/cards/0/printings"},
		{http.MethodDelete, "/api/jobs/job1/cards/0/artwork/0"},
	} {
		e.wantError(e.do(tc.method, tc.path, "", nil), 404, "not_found")
	}
	e.wantError(e.switchTo(0, "m10", "146"), 404, "not_found")
	e.wantError(e.putArtwork("/api/jobs/job1/cards/0/artwork/0", file("artwork", "a.png", pngBytes(t))), 404, "not_found")
	e.rf.release()
	e.waitDone("job1")
}

func TestMapPrintingsWithoutCurrentIllustration(t *testing.T) {
	list := []scryfall.Card{{Set: "a", CollectorNumber: "1", ImageURIs: &scryfall.ImageURIs{Normal: "u"}}}
	got := mapPrintings(scryfall.Card{}, list)
	if len(got) != 1 || got[0].Current {
		t.Errorf("got %+v, want one printing that is not current", got)
	}
}

func TestUsableFileName(t *testing.T) {
	for name, want := range map[string]bool{
		"Card A": true, "Who/What": false, `a\b`: false, "..": false, ".": false, "": false,
		strings.Repeat("x", 252): false, strings.Repeat("x", 251): true,
	} {
		if usableFileName(name) != want {
			t.Errorf("usableFileName(%q) = %v", name, !want)
		}
	}
}

func TestThumbCacheDropPath(t *testing.T) {
	c := newThumbCache(10, 1)
	c.put("/a.png|1|2", []byte("x"))
	c.put("/a.png|3|4", []byte("y"))
	c.put("/ab.png|1|2", []byte("z"))
	c.dropPath("/a.png")
	if _, ok := c.get("/a.png|1|2"); ok {
		t.Error("entry of /a.png kept")
	}
	if _, ok := c.get("/ab.png|1|2"); !ok {
		t.Error("entry of /ab.png dropped")
	}
	if len(c.order) != 1 {
		t.Errorf("order = %v", c.order)
	}
}

package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/render"
	"cardconjurer-automation/pkg/scryfall"
)

// fakeSource resolves every printing except the collector numbers in missing.
type fakeSource struct{ missing map[string]bool }

func (f fakeSource) Lookup(_ context.Context, ids []scryfall.Identifier) (scryfall.LookupResult, error) {
	res := scryfall.LookupResult{Cards: map[scryfall.Identifier]scryfall.Card{}, Failed: map[scryfall.Identifier]error{}}
	for _, id := range ids {
		k := id.Key()
		if f.missing[k.CollectorNumber] {
			res.NotFound = append(res.NotFound, k)
			continue
		}
		res.Cards[k] = scryfall.Card{
			ID: "id" + k.CollectorNumber, Name: "n" + k.CollectorNumber, Layout: "normal",
			Set: k.Set, CollectorNumber: k.CollectorNumber, TypeLine: "Creature", Artist: "A",
		}
		if k.CollectorNumber == "dfc" { // a transform card
			art := &scryfall.ImageURIs{ArtCrop: "https://cards.scryfall.io/art_crop/x.jpg"}
			res.Cards[k] = scryfall.Card{
				ID: "id-dfc", Name: "Delver of Secrets // Insectile Aberration", Layout: "transform",
				Set: k.Set, CollectorNumber: k.CollectorNumber,
				CardFaces: []scryfall.CardFace{
					{Name: "Delver of Secrets", TypeLine: "Creature — Human Wizard", Colors: []string{"U"}, Artist: "A", ImageURIs: art},
					{Name: "Insectile Aberration", TypeLine: "Creature — Human Insect", Colors: []string{"U"}, Artist: "A", ImageURIs: art},
				},
			}
		}
	}
	return res, nil
}

func (fakeSource) Printings(context.Context, string) ([]scryfall.Card, error) { return nil, nil }

func (fakeSource) OldestPrinting(context.Context, string) (scryfall.Card, error) {
	return scryfall.Card{}, scryfall.ErrNotFound
}

func (fakeSource) UnstampedPrinting(_ context.Context, c scryfall.Card) (scryfall.Card, bool, error) {
	return c, false, nil
}

func (fakeSource) ArtCrop(context.Context, scryfall.Card) (image.Image, string, error) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.White)
	return img, "art", nil
}

// fakeRender records its calls and can hold every render until gate is closed.
type fakeRender struct {
	mu        sync.Mutex
	cards     []render.Card
	optCounts []int
	gate      chan struct{}
	once      sync.Once
	started   chan struct{}
}

func newFakeRender(gated bool) *fakeRender {
	f := &fakeRender{started: make(chan struct{}, 64)}
	if gated {
		f.gate = make(chan struct{})
	}
	return f
}

func (f *fakeRender) Render(c render.Card, _ image.Image, opts ...render.Option) (*image.RGBA, error) {
	f.mu.Lock()
	f.cards = append(f.cards, c)
	f.optCounts = append(f.optCounts, len(opts))
	f.mu.Unlock()
	f.started <- struct{}{}
	if f.gate != nil {
		<-f.gate
	}
	img := image.NewRGBA(image.Rect(0, 0, 164, 224))
	for i := range img.Pix {
		img.Pix[i] = 0x80
	}
	return img, nil
}

// release lets all held renders go. It is safe to call more than once.
func (f *fakeRender) release() {
	if f.gate != nil {
		f.once.Do(func() { close(f.gate) })
	}
}

type env struct {
	t    *testing.T
	api  *Api
	srv  *httptest.Server
	dir  string
	rf   *fakeRender
	next int
}

type envOpts struct {
	gated    bool
	missing  map[string]bool
	frontend string
	ping     time.Duration
	source   scryfall.Source // nil: fakeSource{missing}
}

func newEnv(t *testing.T, o envOpts) *env {
	t.Helper()
	e := &env{t: t, dir: t.TempDir(), rf: newFakeRender(o.gated)}
	var src scryfall.Source = fakeSource{missing: o.missing}
	if o.source != nil {
		src = o.source
	}
	a, err := New(Config{
		ProjectsDir:    e.dir,
		FrontendDir:    o.frontend,
		Scryfall:       src,
		Render:         e.rf.Render,
		DefaultWorkers: 3,
		PingInterval:   o.ping,
		Now:            func() time.Time { return time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC) },
		NewID:          func() string { e.next++; return fmt.Sprintf("job%d", e.next) },
	}, zap.NewNop().Sugar())
	if err != nil {
		t.Fatal(err)
	}
	e.api = a
	e.srv = httptest.NewServer(a.Handler())
	t.Cleanup(func() {
		// No test may leak a running job: it would keep writing into the temp dir.
		e.rf.release()
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := a.Shutdown(ctx); err != nil {
			t.Errorf("cleanup shutdown: %v", err)
		}
		e.srv.Close()
	})
	return e
}

const deck2 = "count,name,set,number\n1,Card A,7ed,1\n1,Card B,7ed,2\n"

type part struct {
	name, filename string
	data           []byte
}

func text(name, value string) part { return part{name: name, data: []byte(value)} }
func file(name, filename string, data []byte) part {
	return part{name: name, filename: filename, data: data}
}

func multipartBody(t *testing.T, parts []part) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, p := range parts {
		var w io.Writer
		var err error
		if p.filename == "" {
			w, err = mw.CreateFormField(p.name)
		} else {
			h := textproto.MIMEHeader{}
			h.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, p.name, p.filename))
			h.Set("Content-Type", "application/octet-stream")
			w, err = mw.CreatePart(h)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(p.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf, mw.FormDataContentType()
}

func (e *env) post(parts ...part) *http.Response {
	e.t.Helper()
	body, ctype := multipartBody(e.t, parts)
	resp, err := http.Post(e.srv.URL+"/api/jobs", ctype, body)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp
}

func (e *env) get(path string) *http.Response {
	e.t.Helper()
	resp, err := http.Get(e.srv.URL + path)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp
}

func (e *env) postPath(path string) *http.Response {
	e.t.Helper()
	resp, err := http.Post(e.srv.URL+path, "application/json", nil)
	if err != nil {
		e.t.Fatal(err)
	}
	return resp
}

func decodeJSON(t *testing.T, resp *http.Response, v any) {
	t.Helper()
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatalf("decode body: %v", err)
	}
}

// jobView is the generic decoded Job.
type jobView struct {
	ID          string `json:"id"`
	Project     string `json:"project"`
	State       string `json:"state"`
	CreatedAt   string `json:"createdAt"`
	FinishedAt  *string
	Interrupted bool `json:"interrupted"`
	Total       int  `json:"total"`
	Options     struct {
		BottomText *string `json:"bottomText"`
		Cardback   *string `json:"cardback"`
		Workers    int     `json:"workers"`
		Filter     string  `json:"cardsFilter"`
	} `json:"options"`
	Summary map[string]int `json:"summary"`
	XML     struct {
		Written bool    `json:"written"`
		URL     *string `json:"url"`
		Error   *string `json:"error"`
	} `json:"xml"`
	Cards []struct {
		Index        int     `json:"index"`
		Name         string  `json:"name"`
		Status       string  `json:"status"`
		Error        *string `json:"error"`
		ImageURL     *string `json:"imageUrl"`
		ThumbnailURL *string `json:"thumbnailUrl"`
		BackName     *string `json:"backName"`
		BackImageURL *string `json:"backImageUrl"`
		BackThumbURL *string `json:"backThumbnailUrl"`
	} `json:"cards"`
}

type errView struct {
	Error struct {
		Code    string  `json:"code"`
		Message string  `json:"message"`
		JobID   *string `json:"jobId"`
	} `json:"error"`
}

func (e *env) startJob(parts ...part) jobView {
	e.t.Helper()
	resp := e.post(parts...)
	if resp.StatusCode != http.StatusAccepted {
		var ev errView
		decodeJSON(e.t, resp, &ev)
		e.t.Fatalf("POST status = %d (%+v), want 202", resp.StatusCode, ev.Error)
	}
	if loc := resp.Header.Get("Location"); !strings.HasPrefix(loc, "/api/jobs/") {
		e.t.Errorf("Location = %q", loc)
	}
	var v jobView
	decodeJSON(e.t, resp, &v)
	return v
}

func (e *env) waitDone(id string) {
	e.t.Helper()
	j := e.api.jobByID(id)
	if j == nil {
		e.t.Fatalf("job %q unknown", id)
	}
	select {
	case <-j.done:
	case <-time.After(15 * time.Second):
		e.t.Fatalf("job %q did not finish", id)
	}
}

func (e *env) job(id string) jobView {
	e.t.Helper()
	resp := e.get("/api/jobs/" + id)
	if resp.StatusCode != http.StatusOK {
		e.t.Fatalf("GET job status = %d", resp.StatusCode)
	}
	var v jobView
	decodeJSON(e.t, resp, &v)
	return v
}

func (e *env) wantError(resp *http.Response, status int, code string) errView {
	e.t.Helper()
	var ev errView
	decodeJSON(e.t, resp, &ev)
	if resp.StatusCode != status || ev.Error.Code != code {
		e.t.Errorf("got %d %q (%s), want %d %q", resp.StatusCode, ev.Error.Code, ev.Error.Message, status, code)
	}
	if ev.Error.Message == "" {
		e.t.Error("error message is empty")
	}
	return ev
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func jpgBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDefaults(t *testing.T) {
	e := newEnv(t, envOpts{})
	var d struct {
		Workers    int    `json:"workers"`
		MaxWorkers int    `json:"maxWorkers"`
		BottomText string `json:"bottomText"`
	}
	decodeJSON(t, e.get("/api/defaults"), &d)
	if d.Workers != 3 || d.MaxWorkers != 64 || d.BottomText != render.DefaultBottomLine {
		t.Errorf("defaults = %+v", d)
	}
}

func TestCreateJobWithDecklistText(t *testing.T) {
	e := newEnv(t, envOpts{})
	v := e.startJob(text("project", "My Deck!"), text("decklistText", deck2))
	if v.ID != "job1" || v.Project != "my_deck" || v.State != "running" || v.Total != 2 {
		t.Errorf("job = %+v", v)
	}
	if v.CreatedAt != "2026-12-31T10:00:00Z" || v.FinishedAt != nil {
		t.Errorf("createdAt = %q finishedAt = %v", v.CreatedAt, v.FinishedAt)
	}
	if v.Options.Workers != 3 || v.Options.Cardback != nil {
		t.Errorf("options = %+v", v.Options)
	}
	if v.Options.BottomText == nil || *v.Options.BottomText != render.DefaultBottomLine {
		t.Errorf("bottomText = %v, want the default", v.Options.BottomText)
	}
	if len(v.Cards) != 2 || v.Cards[0].Name != "Card A" || v.Cards[0].Status != "pending" {
		t.Errorf("cards = %+v", v.Cards)
	}

	e.waitDone(v.ID)
	done := e.job(v.ID)
	if done.State != "done" || done.FinishedAt == nil || done.Summary["rendered"] != 2 || done.Summary["pending"] != 0 {
		t.Errorf("done job = %+v", done)
	}
	if !done.XML.Written || done.XML.URL == nil || *done.XML.URL != "/api/jobs/job1/order.xml" {
		t.Errorf("xml = %+v", done.XML)
	}
	for _, c := range done.Cards {
		if c.ImageURL == nil || c.ThumbnailURL == nil {
			t.Errorf("card %d has no urls", c.Index)
		}
	}

	proj := filepath.Join(e.dir, "my_deck")
	got, err := os.ReadFile(filepath.Join(proj, "my_deck.csv"))
	if err != nil || string(got) != deck2 {
		t.Errorf("csv = %q, %v", got, err)
	}
	for _, p := range []string{"artworks", "cards", "my_deck.xml", "cards/my_deck_card_a_7ed_1.png"} {
		if _, err := os.Stat(filepath.Join(proj, p)); err != nil {
			t.Errorf("missing %s: %v", p, err)
		}
	}
	if _, err := os.Stat(filepath.Join(proj, "cardback.png")); !os.IsNotExist(err) {
		t.Errorf("unexpected cardback: %v", err)
	}
}

func TestCreateJobWithDecklistFile(t *testing.T) {
	e := newEnv(t, envOpts{})
	v := e.startJob(text("project", "deck"), file("decklist", "deck.csv", []byte(deck2)))
	e.waitDone(v.ID)
	if got := e.job(v.ID); got.Summary["rendered"] != 2 {
		t.Errorf("summary = %v", got.Summary)
	}
}

func TestCreateJobCardsFilter(t *testing.T) {
	e := newEnv(t, envOpts{})
	v := e.startJob(text("project", "deck"), text("decklistText", deck2), text("cardsFilter", " Card B "))
	e.waitDone(v.ID)
	got := e.job(v.ID)
	if got.Total != 1 || len(got.Cards) != 1 || got.Cards[0].Name != "Card B" || got.Options.Filter != " Card B " {
		t.Errorf("job = %+v", got)
	}
}

func TestCreateJobValidation(t *testing.T) {
	big := strings.Repeat("x", 100)
	tests := []struct {
		name   string
		parts  []part
		status int
		code   string
		msg    string
	}{
		{"both decklists", []part{text("project", "d"), text("decklistText", deck2), file("decklist", "d.csv", []byte(deck2))}, 400, "invalid_request", ""},
		{"neither decklist", []part{text("project", "d")}, 400, "invalid_request", ""},
		{"missing project", []part{text("decklistText", deck2)}, 400, "invalid_project", ""},
		{"project without letters", []part{text("project", "!!! ---"), text("decklistText", deck2)}, 400, "invalid_project", ""},
		{"bad csv", []part{text("project", "d"), text("decklistText", "1,A,7ed,1\nx,B,7ed,2\n")}, 400, "invalid_decklist", "line 2"},
		{"empty csv", []part{text("project", "d"), text("decklistText", "")}, 400, "invalid_decklist", ""},
		{"header only", []part{text("project", "d"), text("decklistText", "count,name,set,number\n")}, 400, "invalid_decklist", ""},
		{"workers zero", []part{text("project", "d"), text("decklistText", deck2), text("workers", "0")}, 400, "invalid_option", ""},
		{"workers too many", []part{text("project", "d"), text("decklistText", deck2), text("workers", "65")}, 400, "invalid_option", ""},
		{"workers not a number", []part{text("project", "d"), text("decklistText", deck2), text("workers", "many")}, 400, "invalid_option", ""},
		{"bad boolean", []part{text("project", "d"), text("decklistText", deck2), text("skipExisting", "yes")}, 400, "invalid_option", ""},
		{"filter matches nothing", []part{text("project", "d"), text("decklistText", deck2), text("cardsFilter", "Nope")}, 400, "invalid_option", ""},
		{"cardback not an image", []part{text("project", "d"), text("decklistText", deck2), file("cardback", "back.png", []byte(big))}, 400, "invalid_cardback", ""},
		{"decklist too large", []part{text("project", "d"), text("decklistText", strings.Repeat("a", maxDecklistBytes+1))}, 413, "payload_too_large", ""},
		{"decklist file too large", []part{text("project", "d"), file("decklist", "d.csv", bytes.Repeat([]byte("a"), maxDecklistBytes+1))}, 413, "payload_too_large", ""},
		{"cardback too large", []part{text("project", "d"), text("decklistText", deck2), file("cardback", "b.png", bytes.Repeat([]byte("a"), maxCardbackBytes+1))}, 413, "payload_too_large", ""},
		{"body too large", []part{text("project", "d"), text("decklistText", deck2), file("junk", "j.bin", bytes.Repeat([]byte("a"), maxBodyBytes+1))}, 413, "payload_too_large", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, envOpts{})
			ev := e.wantError(e.post(tc.parts...), tc.status, tc.code)
			if tc.msg != "" && !strings.Contains(ev.Error.Message, tc.msg) {
				t.Errorf("message = %q, want containing %q", ev.Error.Message, tc.msg)
			}
			if ev.Error.JobID != nil {
				t.Errorf("jobId = %v, want null", *ev.Error.JobID)
			}
			entries, err := os.ReadDir(e.dir)
			if err != nil || len(entries) != 0 {
				t.Errorf("projects dir must stay empty after a rejected request: %v, %v", entries, err)
			}
		})
	}
}

func TestCreateJobNotMultipart(t *testing.T) {
	e := newEnv(t, envOpts{})
	resp, err := http.Post(e.srv.URL+"/api/jobs", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	e.wantError(resp, 400, "invalid_request")
}

func TestEmptyFileInputsAreAbsent(t *testing.T) {
	e := newEnv(t, envOpts{})
	// What a browser sends for an untouched file input and an empty text area.
	v := e.startJob(text("project", "deck"), text("decklistText", deck2),
		file("decklist", "", nil), file("cardback", "", nil))
	e.waitDone(v.ID)
}

func TestJobRunningConflict(t *testing.T) {
	e := newEnv(t, envOpts{gated: true})
	v := e.startJob(text("project", "deck"), text("decklistText", deck2))
	<-e.rf.started

	ev := e.wantError(e.post(text("project", "other"), text("decklistText", deck2)), 409, "job_running")
	if ev.Error.JobID == nil || *ev.Error.JobID != v.ID {
		t.Errorf("jobId = %v, want %q", ev.Error.JobID, v.ID)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "other")); !os.IsNotExist(err) {
		t.Errorf("rejected request created a folder: %v", err)
	}

	e.rf.release()
	e.waitDone(v.ID)
	next := e.startJob(text("project", "other"), text("decklistText", deck2))
	e.waitDone(next.ID)
}

func TestCardbackRules(t *testing.T) {
	e := newEnv(t, envOpts{})
	proj := filepath.Join(e.dir, "deck")
	run := func(parts ...part) jobView {
		v := e.startJob(append([]part{text("project", "deck"), text("decklistText", deck2)}, parts...)...)
		e.waitDone(v.ID)
		return e.job(v.ID)
	}
	exists := func(name string) bool { return fileExists(filepath.Join(proj, name)) }

	// Upload PNG (content decides, not the name).
	v := run(file("cardback", "back.jpg", pngBytes(t)))
	if v.Options.Cardback == nil || *v.Options.Cardback != "cardback.png" || !exists("cardback.png") {
		t.Errorf("after png upload: cardback = %v", v.Options.Cardback)
	}
	// Upload JPEG: the old PNG is removed.
	v = run(file("cardback", "back.png", jpgBytes(t)))
	if v.Options.Cardback == nil || *v.Options.Cardback != "cardback.jpg" || !exists("cardback.jpg") || exists("cardback.png") {
		t.Errorf("after jpg upload: cardback = %v, png exists = %v", v.Options.Cardback, exists("cardback.png"))
	}
	// No upload: the existing one is reused.
	v = run()
	if v.Options.Cardback == nil || *v.Options.Cardback != "cardback.jpg" {
		t.Errorf("reuse: cardback = %v", v.Options.Cardback)
	}
	// Both exist: PNG is preferred.
	if err := os.WriteFile(filepath.Join(proj, "cardback.png"), pngBytes(t), 0o644); err != nil {
		t.Fatal(err)
	}
	v = run()
	if v.Options.Cardback == nil || *v.Options.Cardback != "cardback.png" {
		t.Errorf("preference: cardback = %v", v.Options.Cardback)
	}
	xml, err := os.ReadFile(filepath.Join(proj, "deck.xml"))
	if err != nil || !strings.Contains(string(xml), "cardback.png") {
		t.Errorf("xml does not reference the cardback: %v", err)
	}
}

func TestBottomTextAndRenderOptions(t *testing.T) {
	tests := []struct {
		name      string
		extra     []part
		wantLine  string
		wantOpts  int
		wantReply *string
	}{
		{"absent", nil, "", 1, strp(render.DefaultBottomLine)},
		{"empty", []part{text("bottomText", "")}, "", 2, nil},
		{"whitespace", []part{text("bottomText", "  \t")}, "", 2, nil},
		{"custom", []part{text("bottomText", "Made at home")}, "Made at home", 1, strp("Made at home")},
		{"dark and modern", []part{text("darkTextOnWhite", "true"), text("modernTap", "true"), text("skipExisting", "false")}, "", 3, strp(render.DefaultBottomLine)},
		{"artist line", []part{text("artistLine", "true")}, "", 0, strp(render.DefaultBottomLine)},
		{"artist line false", []part{text("artistLine", "false")}, "", 1, strp(render.DefaultBottomLine)},
		{"artist line blank", []part{text("artistLine", "  ")}, "", 1, strp(render.DefaultBottomLine)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, envOpts{})
			v := e.startJob(append([]part{text("project", "deck"), text("decklistText", "1,A,7ed,1\n"), text("workers", "1")}, tc.extra...)...)
			e.waitDone(v.ID)
			got := e.job(v.ID)
			if (got.Options.BottomText == nil) != (tc.wantReply == nil) ||
				(tc.wantReply != nil && *got.Options.BottomText != *tc.wantReply) {
				t.Errorf("options.bottomText = %v, want %v", got.Options.BottomText, tc.wantReply)
			}
			e.rf.mu.Lock()
			defer e.rf.mu.Unlock()
			if len(e.rf.cards) != 1 {
				t.Fatalf("render calls = %d, want 1", len(e.rf.cards))
			}
			if e.rf.cards[0].BottomLine != tc.wantLine || e.rf.optCounts[0] != tc.wantOpts {
				t.Errorf("BottomLine = %q, options = %d; want %q, %d", e.rf.cards[0].BottomLine, e.rf.optCounts[0], tc.wantLine, tc.wantOpts)
			}
		})
	}
}

func strp(s string) *string { return &s }

// sseReader parses a text/event-stream body.
type sseReader struct{ sc *bufio.Scanner }

type sseItem struct {
	event, data, comment string
}

func newSSEReader(r io.Reader) *sseReader { return &sseReader{sc: bufio.NewScanner(r)} }

func (r *sseReader) next() (sseItem, bool) {
	var it sseItem
	seen := false
	for r.sc.Scan() {
		line := r.sc.Text()
		switch {
		case line == "":
			if seen {
				return it, true
			}
		case strings.HasPrefix(line, ":"):
			it.comment = line
			return it, true
		case strings.HasPrefix(line, "event: "):
			it.event, seen = strings.TrimPrefix(line, "event: "), true
		case strings.HasPrefix(line, "data: "):
			it.data, seen = strings.TrimPrefix(line, "data: "), true
		}
	}
	return it, false
}

func TestSSESequence(t *testing.T) {
	e := newEnv(t, envOpts{gated: true})
	v := e.startJob(text("project", "deck"), text("decklistText", deck2), text("workers", "1"))
	<-e.rf.started

	resp := e.get("/api/jobs/" + v.ID + "/events")
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("Content-Type = %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("Cache-Control = %q", cc)
	}
	rd := newSSEReader(resp.Body)

	it, ok := rd.next()
	if !ok || it.event != "snapshot" {
		t.Fatalf("first event = %+v, %v", it, ok)
	}
	var snap jobView
	if err := json.Unmarshal([]byte(it.data), &snap); err != nil || snap.State != "running" || snap.Summary["pending"] != 2 {
		t.Errorf("snapshot = %+v, %v", snap, err)
	}

	e.rf.release()
	for i := 0; i < 2; i++ {
		it, ok = rd.next()
		if !ok || it.event != "card" {
			t.Fatalf("event %d = %+v, %v; want card", i, it, ok)
		}
		var ce struct {
			Card struct {
				Index  int
				Status string
			} `json:"card"`
			Summary map[string]int `json:"summary"`
			State   string         `json:"state"`
		}
		if err := json.Unmarshal([]byte(it.data), &ce); err != nil {
			t.Fatal(err)
		}
		if ce.Card.Index != i || ce.Card.Status != "rendered" || ce.State != "running" || ce.Summary["rendered"] != i+1 {
			t.Errorf("card event %d = %+v", i, ce)
		}
	}
	it, ok = rd.next()
	if !ok || it.event != "done" {
		t.Fatalf("last event = %+v, %v; want done", it, ok)
	}
	var done jobView
	if err := json.Unmarshal([]byte(it.data), &done); err != nil || done.State != "done" || !done.XML.Written {
		t.Errorf("done = %+v, %v", done, err)
	}
	if _, more := rd.next(); more {
		t.Error("stream must close after done")
	}
}

func TestSSEPing(t *testing.T) {
	e := newEnv(t, envOpts{gated: true, ping: 5 * time.Millisecond})
	v := e.startJob(text("project", "deck"), text("decklistText", deck2))
	<-e.rf.started
	resp := e.get("/api/jobs/" + v.ID + "/events")
	defer resp.Body.Close()
	rd := newSSEReader(resp.Body)
	if it, _ := rd.next(); it.event != "snapshot" {
		t.Fatalf("first = %+v", it)
	}
	it, ok := rd.next()
	if !ok || it.comment != ": ping" {
		t.Errorf("got %+v, %v; want a ping comment", it, ok)
	}
	e.rf.release()
	e.waitDone(v.ID)
}

func TestSSEFinishedJob(t *testing.T) {
	e := newEnv(t, envOpts{})
	v := e.startJob(text("project", "deck"), text("decklistText", deck2))
	e.waitDone(v.ID)
	resp := e.get("/api/jobs/" + v.ID + "/events")
	defer resp.Body.Close()
	rd := newSSEReader(resp.Body)
	var names []string
	for {
		it, ok := rd.next()
		if !ok {
			break
		}
		names = append(names, it.event)
	}
	if strings.Join(names, ",") != "snapshot,done" {
		t.Errorf("events = %v, want snapshot,done", names)
	}
}

func TestSSEClientDisconnectDoesNotBlockJob(t *testing.T) {
	e := newEnv(t, envOpts{gated: true})
	v := e.startJob(text("project", "deck"), text("decklistText", deck2))
	<-e.rf.started
	resp := e.get("/api/jobs/" + v.ID + "/events")
	rd := newSSEReader(resp.Body)
	rd.next() // snapshot
	resp.Body.Close()
	e.rf.release()
	e.waitDone(v.ID)
}

func TestSubscriberQueueNeverBlocks(t *testing.T) {
	s := newSubscriber()
	for i := 0; i < 1000; i++ {
		s.push(event{payload: []byte{byte(i)}})
	}
	if got := s.drain(); len(got) != 1000 || got[999].payload[0] != byte(999%256) {
		t.Errorf("drained %d events", len(got))
	}
}

func TestUnknownJob(t *testing.T) {
	e := newEnv(t, envOpts{})
	for _, p := range []string{"/api/jobs/nope", "/api/jobs/nope/events", "/api/jobs/nope/order.xml",
		"/api/jobs/nope/cards/0/image", "/api/jobs/nope/cards/0/thumbnail"} {
		e.wantError(e.get(p), 404, "not_found")
	}
	e.wantError(e.postPath("/api/jobs/nope/stop"), 404, "not_found")
	e.wantError(e.get("/api/nothing/here"), 404, "not_found")
}

func TestStop(t *testing.T) {
	e := newEnv(t, envOpts{gated: true})
	deck := "1,A,7ed,1\n1,B,7ed,2\n1,C,7ed,3\n"
	v := e.startJob(text("project", "deck"), text("decklistText", deck), text("workers", "1"))
	<-e.rf.started

	// While the card is in flight nothing is available yet.
	e.wantError(e.get("/api/jobs/"+v.ID+"/cards/0/image"), 404, "not_found")
	e.wantError(e.get("/api/jobs/"+v.ID+"/order.xml"), 404, "not_found")

	var stopped jobView
	resp := e.postPath("/api/jobs/" + v.ID + "/stop")
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("stop status = %d", resp.StatusCode)
	}
	decodeJSON(t, resp, &stopped)
	if stopped.State != "stopping" || !stopped.Interrupted {
		t.Errorf("after stop: state = %q interrupted = %v", stopped.State, stopped.Interrupted)
	}
	if got := e.job(v.ID); got.State != "stopping" {
		t.Errorf("GET state = %q, want stopping", got.State)
	}
	if resp := e.postPath("/api/jobs/" + v.ID + "/stop"); resp.StatusCode != http.StatusAccepted {
		t.Errorf("second stop status = %d, want 202", resp.StatusCode)
	}

	e.rf.release()
	e.waitDone(v.ID)
	done := e.job(v.ID)
	if done.State != "done" || !done.Interrupted || done.Summary["rendered"] != 1 || done.Summary["notProcessed"] != 2 || done.Summary["pending"] != 0 {
		t.Errorf("done = %+v", done)
	}
	if done.Cards[1].Status != "not_processed" || done.Cards[1].ImageURL != nil {
		t.Errorf("card 1 = %+v", done.Cards[1])
	}
	if !done.XML.Written {
		t.Error("XML must be written for the available card")
	}
	e.wantError(e.postPath("/api/jobs/"+v.ID+"/stop"), 409, "job_not_running")
	e.wantError(e.get("/api/jobs/"+v.ID+"/cards/1/image"), 404, "not_found")
}

func TestImageThumbnailAndOrder(t *testing.T) {
	e := newEnv(t, envOpts{missing: map[string]bool{"2": true}})
	v := e.startJob(text("project", "deck"), text("decklistText", deck2))
	e.waitDone(v.ID)
	done := e.job(v.ID)
	if done.Summary["rendered"] != 1 || done.Summary["failed"] != 1 {
		t.Fatalf("summary = %v", done.Summary)
	}
	if done.Cards[1].Status != "failed" || done.Cards[1].Error == nil || done.Cards[1].ImageURL != nil {
		t.Errorf("failed card = %+v", done.Cards[1])
	}

	resp := e.get(*done.Cards[0].ImageURL)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || resp.Header.Get("Last-Modified") == "" {
		t.Errorf("image: %d %q lm=%q", resp.StatusCode, resp.Header.Get("Content-Type"), resp.Header.Get("Last-Modified"))
	}
	img, err := png.Decode(resp.Body)
	resp.Body.Close()
	if err != nil || img.Bounds().Dx() != 164 {
		t.Errorf("decode image: %v", err)
	}

	resp = e.get(*done.Cards[0].ThumbnailURL)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" {
		t.Errorf("thumbnail: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	th, err := jpeg.Decode(resp.Body)
	resp.Body.Close()
	if err != nil || th.Bounds().Dx() != 375 || th.Bounds().Dy() != 525 {
		t.Errorf("thumbnail decode: %v, bounds %v", err, th.Bounds())
	}
	// A second request is served from the cache and is identical.
	if resp := e.get(*done.Cards[0].ThumbnailURL); resp.StatusCode != 200 {
		t.Errorf("cached thumbnail status = %d", resp.StatusCode)
	} else {
		resp.Body.Close()
	}
	// Nothing was written into the project folder besides the known files.
	entries, err := os.ReadDir(filepath.Join(e.dir, "deck"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, en := range entries {
		names = append(names, en.Name())
	}
	if strings.Join(names, ",") != "artworks,cards,deck.csv,deck.xml,settings.json" {
		t.Errorf("project folder = %v", names)
	}

	for _, p := range []string{"1", "2", "-1", "abc", "99999999999999999999"} {
		e.wantError(e.get("/api/jobs/"+v.ID+"/cards/"+p+"/image"), 404, "not_found")
		e.wantError(e.get("/api/jobs/"+v.ID+"/cards/"+p+"/thumbnail"), 404, "not_found")
	}

	resp = e.get(*done.XML.URL)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/xml") ||
		resp.Header.Get("Content-Disposition") != `attachment; filename="deck.xml"` || !bytes.Contains(body, []byte("<order>")) {
		t.Errorf("order.xml: %d %q %q", resp.StatusCode, resp.Header.Get("Content-Type"), resp.Header.Get("Content-Disposition"))
	}
}

func TestImageMissingOnDisk(t *testing.T) {
	e := newEnv(t, envOpts{})
	v := e.startJob(text("project", "deck"), text("decklistText", "1,A,7ed,1\n"))
	e.waitDone(v.ID)
	if err := os.Remove(filepath.Join(e.dir, "deck", "cards", "deck_a_7ed_1.png")); err != nil {
		t.Fatal(err)
	}
	e.wantError(e.get("/api/jobs/"+v.ID+"/cards/0/image"), 404, "not_found")
	e.wantError(e.get("/api/jobs/"+v.ID+"/cards/0/thumbnail"), 404, "not_found")
}

func TestOrderXMLNotWritten(t *testing.T) {
	e := newEnv(t, envOpts{missing: map[string]bool{"1": true}})
	v := e.startJob(text("project", "deck"), text("decklistText", "1,A,7ed,1\n"))
	e.waitDone(v.ID)
	done := e.job(v.ID)
	if done.XML.Written || done.XML.URL != nil || done.XML.Error != nil {
		t.Errorf("xml = %+v", done.XML)
	}
	e.wantError(e.get("/api/jobs/"+v.ID+"/order.xml"), 404, "not_found")
}

func TestSPA(t *testing.T) {
	front := t.TempDir()
	if err := os.WriteFile(filepath.Join(front, "index.html"), []byte("<html>app</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(front, "main.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := newEnv(t, envOpts{frontend: front})
	tests := []struct{ path, want string }{
		{"/", "<html>app</html>"},
		{"/jobs/abc", "<html>app</html>"},
		{"/main.js", "console.log(1)"},
		{"/../../etc/passwd", "<html>app</html>"},
	}
	for _, tc := range tests {
		resp := e.get(tc.path)
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || string(body) != tc.want {
			t.Errorf("%s: %d %q, want %q", tc.path, resp.StatusCode, body, tc.want)
		}
	}
	e.wantError(e.get("/api/unknown"), 404, "not_found")
}

func TestSPAMissingDir(t *testing.T) {
	e := newEnv(t, envOpts{frontend: filepath.Join(t.TempDir(), "missing")})
	resp := e.get("/")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
	var d map[string]any
	decodeJSON(t, e.get("/api/defaults"), &d)
}

func TestShutdownRejectsNewJobs(t *testing.T) {
	e := newEnv(t, envOpts{})
	if err := e.api.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.wantError(e.post(text("project", "deck"), text("decklistText", deck2)), 500, "internal")
}

func TestMakeThumbnailCropsBleed(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1644, 2244)) // black, opaque below
	for i := 3; i < len(src.Pix); i += 4 {
		src.Pix[i] = 255
	}
	for y := 72; y < 2244-72; y++ {
		for x := 72; x < 1644-72; x++ {
			src.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	data, err := makeThumbnail(&buf)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 375 || b.Dy() != 525 {
		t.Fatalf("size = %v, want 375x525", b)
	}
	for _, pt := range [][2]int{{0, 0}, {374, 524}, {187, 262}} {
		r, g, b, _ := img.At(pt[0], pt[1]).RGBA()
		if r>>8 < 235 || g>>8 < 235 || b>>8 < 235 {
			t.Errorf("pixel %v = %d,%d,%d, want white (bleed not cropped)", pt, r>>8, g>>8, b>>8)
		}
	}
	if _, err := makeThumbnail(strings.NewReader("not a png")); err == nil {
		t.Error("expected an error for a broken PNG")
	}
}

func TestWhitespaceCardsFilterMeansNoFilter(t *testing.T) {
	e := newEnv(t, envOpts{})
	v := e.startJob(text("project", "deck"), text("decklistText", deck2), text("cardsFilter", "  "))
	e.waitDone(v.ID)
	if got := e.job(v.ID); got.Total != 2 {
		t.Errorf("total = %d, want 2", got.Total)
	}
}

func TestEmptyOptionValuesMeanDefault(t *testing.T) {
	e := newEnv(t, envOpts{})
	v := e.startJob(text("project", "deck"), text("decklistText", deck2),
		text("workers", ""), text("skipExisting", ""), text("darkTextOnWhite", " "), text("modernTap", ""))
	if v.Options.Workers != 3 {
		t.Errorf("workers = %d, want the default 3", v.Options.Workers)
	}
	e.waitDone(v.ID)
	e.rf.mu.Lock()
	defer e.rf.mu.Unlock()
	for _, n := range e.rf.optCounts {
		if n != 1 {
			t.Errorf("render options = %d, want 1 (no artist line; booleans default to false)", n)
		}
	}
}

func TestEmptyDecklistTextNextToFileIsIgnored(t *testing.T) {
	e := newEnv(t, envOpts{})
	v := e.startJob(text("project", "deck"), text("decklistText", ""), file("decklist", "d.csv", []byte(deck2)))
	e.waitDone(v.ID)
	if got := e.job(v.ID); got.Total != 2 {
		t.Errorf("total = %d, want 2", got.Total)
	}
}

func TestSSESurvivesServerReadTimeout(t *testing.T) {
	e := newEnv(t, envOpts{gated: true, ping: 20 * time.Millisecond})
	srv := httptest.NewUnstartedServer(e.api.Handler())
	srv.Config.ReadTimeout = 100 * time.Millisecond
	srv.Start()
	defer srv.Close()

	v := e.startJob(text("project", "deck"), text("decklistText", deck2))
	<-e.rf.started
	resp, err := http.Get(srv.URL + "/api/jobs/" + v.ID + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	rd := newSSEReader(resp.Body)
	if it, _ := rd.next(); it.event != "snapshot" {
		t.Fatalf("first = %+v", it)
	}
	start := time.Now()
	for time.Since(start) < 500*time.Millisecond {
		it, ok := rd.next()
		if !ok {
			t.Fatalf("stream cut after %v", time.Since(start))
		}
		if it.comment != ": ping" {
			t.Fatalf("unexpected item %+v", it)
		}
	}
	e.rf.release()
	for {
		it, ok := rd.next()
		if !ok {
			t.Fatal("stream ended without done")
		}
		if it.event == "done" {
			break
		}
	}
}

func TestShutdownAfterFinishKeepsInterruptedFalse(t *testing.T) {
	e := newEnv(t, envOpts{})
	v := e.startJob(text("project", "deck"), text("decklistText", deck2))
	e.waitDone(v.ID)
	if err := e.api.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := e.job(v.ID); got.Interrupted {
		t.Error("a job that finished normally must not be marked interrupted")
	}
}

func TestThumbCacheBound(t *testing.T) {
	c := newThumbCache(2, 1)
	for _, k := range []string{"a", "b", "c"} {
		if _, err := c.build(k, func() ([]byte, error) { return []byte(k), nil }); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := c.get("a"); ok {
		t.Error("oldest entry must be evicted")
	}
	if _, ok := c.get("c"); !ok {
		t.Error("newest entry must stay")
	}
}

package scryfall

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"
)

// oldestAPI serves GET /cards/search with a fixed card list and records the
// queries.
type oldestAPI struct {
	mu      sync.Mutex
	queries []url.Values
	cards   []Card
	status  int // non-zero: answer with this status
	srv     *httptest.Server
}

func newOldestAPI(t *testing.T, cards []Card) *oldestAPI {
	t.Helper()
	a := &oldestAPI{cards: cards}
	a.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		a.queries = append(a.queries, r.URL.Query())
		status, cards := a.status, a.cards
		a.mu.Unlock()
		if r.URL.Path != "/cards/search" {
			http.NotFound(w, r)
			return
		}
		if status != 0 {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"object":"error","status":404,"code":"not_found","details":"nothing"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "has_more": false, "data": cards})
	}))
	t.Cleanup(a.srv.Close)
	return a
}

func (a *oldestAPI) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.queries)
}

func TestOldestPrintingQuery(t *testing.T) {
	const tail = ` game:paper -is:oversized -border:gold -st:memorabilia`
	tests := []struct {
		name, want string
		ok         bool
	}{
		{"Sol Ring", `!"Sol Ring"` + tail, true},
		{`Kongming, "Sleeping Dragon"`, `!'Kongming, "Sleeping Dragon"'` + tail, true},
		{`Both "x" and it's`, "", false},
		{`A\B`, `!"A\B"` + tail, true},
	}
	for _, tc := range tests {
		got, ok := OldestPrintingQuery(tc.name)
		if got != tc.want || ok != tc.ok {
			t.Errorf("OldestPrintingQuery(%q) = %s, %v; want %s, %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

func TestOldestPrintingBothQuotesNoRequest(t *testing.T) {
	api := newOldestAPI(t, nil)
	c := newTestClient(t, api.srv.URL)
	_, err := c.OldestPrinting(t.Context(), `Both "x" and it's`)
	var np *NoPrintingError
	if !errors.As(err, &np) || api.count() != 0 {
		t.Fatalf("err = %v, requests %d", err, api.count())
	}
}

func TestOldestPrintingSendsCollapsedName(t *testing.T) {
	api := newOldestAPI(t, []Card{{Name: "Sol Ring", Set: "lea", CollectorNumber: "269", ReleasedAt: "1993-08-05"}})
	c := newTestClient(t, api.srv.URL)
	if _, err := c.OldestPrinting(t.Context(), " Sol  Ring "); err != nil {
		t.Fatal(err)
	}
	if got := api.queries[0].Get("q"); got != `!"Sol Ring" game:paper -is:oversized -border:gold -st:memorabilia` {
		t.Fatalf("q = %q", got)
	}
}

func TestPickOldest(t *testing.T) {
	c := func(set, num, date string) Card {
		return Card{Set: set, CollectorNumber: num, ReleasedAt: date}
	}
	tests := []struct {
		name  string
		cards []Card
		set   string
		num   string
		found bool
	}{
		{"empty", nil, "", "", false},
		{"earliest date", []Card{c("leb", "270", "1993-10-04"), c("lea", "269", "1993-08-05"), c("2ed", "270", "1993-12-01")}, "lea", "269", true},
		{"alpha forests tie: lowest number", []Card{c("lea", "295", "1993-08-05"), c("lea", "294", "1993-08-05")}, "lea", "294", true},
		{"numeric not text order", []Card{c("s", "10", "2000-01-01"), c("s", "9", "2000-01-01")}, "s", "9", true},
		{"numeric prefix then text", []Card{c("s", "9b", "2000-01-01"), c("s", "9a", "2000-01-01")}, "s", "9a", true},
		{"number before non-number", []Card{c("s", "A1", "2000-01-01"), c("s", "100", "2000-01-01")}, "s", "100", true},
		{"set code last", []Card{c("zzz", "1", "2000-01-01"), c("aaa", "1", "2000-01-01")}, "aaa", "1", true},
		{"unknown date last", []Card{c("a", "1", ""), c("b", "2", "2000-01-01")}, "b", "2", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := PickOldest(tc.cards)
			if ok != tc.found || got.Set != tc.set || got.CollectorNumber != tc.num {
				t.Fatalf("PickOldest = %s %s %v, want %s %s %v", got.Set, got.CollectorNumber, ok, tc.set, tc.num, tc.found)
			}
		})
	}
}

func TestOldestPrintingSearchAndCache(t *testing.T) {
	api := newOldestAPI(t, []Card{
		{Name: "Forest", Set: "lea", CollectorNumber: "295", ReleasedAt: "1993-08-05"},
		{Name: "Forest", Set: "lea", CollectorNumber: "294", ReleasedAt: "1993-08-05"},
		{Name: "Forest", Set: "leb", CollectorNumber: "300", ReleasedAt: "1993-10-04"},
	})
	c := newTestClient(t, api.srv.URL)

	got, err := c.OldestPrinting(t.Context(), "  Forest ")
	if err != nil {
		t.Fatal(err)
	}
	if got.Set != "lea" || got.CollectorNumber != "294" {
		t.Fatalf("got %s %s, want lea 294", got.Set, got.CollectorNumber)
	}
	q := api.queries[0]
	wantQ := map[string]string{
		"q":      `!"Forest" game:paper -is:oversized -border:gold -st:memorabilia`,
		"unique": "prints", "order": "released", "dir": "asc",
	}
	for k, v := range wantQ {
		if q.Get(k) != v {
			t.Errorf("query %s = %q, want %q", k, q.Get(k), v)
		}
	}

	// Different case and spacing: served from the disk cache, no HTTP.
	again, err := c.OldestPrinting(t.Context(), "FOREST")
	if err != nil || again.CollectorNumber != "294" {
		t.Fatalf("second call: %+v, %v", again, err)
	}
	if n := api.count(); n != 1 {
		t.Fatalf("%d requests, want 1 (cache)", n)
	}

	// A new client on the same cache dir also reads it.
	c2 := newTestClient(t, api.srv.URL)
	c2.cacheDir = c.cacheDir
	if _, err := c2.OldestPrinting(t.Context(), "forest"); err != nil || api.count() != 1 {
		t.Fatalf("new client: err %v, requests %d", err, api.count())
	}
}

func TestOldestPrintingNotFound(t *testing.T) {
	api := newOldestAPI(t, nil)
	api.status = http.StatusNotFound
	c := newTestClient(t, api.srv.URL)
	_, err := c.OldestPrinting(t.Context(), "Nonexistent Card")
	var np *NoPrintingError
	if !errors.As(err, &np) || !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want NoPrintingError", err)
	}
	if want := `no paper printing of "Nonexistent Card" found on Scryfall`; err.Error() != want {
		t.Fatalf("message = %q, want %q", err.Error(), want)
	}

	// An empty result list is also not found.
	api.mu.Lock()
	api.status = 0
	api.mu.Unlock()
	if _, err := c.OldestPrinting(t.Context(), "Nonexistent Card"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty list: err = %v", err)
	}
}

func TestOldestPrintingErrorsAndStale(t *testing.T) {
	api := newOldestAPI(t, []Card{{Name: "Sol Ring", Set: "lea", CollectorNumber: "269", ReleasedAt: "1993-08-05"}})
	c := newTestClient(t, api.srv.URL)
	if _, err := c.OldestPrinting(t.Context(), "Sol Ring"); err != nil {
		t.Fatal(err)
	}

	// Expired entry plus a server error: the stale card is served.
	c.now = func() time.Time { return time.Now().Add(30 * 24 * time.Hour) }
	api.mu.Lock()
	api.status = http.StatusBadRequest // not a 404: a Scryfall error
	api.mu.Unlock()
	got, err := c.OldestPrinting(t.Context(), "Sol Ring")
	if err != nil || got.Set != "lea" {
		t.Fatalf("stale: %+v, %v", got, err)
	}

	// No cache for another name: the error propagates.
	_, err = c.OldestPrinting(t.Context(), "Mox Pearl")
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != http.StatusBadRequest {
		t.Fatalf("err = %v, want APIError 400", err)
	}
}

func TestOldestPrintingCancelled(t *testing.T) {
	api := newOldestAPI(t, nil)
	c := newTestClient(t, api.srv.URL)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := c.OldestPrinting(ctx, "Sol Ring")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if api.count() != 0 {
		t.Fatalf("%d requests after cancel", api.count())
	}
}

func TestOldestPrintingEmptyName(t *testing.T) {
	c := newTestClient(t, "http://127.0.0.1:1")
	if _, err := c.OldestPrinting(t.Context(), "  "); err == nil {
		t.Fatal("want error for an empty name")
	}
}

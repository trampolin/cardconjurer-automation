package scryfall

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"
)

// searchAPI serves GET /cards/search in pages of perPage cards.
type searchAPI struct {
	srv     *httptest.Server
	mu      sync.Mutex
	queries []string
	total   int // printings available (ignored when endless)
	perPage int
	endless bool // every page claims there is a next one
	status  int  // non-zero: answer every request with this status
	foreign bool // next_page points at another host
}

func newSearchAPI(t *testing.T, total, perPage int) *searchAPI {
	t.Helper()
	s := &searchAPI{total: total, perPage: perPage}
	s.srv = httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *searchAPI) requestCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queries)
}

func (s *searchAPI) handle(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.queries = append(s.queries, r.URL.RawQuery)
	status := s.status
	s.mu.Unlock()
	if r.URL.Path != "/cards/search" || r.Method != http.MethodGet {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if status != 0 {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"object":"error","status":` + strconv.Itoa(status) + `,"code":"x","details":"y"}`))
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	first := (page - 1) * s.perPage
	n := s.perPage
	if !s.endless && first+n > s.total {
		n = max(0, s.total-first)
	}
	data := make([]Card, n)
	for i := range data {
		num := strconv.Itoa(first + i + 1)
		data[i] = Card{ID: "id" + num, Name: "Card", Layout: "normal", Set: "s" + num, CollectorNumber: num, OracleID: "oracle-1"}
	}
	more := s.endless || first+n < s.total
	resp := map[string]any{"object": "list", "has_more": more, "data": data}
	if more {
		host := "http://" + r.Host
		if s.foreign {
			host = "http://other.invalid"
		}
		resp["next_page"] = fmt.Sprintf("%s/cards/search?page=%d&q=%s", host, page+1, url.QueryEscape(r.URL.Query().Get("q")))
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func TestPrintingsQueryAndPagination(t *testing.T) {
	api := newSearchAPI(t, 5, 2)
	c := newTestClient(t, api.srv.URL)
	cards, err := c.Printings(t.Context(), "oracle-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 5 || cards[0].Set != "s1" || cards[4].Set != "s5" {
		t.Fatalf("got %d printings, first %q, last %q", len(cards), cards[0].Set, cards[len(cards)-1].Set)
	}
	if api.requestCount() != 3 {
		t.Fatalf("requests = %d, want 3 pages", api.requestCount())
	}
	first := api.queries[0]
	for _, want := range []string{"unique=art", "order=released", "dir=desc", "q=oracleid%3Aoracle-1+game%3Apaper"} {
		if !containsQuery(first, want) {
			t.Errorf("first query %q lacks %q", first, want)
		}
	}
}

func containsQuery(q, part string) bool {
	for start := 0; start <= len(q)-len(part); start++ {
		if q[start:start+len(part)] == part && (start == 0 || q[start-1] == '&') {
			return true
		}
	}
	return false
}

func TestPrintingsPageCap(t *testing.T) {
	api := newSearchAPI(t, 0, 3)
	api.endless = true
	c := newTestClient(t, api.srv.URL)
	cards, err := c.Printings(t.Context(), "oracle-1")
	if err != nil {
		t.Fatal(err)
	}
	if api.requestCount() != MaxSearchPages || len(cards) != MaxSearchPages*3 {
		t.Fatalf("requests = %d, cards = %d, want %d pages of 3", api.requestCount(), len(cards), MaxSearchPages)
	}
}

func TestPrintingsNotFoundIsEmptyAndCached(t *testing.T) {
	api := newSearchAPI(t, 0, 2)
	api.status = http.StatusNotFound
	c := newTestClient(t, api.srv.URL)
	for range 2 {
		cards, err := c.Printings(t.Context(), "oracle-1")
		if err != nil || len(cards) != 0 {
			t.Fatalf("cards=%d err=%v, want empty list", len(cards), err)
		}
	}
	if api.requestCount() != 1 {
		t.Errorf("requests = %d, want 1 (second call served from the cache)", api.requestCount())
	}
}

func TestPrintingsFailureAndStaleCache(t *testing.T) {
	api := newSearchAPI(t, 3, 5)
	c := newTestClient(t, api.srv.URL)
	if _, err := c.Printings(t.Context(), "oracle-1"); err != nil {
		t.Fatal(err)
	}
	api.mu.Lock()
	api.status = http.StatusInternalServerError
	api.mu.Unlock()

	// Fresh entry: no request at all.
	before := api.requestCount()
	if cards, err := c.Printings(t.Context(), "oracle-1"); err != nil || len(cards) != 3 || api.requestCount() != before {
		t.Fatalf("fresh: cards=%d err=%v requests=%d->%d", len(cards), err, before, api.requestCount())
	}

	// Expired entry and a failing refetch: the stale list is served.
	c.now = func() time.Time { return time.Now().Add(8 * 24 * time.Hour) }
	if cards, err := c.Printings(t.Context(), "oracle-1"); err != nil || len(cards) != 3 {
		t.Fatalf("stale: cards=%d err=%v", len(cards), err)
	}

	// No cache and a failing search: an error.
	if _, err := c.Printings(t.Context(), "oracle-2"); err == nil {
		t.Fatal("want an error without a cache entry")
	}
}

func TestPrintingsRefusesForeignNextPage(t *testing.T) {
	api := newSearchAPI(t, 4, 2)
	api.foreign = true
	c := newTestClient(t, api.srv.URL)
	if _, err := c.Printings(t.Context(), "oracle-1"); err == nil {
		t.Fatal("want an error for a next_page on another host")
	}
	if api.requestCount() != 1 {
		t.Errorf("requests = %d, want 1", api.requestCount())
	}
}

func TestPrintingsEmptyOracleID(t *testing.T) {
	c := newTestClient(t, "http://127.0.0.1:1")
	if _, err := c.Printings(t.Context(), " "); err == nil {
		t.Fatal("want an error")
	}
}

func TestCardHelpers(t *testing.T) {
	dfc := Card{CardFaces: []CardFace{
		{OracleID: "o", IllustrationID: "i1", Artist: "A", ImageURIs: &ImageURIs{Normal: "front"}},
		{ImageURIs: &ImageURIs{Normal: "back"}},
	}}
	if dfc.EffectiveOracleID() != "o" || dfc.FrontIllustrationID() != "i1" || dfc.FrontArtist() != "A" ||
		dfc.FrontImageNormal() != "front" || dfc.BackImageNormal() != "back" {
		t.Errorf("double-faced helpers wrong: %+v", dfc)
	}
	single := Card{OracleID: "o2", IllustrationID: "i2", Artist: "B", ImageURIs: &ImageURIs{Normal: "n"},
		CardFaces: []CardFace{{Name: "Fire"}, {Name: "Ice"}}}
	if single.EffectiveOracleID() != "o2" || single.FrontIllustrationID() != "i2" || single.FrontArtist() != "B" ||
		single.FrontImageNormal() != "n" || single.BackImageNormal() != "" {
		t.Errorf("single-faced helpers wrong: %+v", single)
	}
}

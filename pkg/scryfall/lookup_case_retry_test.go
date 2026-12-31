package scryfall

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// listCards builds n The List style cards with uppercase numbers "X-0".."X-n-1".
func listCards(n int) []Card {
	cards := make([]Card, n)
	for i := range cards {
		cards[i] = Card{ID: fmt.Sprintf("id%d", i), Name: fmt.Sprintf("Card %d", i), Layout: "normal",
			Set: "plst", CollectorNumber: fmt.Sprintf("X-%d", i)}
	}
	return cards
}

func lowerIDs(n int) []Identifier {
	in := make([]Identifier, n)
	for i := range in {
		in[i] = Identifier{"plst", fmt.Sprintf("x-%d", i)}
	}
	return in
}

func TestLookupRetryChunked(t *testing.T) {
	const n = MaxCollectionChunk + 5
	api := newFakeAPI(t, listCards(n))
	c := newTestClient(t, api.srv.URL)
	res, err := c.Lookup(context.Background(), lowerIDs(n))
	if err != nil || len(res.Cards) != n || len(res.NotFound) != 0 || len(res.Failed) != 0 {
		t.Fatalf("cards=%d notFound=%d failed=%d err=%v", len(res.Cards), len(res.NotFound), len(res.Failed), err)
	}
	var sizes []int
	for _, r := range api.requests() {
		sizes = append(sizes, len(r.ids))
		if len(r.ids) > MaxCollectionChunk {
			t.Errorf("request with %d ids", len(r.ids))
		}
	}
	if want := []int{MaxCollectionChunk, 5, MaxCollectionChunk, 5}; !slices.Equal(sizes, want) {
		t.Errorf("request sizes = %v, want %v", sizes, want)
	}
}

func TestLookupRetryRateLimitedStopsFurtherChunks(t *testing.T) {
	const n = MaxCollectionChunk + 5
	api := newFakeAPI(t, listCards(n))
	api.override = func(n int, w http.ResponseWriter, _ *http.Request) bool {
		// Retry requests carry the uppercase number; rate limit those.
		ids := api.requests()[n-1].ids
		if len(ids) > 0 && strings.HasPrefix(ids[0].CollectorNumber, "X-") {
			rateLimited(w)
			return true
		}
		return false
	}
	c := newTestClient(t, api.srv.URL)
	c.pause = 5 * time.Millisecond
	res, err := c.Lookup(context.Background(), lowerIDs(n))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cards) != 0 || len(res.NotFound) != 0 || len(res.Failed) != n {
		t.Fatalf("cards=%d notFound=%d failed=%d", len(res.Cards), len(res.NotFound), len(res.Failed))
	}
	for k, e := range res.Failed {
		if !isAPIStatus(e, http.StatusTooManyRequests) {
			t.Fatalf("Failed[%v] = %v, want a 429 error", k, e)
		}
	}
	upper := 0
	for _, r := range api.requests() {
		if strings.HasPrefix(r.ids[0].CollectorNumber, "X-") {
			upper++
		}
	}
	if upper != 3 { // one chunk, 1 + 2 retries; the second chunk is never sent
		t.Errorf("retry requests = %d, want 3", upper)
	}
}

func TestLookupRetryErrorServesStale(t *testing.T) {
	api := newFakeAPI(t, plstCards())
	c := newTestClient(t, api.srv.URL)
	key := Identifier{"plst", "8ed-72"}.Key()
	c.writeCard(key, plstCards()[0])
	c.now = func() time.Time { return time.Now().Add(30 * 24 * time.Hour) } // entry is stale
	api.override = func(n int, w http.ResponseWriter, _ *http.Request) bool {
		if n == 1 {
			return false // lowercase request: not found
		}
		http.Error(w, `{"object":"error","status":500,"code":"boom","details":"x"}`, http.StatusInternalServerError)
		return true
	}
	// Remove the card from the fake so the first (lowercase) request misses.
	res, err := c.Lookup(context.Background(), ids("plst", "8ed-72"))
	if err != nil {
		t.Fatal(err)
	}
	if card, err := res.For(key); err != nil || card.Name != "Curiosity" {
		t.Fatalf("For = %v, %v", card.Name, err)
	}
	if len(res.NotFound) != 0 || len(res.Failed) != 0 {
		t.Errorf("NotFound=%v Failed=%v", res.NotFound, res.Failed)
	}
}

func TestLookupRetryErrorWithoutStaleFails(t *testing.T) {
	api := newFakeAPI(t, plstCards())
	api.override = func(n int, w http.ResponseWriter, _ *http.Request) bool {
		if n == 1 {
			return false
		}
		http.Error(w, `{"object":"error","status":500,"code":"boom","details":"x"}`, http.StatusInternalServerError)
		return true
	}
	c := newTestClient(t, api.srv.URL)
	res, err := c.Lookup(context.Background(), ids("plst", "8ed-72"))
	if err != nil || len(res.Failed) != 1 || len(res.NotFound) != 0 || len(res.Cards) != 0 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestLookupCancelDuringRetry(t *testing.T) {
	api := newFakeAPI(t, plstCards())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	api.override = func(n int, _ http.ResponseWriter, _ *http.Request) bool {
		if n == 2 {
			cancel()
		}
		return false
	}
	c := newTestClient(t, api.srv.URL)
	res, err := c.Lookup(ctx, ids("plst", "8ed-72"))
	if err == nil || !errors.Is(err, context.Canceled) {
		// The response may have raced the cancellation; accept a clean success only with the card.
		if err != nil || len(res.Cards) != 1 {
			t.Fatalf("err=%v res=%+v", err, res)
		}
		return
	}
	if len(res.Failed) != 0 || len(res.Cards) != 0 {
		t.Errorf("partial result has Cards=%d Failed=%d", len(res.Cards), len(res.Failed))
	}
}

// assertDisjoint fails when an id is in two result buckets or NotFound has duplicates.
func assertDisjoint(t *testing.T, res LookupResult) {
	t.Helper()
	seen := map[Identifier]string{}
	add := func(k Identifier, bucket string) {
		if prev, ok := seen[k]; ok {
			t.Errorf("%v is in %s and %s", k, prev, bucket)
		}
		seen[k] = bucket
	}
	for k := range res.Cards {
		add(k, "Cards")
	}
	for k := range res.Failed {
		add(k, "Failed")
	}
	for _, k := range res.NotFound {
		add(k, "NotFound")
	}
}

// cancelOnRetryChunk cancels ctx when a request whose first collector number is first
// arrives, and holds that request until the client gives up.
func cancelOnRetryChunk(cancel context.CancelFunc, api *fakeAPI, first string, other func(http.ResponseWriter, string) bool) {
	api.override = func(n int, w http.ResponseWriter, r *http.Request) bool {
		num := api.requests()[n-1].ids[0].CollectorNumber
		if num == first {
			cancel()
			<-r.Context().Done()
			return true
		}
		return other != nil && other(w, num)
	}
}

func TestLookupCancelSecondRetryChunkBuckets(t *testing.T) {
	// Input: a numeric id (never retried) and 80 lettered ids that exist only in uppercase.
	const n = MaxCollectionChunk + 5
	in := append([]Identifier{{"plst", "5"}}, lowerIDs(n)...)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	api := newFakeAPI(t, listCards(n))
	cancelOnRetryChunk(cancel, api, "X-75", nil)
	c := newTestClient(t, api.srv.URL)
	res, err := c.Lookup(ctx, in)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	assertDisjoint(t, res)
	if len(res.Cards) != MaxCollectionChunk || len(res.Failed) != 0 {
		t.Errorf("cards=%d failed=%d", len(res.Cards), len(res.Failed))
	}
	want := []Identifier{{"plst", "5"}}
	for i := MaxCollectionChunk; i < n; i++ {
		want = append(want, Identifier{"plst", fmt.Sprintf("x-%d", i)})
	}
	if !slices.Equal(res.NotFound, want) {
		t.Errorf("NotFound = %v, want %v", res.NotFound, want)
	}
}

func TestLookupCancelAfterFailedRetryChunk(t *testing.T) {
	const n = MaxCollectionChunk + 5
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	api := newFakeAPI(t, listCards(n))
	cancelOnRetryChunk(cancel, api, "X-75", func(w http.ResponseWriter, num string) bool {
		if num == "X-0" { // first retry chunk fails with a non-429 error
			http.Error(w, `{"object":"error","status":500,"code":"boom","details":"x"}`, http.StatusInternalServerError)
			return true
		}
		return false
	})
	c := newTestClient(t, api.srv.URL)
	res, err := c.Lookup(ctx, lowerIDs(n))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	assertDisjoint(t, res)
	if len(res.Cards) != 0 || len(res.Failed) != MaxCollectionChunk || len(res.NotFound) != n-MaxCollectionChunk {
		t.Fatalf("cards=%d failed=%d notFound=%d", len(res.Cards), len(res.Failed), len(res.NotFound))
	}
	if res.NotFound[0] != (Identifier{"plst", "x-75"}) {
		t.Errorf("NotFound = %v", res.NotFound)
	}
}

func TestLookupCancelFirstPassReturnsEarly(t *testing.T) {
	const n = MaxCollectionChunk + 5
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	api := newFakeAPI(t, listCards(n))
	cancelOnRetryChunk(cancel, api, "x-"+"0", nil) // the very first request
	c := newTestClient(t, api.srv.URL)
	res, err := c.Lookup(ctx, lowerIDs(n))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	assertDisjoint(t, res)
	if len(res.Cards)+len(res.Failed)+len(res.NotFound) != 0 || len(api.requests()) != 1 {
		t.Errorf("res=%+v requests=%d", res, len(api.requests()))
	}
}

func TestLookupNotFoundOrderAndDedupMixedCase(t *testing.T) {
	api := newFakeAPI(t, plstCards())
	c := newTestClient(t, api.srv.URL)
	in := []Identifier{
		{"plst", "zz-2"}, {"plst", "8ed-72"}, {"PLST", "ZZ-2"}, {"plst", "99"}, {"plst", "aa-1"}, {"Plst", "zz-2"},
	}
	res, err := c.Lookup(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	want := []Identifier{{"plst", "zz-2"}, {"plst", "99"}, {"plst", "aa-1"}}
	if !slices.Equal(res.NotFound, want) {
		t.Errorf("NotFound = %v, want %v", res.NotFound, want)
	}
	if len(res.Cards) != 1 {
		t.Errorf("cards = %d", len(res.Cards))
	}
	// Initial request: 4 unique ids, first casing wins; retry: only the two lettered misses.
	reqs := api.requests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d", len(reqs))
	}
	var first, second []string
	for _, id := range reqs[0].ids {
		first = append(first, id.CollectorNumber)
	}
	for _, id := range reqs[1].ids {
		second = append(second, id.CollectorNumber)
	}
	if !slices.Equal(first, []string{"zz-2", "8ed-72", "99", "aa-1"}) {
		t.Errorf("first request = %v", first)
	}
	if !slices.Equal(second, []string{"8ED-72", "ZZ-2", "AA-1"}) && !slices.Equal(second, []string{"ZZ-2", "8ED-72", "AA-1"}) {
		t.Errorf("retry request = %v", second)
	}
}

func TestLookupRetryHitIsCachedForLowercase(t *testing.T) {
	api := newFakeAPI(t, plstCards())
	c := newTestClient(t, api.srv.URL)
	if _, err := c.Lookup(context.Background(), ids("plst", "8ed-72")); err != nil {
		t.Fatal(err)
	}
	before := len(api.requests())
	res, err := c.Lookup(context.Background(), ids("plst", "8ed-72"))
	if err != nil || len(res.Cards) != 1 || len(api.requests()) != before {
		t.Fatalf("cards=%d extra requests=%d err=%v", len(res.Cards), len(api.requests())-before, err)
	}
}

func TestLookupLowercaseSuffixSingleRequest(t *testing.T) {
	api := newFakeAPI(t, []Card{{ID: "s1", Name: "Wrath", Layout: "normal", Set: "tst", CollectorNumber: "130s"}})
	c := newTestClient(t, api.srv.URL)
	res, err := c.Lookup(context.Background(), ids("tst", "130s"))
	if err != nil || len(res.Cards) != 1 || len(res.NotFound) != 0 || len(api.requests()) != 1 {
		t.Fatalf("cards=%d notFound=%v reqs=%d err=%v", len(res.Cards), res.NotFound, len(api.requests()), err)
	}
}

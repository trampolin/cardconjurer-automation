package scryfall

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func TestLookupStopsChunksAfter429(t *testing.T) {
	var cards []Card
	var in []Identifier
	for i := range 80 {
		cards = append(cards, Card{ID: "id" + strconv.Itoa(i), Name: "C", Layout: "normal", Set: "tst", CollectorNumber: strconv.Itoa(i)})
		in = append(in, Identifier{"tst", strconv.Itoa(i)})
	}
	api := newFakeAPI(t, cards)
	api.override = func(_ int, w http.ResponseWriter, _ *http.Request) bool { rateLimited(w); return true }
	c := newTestClient(t, api.srv.URL)
	c.pause = 5 * time.Millisecond
	res, err := c.Lookup(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(api.requests()); n != 3 {
		t.Errorf("requests = %d, want 3 (first chunk and its 2 retries only)", n)
	}
	if len(res.Failed) != 80 || len(res.Cards) != 0 {
		t.Fatalf("failed=%d cards=%d", len(res.Failed), len(res.Cards))
	}
	for k, e := range res.Failed {
		if !isAPIStatus(e, 429) {
			t.Errorf("%v: %v", k, e)
		}
	}
}

func TestLookupSkippedChunkUsesStale(t *testing.T) {
	var cards []Card
	var in []Identifier
	for i := range 80 {
		cards = append(cards, Card{ID: "id" + strconv.Itoa(i), Name: "C", Layout: "normal", Set: "tst", CollectorNumber: strconv.Itoa(i)})
		in = append(in, Identifier{"tst", strconv.Itoa(i)})
	}
	api := newFakeAPI(t, cards)
	c := newTestClient(t, api.srv.URL)
	if _, err := c.Lookup(context.Background(), in[75:]); err != nil { // cache the last five
		t.Fatal(err)
	}
	c.now = func() time.Time { return time.Now().Add(30 * 24 * time.Hour) } // everything stale
	api.mu.Lock()
	api.override = func(_ int, w http.ResponseWriter, _ *http.Request) bool { rateLimited(w); return true }
	api.mu.Unlock()
	c.pause = 5 * time.Millisecond
	before := len(api.requests())
	res, err := c.Lookup(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cards) != 5 || len(res.Failed) != 75 {
		t.Errorf("cards=%d failed=%d, want 5 stale and 75 failed", len(res.Cards), len(res.Failed))
	}
	if n := len(api.requests()) - before; n != 3 {
		t.Errorf("requests = %d, want 3", n)
	}
}

func TestBlockLongerThanMaxWaitFailsFast(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	c := newTestClient(t, api.srv.URL)
	if c.maxBlockWait != 5*time.Minute {
		t.Fatalf("default max wait = %v", c.maxBlockWait)
	}
	c.setBlocked(time.Now().Add(time.Hour))
	start := time.Now()
	res, err := c.Lookup(context.Background(), ids("7ed", "253"))
	if err != nil {
		t.Fatal(err)
	}
	e := res.Failed[Identifier{"7ed", "253"}]
	if !errors.Is(e, ErrRateLimited) || !isAPIStatus(e, 429) {
		t.Errorf("err = %v", e)
	}
	if time.Since(start) > time.Second || len(api.requests()) != 0 {
		t.Errorf("took %v, %d requests; want immediate failure without a request", time.Since(start), len(api.requests()))
	}
}

func TestHugeRetryAfterFailsFastAfter429(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	api.override = func(_ int, w http.ResponseWriter, _ *http.Request) bool {
		w.Header().Set("Retry-After", "86400")
		rateLimited(w)
		return true
	}
	c := newTestClient(t, api.srv.URL)
	start := time.Now()
	res, err := c.Lookup(context.Background(), ids("7ed", "253"))
	if err != nil {
		t.Fatal(err)
	}
	if e := res.Failed[Identifier{"7ed", "253"}]; !errors.Is(e, ErrRateLimited) {
		t.Errorf("err = %v", e)
	}
	if time.Since(start) > time.Second || len(api.requests()) != 1 {
		t.Errorf("took %v, %d requests; want 1 request and no sleeping", time.Since(start), len(api.requests()))
	}
}

func TestBlockDurationClamp(t *testing.T) {
	max := time.Duration(maxRetryAfterSeconds) * time.Second
	for _, ra := range []string{"9223372036854775807", "99999999999999999999999", "31536001"} {
		if got := blockDuration(DefaultRateLimitPause, ra); got != max {
			t.Errorf("%s: got %v, want clamp to %v", ra, got, max)
		}
	}
	for _, ra := range []string{"-99999999999999999999999", "-5", "0"} {
		if got := blockDuration(DefaultRateLimitPause, ra); got != DefaultRateLimitPause {
			t.Errorf("%s: got %v", ra, got)
		}
	}
}

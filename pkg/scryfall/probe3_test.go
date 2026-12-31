package scryfall

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"
)

func manyCards(n int) ([]Card, []Identifier) {
	var cards []Card
	var in []Identifier
	for i := range n {
		cards = append(cards, Card{ID: "id" + strconv.Itoa(i), Name: "C", Layout: "normal", Set: "tst", CollectorNumber: strconv.Itoa(i)})
		in = append(in, Identifier{"tst", strconv.Itoa(i)})
	}
	return cards, in
}

func TestLookup429OnFirstChunkRecoveredFetchesRest(t *testing.T) {
	cards, in := manyCards(160) // 3 chunks: 75, 75, 10
	api := newFakeAPI(t, cards)
	api.override = func(n int, w http.ResponseWriter, _ *http.Request) bool {
		if n == 1 {
			rateLimited(w)
			return true
		}
		return false
	}
	c := newTestClient(t, api.srv.URL)
	c.pause = 5 * time.Millisecond
	res, err := c.Lookup(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cards) != 160 || len(res.Failed) != 0 || len(res.NotFound) != 0 {
		t.Errorf("cards=%d failed=%d notfound=%d", len(res.Cards), len(res.Failed), len(res.NotFound))
	}
	if n := len(api.requests()); n != 4 {
		t.Errorf("requests = %d, want 4 (429 + 3 chunks)", n)
	}
}

func TestLookup429MiddleChunkSkipsLaterChunks(t *testing.T) {
	cards, in := manyCards(160)
	api := newFakeAPI(t, cards)
	api.override = func(n int, w http.ResponseWriter, _ *http.Request) bool {
		if n >= 2 { // chunk 1 succeeds, chunk 2 is always limited
			rateLimited(w)
			return true
		}
		return false
	}
	c := newTestClient(t, api.srv.URL)
	c.pause = 5 * time.Millisecond
	res, err := c.Lookup(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cards) != 75 || len(res.Failed) != 85 {
		t.Errorf("cards=%d failed=%d, want 75/85", len(res.Cards), len(res.Failed))
	}
	if n := len(api.requests()); n != 4 {
		t.Errorf("requests = %d, want 4 (chunk 1 + chunk 2 with 2 retries)", n)
	}
	for k, e := range res.Failed {
		if !isAPIStatus(e, 429) {
			t.Errorf("%v: %v", k, e)
		}
	}
}

func TestLongRetryAfterThenSecondLookupSendsNothing(t *testing.T) {
	cards, in := manyCards(3)
	api := newFakeAPI(t, cards)
	api.override = func(_ int, w http.ResponseWriter, _ *http.Request) bool {
		w.Header().Set("Retry-After", "301") // just above DefaultMaxBlockWait
		rateLimited(w)
		return true
	}
	c := newTestClient(t, api.srv.URL)
	if _, err := c.Lookup(context.Background(), in[:1]); err != nil {
		t.Fatal(err)
	}
	before := len(api.requests())
	start := time.Now()
	res, err := c.Lookup(context.Background(), in[1:])
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > time.Second || len(api.requests()) != before {
		t.Errorf("took %v, %d new requests", time.Since(start), len(api.requests())-before)
	}
	if len(res.Failed) != 2 {
		t.Fatalf("failed = %v", res.Failed)
	}
	for k, e := range res.Failed {
		if !errors.Is(e, ErrRateLimited) || !isAPIStatus(e, 429) {
			t.Errorf("%v: %v", k, e)
		}
	}
}

func TestBlockAroundMaxWait(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	c := newTestClient(t, api.srv.URL)
	c.maxBlockWait = 300 * time.Millisecond

	// Below the maximum: waits it out and then succeeds.
	start := time.Now()
	c.setBlocked(start.Add(150 * time.Millisecond))
	res, err := c.Lookup(context.Background(), ids("7ed", "253"))
	if err != nil || len(res.Cards) != 1 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if got := api.requests()[0].at.Sub(start); got < 140*time.Millisecond {
		t.Errorf("request sent after %v, want to wait for the block", got)
	}

	// Above the maximum: immediate failure, no request.
	before := len(api.requests())
	c.setBlocked(time.Now().Add(2 * time.Second))
	start = time.Now()
	res, err = c.Lookup(context.Background(), ids("7ed", "42"))
	if err != nil {
		t.Fatal(err)
	}
	if e := res.Failed[Identifier{"7ed", "42"}]; !errors.Is(e, ErrRateLimited) {
		t.Errorf("err = %v", e)
	}
	if time.Since(start) > 500*time.Millisecond || len(api.requests()) != before {
		t.Errorf("took %v, %d new requests", time.Since(start), len(api.requests())-before)
	}
}

func TestBlockDurationRetryAfterForms(t *testing.T) {
	pause := 30 * time.Second
	future := time.Now().Add(2 * time.Minute).UTC().Format(http.TimeFormat)
	past := time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)
	tests := []struct {
		name, ra string
		min, max time.Duration
	}{
		{"seconds above pause", "120", 120 * time.Second, 120 * time.Second},
		{"seconds below pause", "5", pause, pause},
		{"http date future", future, 100 * time.Second, 121 * time.Second},
		{"http date past", past, pause, pause},
		{"garbage", "soon", pause, pause},
		{"empty", "", pause, pause},
		{"padded", " 90 ", 90 * time.Second, 90 * time.Second},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := blockDuration(pause, tc.ra)
			if got < tc.min || got > tc.max {
				t.Errorf("got %v, want [%v, %v]", got, tc.min, tc.max)
			}
		})
	}
}

func TestKeyLocksCancelRacesAcquire(t *testing.T) {
	var k keyLocks
	var wg sync.WaitGroup
	var held, holders int32
	var mu sync.Mutex
	for i := range 200 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 50 {
				ctx, cancel := context.WithCancel(context.Background())
				if (i+j)%2 == 0 {
					cancel() // already cancelled: races with a free or busy lock
				} else {
					go cancel()
				}
				unlock, err := k.lock(ctx, "k"+strconv.Itoa(i%2))
				if err != nil {
					if !errors.Is(err, context.Canceled) || unlock != nil {
						t.Errorf("err=%v unlock nil=%v", err, unlock == nil)
					}
					cancel()
					continue
				}
				mu.Lock()
				holders++
				if holders > 2 { // one holder per key, two keys
					held++
				}
				mu.Unlock()
				mu.Lock()
				holders--
				mu.Unlock()
				unlock()
				cancel()
			}
		}()
	}
	wg.Wait()
	if held != 0 {
		t.Errorf("%d mutual exclusion violations", held)
	}
	if n := k.size(); n != 0 {
		t.Errorf("%d entries leaked", n)
	}
	// Still usable afterwards.
	unlock, err := k.lock(context.Background(), "k0")
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	if n := k.size(); n != 0 {
		t.Errorf("%d entries leaked", n)
	}
}

func TestKeyLocksWaiterAcquiresAfterUnlock(t *testing.T) {
	var k keyLocks
	unlock, err := k.lock(context.Background(), "a")
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan func(), 1)
	go func() {
		u, err := k.lock(context.Background(), "a")
		if err != nil {
			t.Error(err)
			got <- func() {}
			return
		}
		got <- u
	}()
	select {
	case <-got:
		t.Fatal("second lock acquired while held")
	case <-time.After(30 * time.Millisecond):
	}
	unlock()
	select {
	case u := <-got:
		u()
	case <-time.After(2 * time.Second):
		t.Fatal("waiter never acquired")
	}
	if n := k.size(); n != 0 {
		t.Errorf("%d entries leaked", n)
	}
}

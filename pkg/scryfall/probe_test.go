package scryfall

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestFailedChunkKeepsRateLimitPause(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	api.override = func(_ int, w http.ResponseWriter, _ *http.Request) bool { rateLimited(w); return true }
	c := newTestClient(t, api.srv.URL)
	c.pause = 150 * time.Millisecond
	res, err := c.Lookup(context.Background(), ids("7ed", "253"))
	if err != nil || len(res.Failed) != 1 || !isAPIStatus(res.Failed[Identifier{"7ed", "253"}], 429) {
		t.Fatalf("err=%v failed=%v", err, res.Failed)
	}
	api.mu.Lock()
	api.override = nil
	api.mu.Unlock()
	res, err = c.Lookup(context.Background(), ids("7ed", "253"))
	if err != nil || len(res.Cards) != 1 {
		t.Fatalf("second lookup: %v %v", err, res)
	}
	reqs := api.requests()
	last, next := reqs[len(reqs)-2], reqs[len(reqs)-1]
	if gap := next.at.Sub(last.at); gap < c.pause-10*time.Millisecond {
		t.Errorf("second Lookup sent %v after the last 429, want >= %v", gap, c.pause)
	}
}

func TestLookupResultForNeverRequests(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	c := newTestClient(t, api.srv.URL)
	res, err := c.Lookup(context.Background(), ids("7ed", "253"))
	if err != nil {
		t.Fatal(err)
	}
	n := len(api.requests())
	for _, id := range []Identifier{{"  7ED\t", " 253 "}, {"7Ed", "253"}} {
		if card, err := res.For(id); err != nil || card.Name != "Llanowar Elves" {
			t.Errorf("%q: %q %v", id, card.Name, err)
		}
	}
	if _, err := res.For(Identifier{"nope", "1"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v", err)
	}
	if got := len(api.requests()); got != n {
		t.Errorf("For caused %d requests", got-n)
	}
}

func TestLookupCancelMidwayReturnsPartial(t *testing.T) {
	var cards []Card
	var in []Identifier
	for i := range 150 {
		cards = append(cards, Card{ID: "id" + strconv.Itoa(i), Name: "C", Layout: "normal", Set: "tst", CollectorNumber: strconv.Itoa(i)})
		in = append(in, Identifier{"tst", strconv.Itoa(i)})
	}
	api := newFakeAPI(t, cards)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	api.override = func(n int, w http.ResponseWriter, r *http.Request) bool {
		if n == 2 {
			cancel()
			<-r.Context().Done()
			return true
		}
		return false
	}
	c := newTestClient(t, api.srv.URL)
	res, err := c.Lookup(ctx, in)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want wrapped context.Canceled", err)
	}
	if len(res.Cards) != 75 || len(res.Failed) != 0 {
		t.Errorf("cards=%d failed=%d, want 75 partial cards and no Failed", len(res.Cards), len(res.Failed))
	}
}

func TestImageRedirectChainLimit(t *testing.T) {
	body := testJPEG(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		rest, ok := strings.CutPrefix(r.URL.Path, "/art_crop/hop")
		if !ok {
			_, _ = w.Write(body)
			return
		}
		n, _ := strconv.Atoi(rest)
		if n >= 100 {
			_, _ = w.Write(body)
			return
		}
		http.Redirect(w, r, "/art_crop/hop"+strconv.Itoa(n+1), http.StatusFound)
	}))
	defer srv.Close()
	c := newTestClient(t, "http://unused")
	c.allowAnyImage = false
	c.testImageHost = srv.Listener.Addr().String()
	card := func(p string) Card { return Card{Name: "X", ImageURIs: &ImageURIs{ArtCrop: srv.URL + p}} }

	// 99 hops redirect endlessly past the limit.
	if _, _, err := c.ArtCrop(context.Background(), card("/art_crop/hop0")); err == nil {
		t.Fatal("redirect chain of 100 succeeded")
	}
	if h := hits.Load(); h > 11 {
		t.Errorf("%d requests made, want at most 11", h)
	}
}

func TestImageRedirectTargetValidation(t *testing.T) {
	c := newTestClient(t, "http://unused")
	c.allowAnyImage = false
	check := func(target string) error {
		req, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		return c.imgHTTP.CheckRedirect(req, nil)
	}
	if err := check("https://cards.scryfall.io/art_crop/a.jpg"); err != nil {
		t.Errorf("https scryfall.io rejected: %v", err)
	}
	for _, bad := range []string{
		"http://cards.scryfall.io/art_crop/a.jpg",
		"https://scryfall.io.evil.com/a.jpg",
		"https://evilscryfall.io/a.jpg",
		"https://example.com/a.jpg",
	} {
		if err := check(bad); err == nil {
			t.Errorf("redirect to %s allowed", bad)
		}
	}
	via := make([]*http.Request, 10)
	req, _ := http.NewRequest(http.MethodGet, "https://cards.scryfall.io/a.jpg", nil)
	if err := c.imgHTTP.CheckRedirect(req, via); err == nil {
		t.Error("11th redirect allowed")
	}
	if c.http.CheckRedirect != nil {
		t.Error("original client was mutated")
	}
}

func TestKeyLocksMutualExclusion(t *testing.T) {
	var k keyLocks
	var inside, violations atomic.Int32
	var wg sync.WaitGroup
	for i := range 64 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			key := "k" + strconv.Itoa(i%3)
			for range 50 {
				unlock, _ := k.lock(context.Background(), key)
				if inside.Add(1) > 3 {
					violations.Add(1)
				}
				inside.Add(-1)
				unlock()
			}
		}()
	}
	wg.Wait()
	if violations.Load() != 0 || k.size() != 0 {
		t.Errorf("violations=%d leftover=%d", violations.Load(), k.size())
	}

	// Same key: never two holders at once.
	var cnt atomic.Int32
	var bad atomic.Int32
	for range 32 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				unlock, _ := k.lock(context.Background(), "same")
				if cnt.Add(1) != 1 {
					bad.Add(1)
				}
				cnt.Add(-1)
				unlock()
			}
		}()
	}
	wg.Wait()
	if bad.Load() != 0 || k.size() != 0 {
		t.Errorf("bad=%d leftover=%d", bad.Load(), k.size())
	}
}

func TestArtCropCancelWhileWaitingForSemaphore(t *testing.T) {
	c := newTestClient(t, "http://unused")
	c.imgSem = make(chan struct{}, 1)
	c.imgSem <- struct{}{} // all slots taken
	card := Card{Name: "X", ImageURIs: &ImageURIs{ArtCrop: "http://127.0.0.1:1/art_crop/sem.jpg"}}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, _, err := c.ArtCrop(ctx, card)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if n := c.imgLocks.size(); n != 0 {
		t.Errorf("%d lock entries leaked", n)
	}
}

func TestArtCropCancelWhileWaitingForKeyLock(t *testing.T) {
	c := newTestClient(t, "http://unused")
	raw := "http://127.0.0.1:1/art_crop/lock.jpg"
	u, _ := url.Parse(raw)
	p, err := c.imagePath(u)
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := c.imgLocks.lock(context.Background(), p) // another download holds the key
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	go func() {
		_, _, err := c.ArtCrop(ctx, Card{Name: "X", ImageURIs: &ImageURIs{ArtCrop: raw}})
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v", err)
		}
	case <-time.After(2 * time.Second):
		unlock() // let the goroutine finish
		<-done
		t.Fatal("ArtCrop ignores ctx while waiting for the per-key image lock")
		return
	}
	unlock()
	if n := c.imgLocks.size(); n != 0 {
		t.Errorf("%d lock entries leaked", n)
	}
}

package scryfall

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
)

// lookup3 adapts Lookup to the old (cards, notFound, error) shape for tests that do not
// care about partial failures: the first per-identifier failure becomes the error.
func lookup3(c *Client, ctx context.Context, in []Identifier) (map[Identifier]Card, []Identifier, error) {
	res, err := c.Lookup(ctx, in)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range res.Failed {
		return nil, nil, e
	}
	return res.Cards, res.NotFound, nil
}

func TestLookupPartialResultsOnChunkFailure(t *testing.T) {
	var cards []Card
	var in []Identifier
	for i := range 80 {
		cards = append(cards, Card{ID: "id" + strconv.Itoa(i), Name: "C", Layout: "normal", Set: "tst", CollectorNumber: strconv.Itoa(i)})
		in = append(in, Identifier{"tst", strconv.Itoa(i)})
	}
	api := newFakeAPI(t, cards)
	api.override = func(n int, w http.ResponseWriter, _ *http.Request) bool {
		if n >= 2 { // second chunk: the request and both retries fail
			http.Error(w, `{"object":"error","status":500,"code":"boom","details":"x"}`, http.StatusInternalServerError)
			return true
		}
		return false
	}
	c := newTestClient(t, api.srv.URL)
	res, err := c.Lookup(context.Background(), in)
	if err != nil {
		t.Fatalf("err = %v, want nil (chunk failures go to Failed)", err)
	}
	if len(res.Cards) != 75 || len(res.Failed) != 5 || len(res.NotFound) != 0 {
		t.Fatalf("cards=%d failed=%d notFound=%d", len(res.Cards), len(res.Failed), len(res.NotFound))
	}
	for k, e := range res.Failed {
		if !isAPIStatus(e, 500) {
			t.Errorf("%v: %v", k, e)
		}
	}
	// Failures are not cached: the next lookup asks only for the five failed ones.
	api.mu.Lock()
	api.override = nil
	api.mu.Unlock()
	res, err = c.Lookup(context.Background(), in)
	if err != nil || len(res.Cards) != 80 || len(res.Failed) != 0 {
		t.Fatalf("retry: cards=%d failed=%d err=%v", len(res.Cards), len(res.Failed), err)
	}
	reqs := api.requests()
	if last := reqs[len(reqs)-1]; len(last.ids) != 5 {
		t.Errorf("last request carried %d ids, want 5", len(last.ids))
	}
}

func TestLookupResultFor(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	api.override = func(_ int, w http.ResponseWriter, r *http.Request) bool { return false }
	c := newTestClient(t, api.srv.URL)
	in := ids(" 7ED ", "253", "7ed", "9999", "", "5")
	res, err := c.Lookup(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if card, err := res.For(Identifier{" 7ED ", "253"}); err != nil || card.Name != "Llanowar Elves" {
		t.Errorf("found: %q %v", card.Name, err)
	}
	for _, id := range []Identifier{{"7ed", "9999"}, {"", "5"}, {"zzz", "never asked"}} {
		if _, err := res.For(id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%v: err = %v, want ErrNotFound", id, err)
		}
	}

	// Failed outcome: neither found nor ErrNotFound.
	api.mu.Lock()
	api.override = func(_ int, w http.ResponseWriter, _ *http.Request) bool {
		http.Error(w, `{"object":"error","status":500,"code":"boom","details":"x"}`, http.StatusInternalServerError)
		return true
	}
	api.mu.Unlock()
	res, err = c.Lookup(context.Background(), ids("7ed", "42"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = res.For(Identifier{" 7ED", " 42 "})
	if err == nil || errors.Is(err, ErrNotFound) || !isAPIStatus(err, 500) {
		t.Errorf("failed: err = %v, want APIError 500 without ErrNotFound", err)
	}
}

func TestImageRedirects(t *testing.T) {
	body := testJPEG(t)
	var otherHits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherHits.Add(1)
		_, _ = w.Write(body)
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/art_crop/inner.jpg":
			http.Redirect(w, r, "/art_crop/final.jpg", http.StatusFound)
		case "/art_crop/final.jpg":
			_, _ = w.Write(body)
		case "/art_crop/evil.jpg":
			http.Redirect(w, r, other.URL+"/art_crop/evil.jpg", http.StatusFound)
		}
	}))
	defer srv.Close()
	c := newTestClient(t, "http://unused")
	c.allowAnyImage = false
	c.testImageHost = srv.Listener.Addr().String()
	card := func(p string) Card { return Card{Name: "X", ImageURIs: &ImageURIs{ArtCrop: srv.URL + p}} }

	if _, _, err := c.ArtCrop(context.Background(), card("/art_crop/inner.jpg")); err != nil {
		t.Fatalf("allowed redirect failed: %v", err)
	}
	_, _, err := c.ArtCrop(context.Background(), card("/art_crop/evil.jpg"))
	if err == nil {
		t.Fatal("redirect to a disallowed host succeeded")
	}
	if otherHits.Load() != 0 {
		t.Error("the disallowed redirect target was contacted")
	}
	if _, statErr := os.Stat(filepath.Join(c.cacheDir, "images", "art_crop", "evil.jpg")); !os.IsNotExist(statErr) {
		t.Errorf("nothing may be cached for the rejected redirect: %v", statErr)
	}
}

func TestImageLocksReleased(t *testing.T) {
	body := testJPEG(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(body) }))
	defer srv.Close()
	c := newTestClient(t, "http://unused")
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			card := Card{Name: "X", ImageURIs: &ImageURIs{ArtCrop: srv.URL + "/art_crop/" + strconv.Itoa(i%5) + ".jpg"}}
			if _, _, err := c.ArtCrop(context.Background(), card); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := c.imgLocks.size(); n != 0 {
		t.Errorf("%d lock entries left", n)
	}
}

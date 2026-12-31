package scryfall

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLookupRequestBodyShape(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	var ctype string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(b))
		ctype = r.Header.Get("Content-Type")
		mu.Unlock()
		if r.Method != http.MethodPost || r.URL.Path != "/cards/collection" {
			http.Error(w, "x", http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"object":"list","not_found":[],"data":[]}`))
	}))
	defer srv.Close()
	c := newTestClient(t, srv.URL)
	if _, _, err := lookup3(c, context.Background(), ids(" 7ED ", " 253", "isd", "51")); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 1 {
		t.Fatalf("bodies = %v", bodies)
	}
	want := `{"identifiers":[{"set":"7ed","collector_number":"253"},{"set":"isd","collector_number":"51"}]}`
	if bodies[0] != want {
		t.Errorf("body = %s\nwant %s", bodies[0], want)
	}
	if ctype != "application/json" {
		t.Errorf("Content-Type = %q", ctype)
	}
}

func TestLookupEmptyInputNoRequest(t *testing.T) {
	api := newFakeAPI(t, nil)
	c := newTestClient(t, api.srv.URL)
	found, notFound, err := lookup3(c, context.Background(), nil)
	if err != nil || len(found) != 0 || len(notFound) != 0 || len(api.requests()) != 0 {
		t.Fatalf("found=%v notFound=%v err=%v reqs=%d", found, notFound, err, len(api.requests()))
	}
}

func TestLookupMixedCachedAndUncached(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	c := newTestClient(t, api.srv.URL)
	ctx := context.Background()
	if _, _, err := lookup3(c, ctx, ids("7ed", "253")); err != nil {
		t.Fatal(err)
	}
	found, _, err := lookup3(c, ctx, ids("7ED", "253", "7ed", "42", "7ed", "57"))
	if err != nil || len(found) != 3 {
		t.Fatalf("found=%d err=%v", len(found), err)
	}
	reqs := api.requests()
	if len(reqs) != 2 || len(reqs[1].ids) != 2 || reqs[1].ids[0].CollectorNumber != "42" || reqs[1].ids[1].CollectorNumber != "57" {
		t.Errorf("second request must carry only the uncached ids: %+v", reqs)
	}
}

func TestLookupResponseMismatchAndDuplicates(t *testing.T) {
	api := newFakeAPI(t, nil)
	api.override = func(_ int, w http.ResponseWriter, _ *http.Request) bool {
		// One card nobody asked for, and two cards for the asked printing.
		_, _ = w.Write([]byte(`{"object":"list","not_found":[],"data":[
			{"id":"x","name":"Other","layout":"normal","set":"zzz","collector_number":"9"},
			{"id":"a","name":"First","layout":"normal","set":"tst","collector_number":"1"},
			{"id":"b","name":"Second","layout":"normal","set":"TST","collector_number":"1"}]}`))
		return true
	}
	c := newTestClient(t, api.srv.URL)
	found, notFound, err := lookup3(c, context.Background(), ids("tst", "1", "tst", "2"))
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[Identifier{"tst", "1"}].Name == "" {
		t.Errorf("found = %v", found)
	}
	if _, ok := found[Identifier{"zzz", "9"}]; ok {
		t.Error("unrequested card returned")
	}
	if len(notFound) != 1 || notFound[0] != (Identifier{"tst", "2"}) {
		t.Errorf("notFound = %v", notFound)
	}
	if _, err := os.Stat(c.cardPath(Identifier{"zzz", "9"})); !os.IsNotExist(err) {
		t.Errorf("unrequested card cached: %v", err)
	}
}

func TestLookupMalformedAndOversizedResponses(t *testing.T) {
	t.Run("malformed json", func(t *testing.T) {
		api := newFakeAPI(t, nil)
		api.override = func(_ int, w http.ResponseWriter, _ *http.Request) bool {
			_, _ = w.Write([]byte(`{"data": [`))
			return true
		}
		c := newTestClient(t, api.srv.URL)
		if _, _, err := lookup3(c, context.Background(), ids("tst", "1")); err == nil {
			t.Fatal("malformed JSON accepted")
		}
	})
	t.Run("oversized body", func(t *testing.T) {
		api := newFakeAPI(t, nil)
		api.override = func(_ int, w http.ResponseWriter, _ *http.Request) bool {
			chunk := make([]byte, 1<<20)
			for range maxJSONBytes/len(chunk) + 1 {
				if _, err := w.Write(chunk); err != nil {
					break
				}
			}
			return true
		}
		c := newTestClient(t, api.srv.URL)
		_, _, err := lookup3(c, context.Background(), ids("tst", "1"))
		if err == nil || !strings.Contains(err.Error(), "exceeds") {
			t.Fatalf("err = %v", err)
		}
		if n := len(api.requests()); n != 1 {
			t.Errorf("oversized body was retried: %d requests", n)
		}
	})
}

func TestStalePartialChunkFails(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	c := newTestClient(t, api.srv.URL)
	var offset atomic.Int64
	c.now = func() time.Time { return time.Now().Add(time.Duration(offset.Load())) }
	ctx := context.Background()
	if _, _, err := lookup3(c, ctx, ids("7ed", "253")); err != nil {
		t.Fatal(err)
	}
	offset.Store(int64(30 * 24 * time.Hour))
	api.mu.Lock()
	api.override = func(_ int, w http.ResponseWriter, _ *http.Request) bool {
		http.Error(w, `{"object":"error","status":500,"code":"boom","details":"x"}`, http.StatusInternalServerError)
		return true
	}
	api.mu.Unlock()
	// 42 has no stale entry: it must land in Failed, while 253 still uses its stale copy.
	res, err := c.Lookup(ctx, ids("7ed", "253", "7ed", "42"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Cards[Identifier{"7ed", "253"}].Name != "Llanowar Elves" {
		t.Errorf("stale entry not used: %v", res.Cards)
	}
	if !isAPIStatus(res.Failed[Identifier{"7ed", "42"}], 500) || len(res.Failed) != 1 {
		t.Errorf("Failed = %v, want APIError 500 for 7ed/42 only", res.Failed)
	}
}

func TestCancelDuringBackoffDoesNotUseStale(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	c := newTestClient(t, api.srv.URL)
	var offset atomic.Int64
	c.now = func() time.Time { return time.Now().Add(time.Duration(offset.Load())) }
	if _, _, err := lookup3(c, context.Background(), ids("7ed", "253")); err != nil {
		t.Fatal(err)
	}
	offset.Store(int64(30 * 24 * time.Hour))
	api.mu.Lock()
	api.override = func(_ int, w http.ResponseWriter, _ *http.Request) bool {
		http.Error(w, `{"object":"error","status":503,"code":"x","details":"x"}`, http.StatusServiceUnavailable)
		return true
	}
	api.mu.Unlock()
	c.backoff = func(int) time.Duration { return time.Hour }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(30*time.Millisecond, cancel)
	start := time.Now()
	found, _, err := lookup3(c, ctx, ids("7ed", "253"))
	if !errors.Is(err, context.Canceled) || found != nil || time.Since(start) > 3*time.Second {
		t.Fatalf("found=%v err=%v after %v", found, err, time.Since(start))
	}
}

func TestRateLimitBlocksConcurrentGoroutine(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	api.override = func(n int, w http.ResponseWriter, _ *http.Request) bool {
		if n == 1 {
			rateLimited(w)
			return true
		}
		return false
	}
	c := newTestClient(t, api.srv.URL)
	c.pause = 200 * time.Millisecond
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, _, err := lookup3(c, context.Background(), ids("7ed", "253")); err != nil {
			t.Error(err)
		}
	}()
	// Wait until the first goroutine's 429 has set the client-wide block.
	deadline := time.Now().Add(2 * time.Second)
	for {
		c.mu.Lock()
		blocked := time.Until(c.blockedUntil) > 0
		c.mu.Unlock()
		if blocked {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("429 never blocked the client")
		}
		time.Sleep(time.Millisecond)
	}
	// A different goroutine on a different identifier must also be held back.
	if _, _, err := lookup3(c, context.Background(), ids("7ed", "42")); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	reqs := api.requests()
	if len(reqs) != 3 {
		t.Fatalf("requests = %d, want 3", len(reqs))
	}
	for i := 1; i < len(reqs); i++ {
		if gap := reqs[i].at.Sub(reqs[0].at); gap < c.pause-5*time.Millisecond {
			t.Errorf("request %d sent %v after the 429, want >= %v", i, gap, c.pause)
		}
	}
}

func TestRetryAfterHeaderExtendsBlock(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	api.override = func(n int, w http.ResponseWriter, _ *http.Request) bool {
		if n == 1 {
			w.Header().Set("Retry-After", "1")
			rateLimited(w)
			return true
		}
		return false
	}
	c := newTestClient(t, api.srv.URL)
	c.pause = 10 * time.Millisecond // Retry-After (1 s) must win over the minimum pause
	if _, _, err := lookup3(c, context.Background(), ids("7ed", "253")); err != nil {
		t.Fatal(err)
	}
	reqs := api.requests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d", len(reqs))
	}
	if gap := reqs[1].at.Sub(reqs[0].at); gap < 950*time.Millisecond {
		t.Errorf("retry after %v, want >= 1s (Retry-After)", gap)
	}
}

func TestRetryAfterHTTPDate(t *testing.T) {
	future := time.Now().Add(time.Hour).UTC().Format(http.TimeFormat)
	past := time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)
	if got := blockDuration(DefaultRateLimitPause, future); got < 59*time.Minute || got > 61*time.Minute {
		t.Errorf("future date: got %v", got)
	}
	if got := blockDuration(DefaultRateLimitPause, past); got != DefaultRateLimitPause {
		t.Errorf("past date: got %v, want the 30s minimum", got)
	}
	if got := blockDuration(DefaultRateLimitPause, "not a date"); got != DefaultRateLimitPause {
		t.Errorf("garbage: got %v", got)
	}
}

func TestEmptyCacheDirUsesDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "xdg"))
	want, err := DefaultCacheDir()
	if err != nil {
		t.Skip(err)
	}
	if !strings.HasPrefix(want, home) {
		t.Skipf("default cache dir %q is not below the fake HOME", want)
	}
	api := newFakeAPI(t, loadFixture(t))
	c, err := New(Config{BaseURL: api.srv.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.collLim.SetLimit(1000)
	if c.cacheDir != want {
		t.Fatalf("cacheDir = %q, want %q", c.cacheDir, want)
	}
	if _, _, err := lookup3(c, context.Background(), ids("7ed", "253")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(want, "cards", "7ed", "253.json")); err != nil {
		t.Error(err)
	}
}

func TestImageURLValidation(t *testing.T) {
	c := newTestClient(t, "http://unused")
	c.allowAnyImage = false
	reject := []string{
		"http://cards.scryfall.io/a.jpg",
		"https://evil.com/scryfall.io/a.jpg",
		"https://scryfall.io.evil.com/a.jpg",
		"https://scryfall.io@evil.com/a.jpg",
		"https://evil.com#.scryfall.io/a.jpg",
		"//cards.scryfall.io/a.jpg",
		"cards.scryfall.io/a.jpg",
		"https://xscryfall.io/a.jpg",
		"ftp://cards.scryfall.io/a.jpg",
		"",
	}
	for _, raw := range reject {
		card := Card{Name: "X", ImageURIs: &ImageURIs{ArtCrop: raw}}
		if _, _, err := c.ArtCrop(context.Background(), card); err == nil {
			t.Errorf("%q accepted", raw)
		}
	}
	root := filepath.Join(c.cacheDir, "images") + string(filepath.Separator)
	for _, raw := range []string{
		"https://cards.scryfall.io/%2e%2e/%2e%2e/x.jpg",
		"https://cards.scryfall.io/a/%2e%2e%2f%2e%2e%2fx.jpg",
		"https://cards.scryfall.io/a/..%5c..%5cx.jpg",
		"https://cards.scryfall.io/../../../../etc/passwd",
		"https://cards.scryfall.io/a/./b/../c.jpg?../../x",
		"https://CARDS.Scryfall.IO/x.jpg",
	} {
		u, err := c.checkImageURL(raw)
		if err != nil {
			t.Errorf("%q rejected: %v", raw, err)
			continue
		}
		p, err := c.imagePath(u)
		if err != nil {
			continue // refusing is fine
		}
		if !strings.HasPrefix(p, root) {
			t.Errorf("%q maps outside the cache: %q", raw, p)
		}
	}
	for _, raw := range []string{"https://cards.scryfall.io/", "https://cards.scryfall.io/.."} {
		u, _ := c.checkImageURL(raw)
		if _, err := c.imagePath(u); err == nil {
			t.Errorf("%q has no file name but got a path", raw)
		}
	}
}

func TestArtCropCancelLeavesNoFiles(t *testing.T) {
	started := make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		once.Do(func() { close(started) })
		<-r.Context().Done()
	}))
	defer srv.Close()
	c := newTestClient(t, "http://unused")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { <-started; cancel() }()
	card := Card{Name: "X", ImageURIs: &ImageURIs{ArtCrop: srv.URL + "/art_crop/x.jpg"}}
	if _, _, err := c.ArtCrop(ctx, card); err == nil {
		t.Fatal("cancelled download succeeded")
	}
	var files []string
	_ = filepath.WalkDir(c.cacheDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if len(files) != 0 {
		t.Errorf("files left behind: %v", files)
	}
}

func TestArtCropHTTPErrorNotCached(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "nope", http.StatusNotFound)
	}))
	defer srv.Close()
	c := newTestClient(t, "http://unused")
	card := Card{Name: "X", ImageURIs: &ImageURIs{ArtCrop: srv.URL + "/art_crop/x.jpg"}}
	for range 2 {
		if _, _, err := c.ArtCrop(context.Background(), card); err == nil {
			t.Fatal("404 accepted")
		}
	}
	if hits.Load() != 2 {
		t.Errorf("hits = %d, want 2 (errors are not cached)", hits.Load())
	}
}

func TestArtCropCorruptCacheRefetched(t *testing.T) {
	var hits atomic.Int32
	body := testJPEG(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	c := newTestClient(t, "http://unused")
	card := Card{Name: "X", ImageURIs: &ImageURIs{ArtCrop: srv.URL + "/art_crop/x.jpg"}}
	_, p, err := c.ArtCrop(context.Background(), card)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("garbage"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.ArtCrop(context.Background(), card); err != nil || hits.Load() != 2 {
		t.Fatalf("err=%v hits=%d", err, hits.Load())
	}
}

func TestConcurrentLookupAndArtCrop(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	c := newTestClient(t, api.srv.URL)
	body := testJPEG(t)
	img := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer img.Close()
	var wg sync.WaitGroup
	nums := []string{"253", "42", "57", "94", "325"}
	for i := range 20 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			in := ids("7ed", nums[i%len(nums)], "7ed", nums[(i+1)%len(nums)])
			found, _, err := lookup3(c, context.Background(), in)
			if err != nil || len(found) != 2 {
				t.Errorf("lookup: %d %v", len(found), err)
			}
		}()
		go func() {
			defer wg.Done()
			card := Card{Name: "X", ImageURIs: &ImageURIs{ArtCrop: img.URL + "/art_crop/" + nums[i%len(nums)] + ".jpg"}}
			if _, _, err := c.ArtCrop(context.Background(), card); err != nil {
				t.Errorf("art: %v", err)
			}
		}()
	}
	wg.Wait()
	// Every request obeyed the 75-id limit and carried only normalized, unique ids.
	for _, r := range api.requests() {
		if len(r.ids) > MaxCollectionChunk || len(r.ids) == 0 {
			t.Errorf("bad request %v", r.ids)
		}
		for _, id := range r.ids {
			if id != id.Key() {
				t.Errorf("identifier not normalized: %v", id)
			}
		}
	}
}

func TestCardCacheFileRoundTrip(t *testing.T) {
	// A cache entry for another printing under the right file name is treated as corrupt.
	api := newFakeAPI(t, loadFixture(t))
	c := newTestClient(t, api.srv.URL)
	k := Identifier{"7ed", "253"}
	if err := os.MkdirAll(filepath.Dir(c.cardPath(k)), 0o755); err != nil {
		t.Fatal(err)
	}
	wrong, _ := json.Marshal(Card{ID: "x", Name: "Wrong", Layout: "normal", Set: "7ed", CollectorNumber: "42"})
	if err := os.WriteFile(c.cardPath(k), wrong, 0o644); err != nil {
		t.Fatal(err)
	}
	found, _, err := lookup3(c, context.Background(), []Identifier{k})
	if err != nil || found[k].Name != "Llanowar Elves" || len(api.requests()) != 1 {
		t.Fatalf("found=%q err=%v reqs=%d", found[k].Name, err, len(api.requests()))
	}
}

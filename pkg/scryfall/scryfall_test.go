package scryfall

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"
	"golang.org/x/time/rate"

	"cardconjurer-automation/pkg/render"
)

// recorded is one request seen by the fake API.
type recorded struct {
	at     time.Time
	header http.Header
	ids    []Identifier
}

// fakeAPI serves POST /cards/collection from a card set.
type fakeAPI struct {
	t     *testing.T
	srv   *httptest.Server
	mu    sync.Mutex
	cards map[Identifier]Card
	reqs  []recorded
	// override, when set, may answer the request itself (return true).
	override func(n int, w http.ResponseWriter, r *http.Request) bool
}

func loadFixture(t *testing.T) []Card {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "collection_spike.json"))
	if err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Data []Card `json:"data"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		t.Fatal(err)
	}
	return resp.Data
}

func newFakeAPI(t *testing.T, cards []Card) *fakeAPI {
	t.Helper()
	f := &fakeAPI{t: t, cards: map[Identifier]Card{}}
	for _, c := range cards {
		f.cards[Identifier{strings.ToLower(c.Set), c.CollectorNumber}] = c
	}
	f.srv = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAPI) handle(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Identifiers []Identifier `json:"identifiers"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body) // a bad body yields an empty request below
	f.mu.Lock()
	f.reqs = append(f.reqs, recorded{at: time.Now(), header: r.Header.Clone(), ids: body.Identifiers})
	n := len(f.reqs)
	override := f.override
	f.mu.Unlock()
	if r.URL.Path != "/cards/collection" || r.Method != http.MethodPost {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if override != nil && override(n, w, r) {
		return
	}
	var data []Card
	var notFound []Identifier
	for _, id := range body.Identifiers {
		// Like Scryfall: set case-insensitive, collector number case-sensitive.
		if c, ok := f.cards[Identifier{strings.ToLower(id.Set), id.CollectorNumber}]; ok {
			data = append(data, c)
		} else {
			notFound = append(notFound, id)
		}
	}
	slices.Reverse(data) // response order is not guaranteed
	// Echo the set in upper case to prove response matching is case-insensitive.
	for i := range data {
		data[i].Set = strings.ToUpper(data[i].Set)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "not_found": notFound, "data": data})
}

func (f *fakeAPI) requests() []recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reqs)
}

func newTestClient(t *testing.T, baseURL string) *Client {
	t.Helper()
	c, err := New(Config{BaseURL: baseURL, CacheDir: t.TempDir()}, zap.NewNop().Sugar())
	if err != nil {
		t.Fatal(err)
	}
	c.collLim = rate.NewLimiter(rate.Inf, 1)
	c.apiLim = rate.NewLimiter(rate.Inf, 1)
	c.pause = 40 * time.Millisecond
	c.backoff = func(int) time.Duration { return time.Millisecond }
	c.allowAnyImage = true
	return c
}

func ids(pairs ...string) []Identifier {
	var out []Identifier
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, Identifier{pairs[i], pairs[i+1]})
	}
	return out
}

func TestDefaults(t *testing.T) {
	c, err := New(Config{CacheDir: t.TempDir()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if DefaultRateLimitPause != 30*time.Second || c.pause != 30*time.Second {
		t.Errorf("default pause = %v, want 30s", c.pause)
	}
	if c.cardTTL != 7*24*time.Hour || c.userAgent != DefaultUserAgent || c.baseURL != DefaultBaseURL {
		t.Errorf("unexpected defaults: ttl=%v ua=%q base=%q", c.cardTTL, c.userAgent, c.baseURL)
	}
	if c.collLim.Limit() != rate.Every(500*time.Millisecond) || c.collLim.Burst() != 1 {
		t.Errorf("collection limiter = %v burst %d", c.collLim.Limit(), c.collLim.Burst())
	}
	if c.apiLim.Limit() != rate.Every(100*time.Millisecond) || c.apiLim.Burst() != 1 {
		t.Errorf("api limiter = %v burst %d", c.apiLim.Limit(), c.apiLim.Burst())
	}
	if cap(c.imgSem) != DefaultImageConcurrency {
		t.Errorf("image concurrency = %d", cap(c.imgSem))
	}
	if _, err := New(Config{BaseURL: "ftp://x"}, nil); err == nil {
		t.Error("invalid base URL accepted")
	}
	if d, err := DefaultCacheDir(); err != nil || !strings.HasSuffix(d, filepath.Join("cardconjurer-automation", "scryfall")) {
		t.Errorf("DefaultCacheDir = %q, %v", d, err)
	}
}

func TestLookupFixture(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	c := newTestClient(t, api.srv.URL)
	in := ids("7ED", " 253 ", "7ed", "42", "7ed", "57", "7ed", "94", "rav", "213", "7ed", "325",
		"7ed", "328", "isd", "51", "7ed", "9999", "7ed", "253")
	found, notFound, err := lookup3(c, context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 8 {
		t.Errorf("found %d cards, want 8", len(found))
	}
	if got := found[Identifier{"7ed", "253"}]; got.Name != "Llanowar Elves" {
		t.Errorf("7ed/253 = %q", got.Name)
	}
	if len(notFound) != 1 || notFound[0] != (Identifier{"7ed", "9999"}) {
		t.Errorf("notFound = %v", notFound)
	}
	reqs := api.requests()
	if len(reqs) != 1 || len(reqs[0].ids) != 9 {
		t.Fatalf("requests = %d, ids = %v (duplicates must be removed)", len(reqs), reqs)
	}

	// Fresh hits need no request; the not-found id is not cached and is asked again.
	_, notFound, err = lookup3(c, context.Background(), ids("7ed", "253", "7ed", "9999"))
	if err != nil || len(notFound) != 1 {
		t.Fatalf("second lookup: %v %v", notFound, err)
	}
	reqs = api.requests()
	if len(reqs) != 2 || len(reqs[1].ids) != 1 || reqs[1].ids[0].CollectorNumber != "9999" {
		t.Errorf("second request = %+v", reqs[1:])
	}
}

func TestLookupMissingFromBothLists(t *testing.T) {
	api := newFakeAPI(t, nil)
	api.override = func(_ int, w http.ResponseWriter, _ *http.Request) bool {
		_, _ = w.Write([]byte(`{"object":"list","not_found":[],"data":[]}`))
		return true
	}
	c := newTestClient(t, api.srv.URL)
	found, notFound, err := lookup3(c, context.Background(), ids("7ed", "1", "", "2"))
	if err != nil || len(found) != 0 || len(notFound) != 2 {
		t.Fatalf("found=%v notFound=%v err=%v", found, notFound, err)
	}
	if n := len(api.requests()); n != 1 {
		t.Errorf("requests = %d, want 1 (empty set must not be sent)", n)
	}
}

func TestHeaders(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	c := newTestClient(t, api.srv.URL)
	if _, _, err := lookup3(c, context.Background(), ids("7ed", "253")); err != nil {
		t.Fatal(err)
	}
	h := api.requests()[0].header
	if h.Get("User-Agent") != DefaultUserAgent {
		t.Errorf("User-Agent = %q", h.Get("User-Agent"))
	}
	if h.Get("Accept") != "application/json" || h.Get("Content-Type") != "application/json" {
		t.Errorf("Accept = %q, Content-Type = %q", h.Get("Accept"), h.Get("Content-Type"))
	}

	var imgUA atomic.Value
	img := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		imgUA.Store(r.Header.Get("User-Agent"))
		_, _ = w.Write(testJPEG(t))
	}))
	defer img.Close()
	card := Card{Name: "X", ImageURIs: &ImageURIs{ArtCrop: img.URL + "/art_crop/x.jpg"}}
	if _, _, err := c.ArtCrop(context.Background(), card); err != nil {
		t.Fatal(err)
	}
	if imgUA.Load() != DefaultUserAgent {
		t.Errorf("image User-Agent = %v", imgUA.Load())
	}
}

func TestCollectionSpacing(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	c := newTestClient(t, api.srv.URL)
	const interval = 60 * time.Millisecond
	c.collLim = rate.NewLimiter(rate.Every(interval), 1)
	var wg sync.WaitGroup
	for _, n := range []string{"253", "42", "57", "94"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := lookup3(c, context.Background(), ids("7ed", n)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	reqs := api.requests()
	if len(reqs) != 4 {
		t.Fatalf("requests = %d", len(reqs))
	}
	for i := 1; i < len(reqs); i++ {
		if gap := reqs[i].at.Sub(reqs[i-1].at); gap < interval-10*time.Millisecond {
			t.Errorf("gap %d = %v, want >= %v", i, gap, interval)
		}
	}
}

func TestChunking(t *testing.T) {
	var cards []Card
	var in []Identifier
	for i := range 80 {
		cards = append(cards, Card{ID: "id" + strconv.Itoa(i), Name: "C" + strconv.Itoa(i), Layout: "normal", Set: "tst", CollectorNumber: strconv.Itoa(i)})
	}
	for i := range 76 {
		in = append(in, Identifier{"tst", strconv.Itoa(i)})
	}
	in = append(in, Identifier{"TST", "0"}, Identifier{"tst", "1"}) // duplicates
	in = append(in, Identifier{"tst", "nope"})                      // unique, not found: 77 unique
	api := newFakeAPI(t, cards)
	c := newTestClient(t, api.srv.URL)
	found, notFound, err := lookup3(c, context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	reqs := api.requests()
	// "nope" is not found and has letters, so it is retried once uppercased (3rd request).
	if len(reqs) != 3 || len(reqs[0].ids) != 75 || len(reqs[1].ids) != 2 || len(reqs[2].ids) != 1 ||
		reqs[2].ids[0].CollectorNumber != "NOPE" {
		var sizes []int
		for _, r := range reqs {
			sizes = append(sizes, len(r.ids))
		}
		t.Fatalf("request sizes = %v, want [75 2 1]", sizes)
	}
	if len(found) != 76 || len(notFound) != 1 || notFound[0].CollectorNumber != "nope" {
		t.Errorf("found=%d notFound=%v", len(found), notFound)
	}
}

func TestCacheFreshStaleCorrupt(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	c := newTestClient(t, api.srv.URL)
	var offset atomic.Int64
	c.now = func() time.Time { return time.Now().Add(time.Duration(offset.Load())) }
	ctx := context.Background()
	key := Identifier{"7ed", "253"}

	lookup := func() (Card, error) {
		found, _, err := lookup3(c, ctx, []Identifier{key})
		return found[key], err
	}
	if _, err := lookup(); err != nil {
		t.Fatal(err)
	}
	// Atomic write leaves only the final file.
	entries, err := os.ReadDir(filepath.Dir(c.cardPath(key)))
	if err != nil || len(entries) != 1 || entries[0].Name() != "253.json" {
		t.Fatalf("cache dir = %v, %v", entries, err)
	}
	if _, err := lookup(); err != nil || len(api.requests()) != 1 {
		t.Fatalf("fresh hit made a request (%d) or failed: %v", len(api.requests()), err)
	}

	offset.Store(int64(8 * 24 * time.Hour)) // stale
	if _, err := lookup(); err != nil || len(api.requests()) != 2 {
		t.Fatalf("stale entry not refetched (%d requests): %v", len(api.requests()), err)
	}

	// Stale + failing refetch => stale entry used.
	api.mu.Lock()
	api.override = func(_ int, w http.ResponseWriter, _ *http.Request) bool {
		http.Error(w, `{"object":"error","status":500,"code":"boom","details":"x"}`, http.StatusInternalServerError)
		return true
	}
	api.mu.Unlock()
	offset.Store(int64(20 * 24 * time.Hour))
	card, err := lookup()
	if err != nil || card.Name != "Llanowar Elves" {
		t.Fatalf("stale fallback: %v %q", err, card.Name)
	}

	// Corrupt file => refetch and overwrite.
	api.mu.Lock()
	api.override = nil
	api.mu.Unlock()
	before := len(api.requests())
	if err := os.WriteFile(c.cardPath(key), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	card, err = lookup()
	if err != nil || card.Name != "Llanowar Elves" || len(api.requests()) != before+1 {
		t.Fatalf("corrupt refetch: %v %q (%d requests)", err, card.Name, len(api.requests())-before)
	}
	if _, _, ok := func() (Card, time.Time, bool) { return c.readCard(key) }(); !ok {
		t.Error("corrupt file was not overwritten")
	}
}

func TestStaleWithoutFallbackFails(t *testing.T) {
	api := newFakeAPI(t, nil)
	api.override = func(_ int, w http.ResponseWriter, _ *http.Request) bool {
		http.Error(w, `{"object":"error","status":500,"code":"boom","details":"x"}`, http.StatusInternalServerError)
		return true
	}
	c := newTestClient(t, api.srv.URL)
	if _, _, err := lookup3(c, context.Background(), ids("7ed", "1")); !isAPIStatus(err, 500) {
		t.Fatalf("err = %v, want APIError 500", err)
	}
}

func TestSafeNamesAndPaths(t *testing.T) {
	c := newTestClient(t, "http://x")
	root := filepath.Join(c.cacheDir, "cards")
	tests := []struct{ set, num, want string }{
		{"7ED", "253", filepath.Join("7ed", "253.json")},
		{"plst", "SNC-51", filepath.Join("plst", "snc-51.json")},
		{"tst", "124p★", filepath.Join("tst", "124p%E2%98%85.json")},
		{"tst", "★", filepath.Join("tst", "%E2%98%85.json")},
	}
	for _, tc := range tests {
		got := c.cardPath(Identifier{tc.set, tc.num}.Key())
		if got != filepath.Join(root, tc.want) {
			t.Errorf("%s/%s -> %q, want %q", tc.set, tc.num, got, tc.want)
		}
	}
	for _, id := range []Identifier{{"../x", "1"}, {"x", "../../etc/passwd"}, {"..", ".."}, {"a/b", "c\\d"}} {
		p := c.cardPath(id.Key())
		rel, err := filepath.Rel(root, p)
		if err != nil || strings.HasPrefix(rel, "..") || len(strings.Split(rel, string(filepath.Separator))) != 2 {
			t.Errorf("%v escapes or is nested: %q (rel %q)", id, p, rel)
		}
	}
}

func TestEndToEndStarCollectorNumber(t *testing.T) {
	api := newFakeAPI(t, []Card{{ID: "s", Name: "Star", Layout: "normal", Set: "tst", CollectorNumber: "124p★"}})
	c := newTestClient(t, api.srv.URL)
	found, _, err := lookup3(c, context.Background(), ids("TST", "124p★"))
	if err != nil || len(found) != 1 {
		t.Fatalf("%v %v", found, err)
	}
	if _, err := os.Stat(filepath.Join(c.cacheDir, "cards", "tst", "124p%E2%98%85.json")); err != nil {
		t.Error(err)
	}
}

func TestBlockDuration(t *testing.T) {
	tests := []struct {
		retryAfter string
		want       time.Duration
	}{
		{"", 30 * time.Second},
		{"5", 30 * time.Second},
		{"120", 120 * time.Second},
		{"junk", 30 * time.Second},
		{"-3", 30 * time.Second},
	}
	for _, tc := range tests {
		t.Run(tc.retryAfter, func(t *testing.T) {
			if got := blockDuration(DefaultRateLimitPause, tc.retryAfter); got != tc.want {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func rateLimited(w http.ResponseWriter) {
	w.WriteHeader(http.StatusTooManyRequests)
	_, _ = w.Write([]byte(`{"object":"error","status":429,"code":"rate_limited","details":"slow down"}`))
}

func TestRetry429PausesThenSucceeds(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	api.override = func(n int, w http.ResponseWriter, _ *http.Request) bool {
		if n == 1 {
			rateLimited(w)
			return true
		}
		return false
	}
	c := newTestClient(t, api.srv.URL)
	found, _, err := lookup3(c, context.Background(), ids("7ed", "253"))
	if err != nil || len(found) != 1 {
		t.Fatalf("%v %v", found, err)
	}
	reqs := api.requests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d", len(reqs))
	}
	if gap := reqs[1].at.Sub(reqs[0].at); gap < c.pause-5*time.Millisecond {
		t.Errorf("retry after %v, want >= %v", gap, c.pause)
	}
}

func TestRetry429Bounded(t *testing.T) {
	api := newFakeAPI(t, nil)
	api.override = func(_ int, w http.ResponseWriter, _ *http.Request) bool { rateLimited(w); return true }
	c := newTestClient(t, api.srv.URL)
	c.pause = 5 * time.Millisecond
	_, _, err := lookup3(c, context.Background(), ids("7ed", "1"))
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 429 || ae.Code != "rate_limited" {
		t.Fatalf("err = %v", err)
	}
	if n := len(api.requests()); n != 3 {
		t.Errorf("requests = %d, want 3 (1 + 2 retries)", n)
	}
}

func TestBlockIsClientWide(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	c := newTestClient(t, api.srv.URL)
	start := time.Now()
	c.setBlocked(start.Add(120 * time.Millisecond))
	done := make(chan error, 1)
	go func() { _, _, err := lookup3(c, context.Background(), ids("7ed", "42")); done <- err }()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := api.requests()[0].at.Sub(start); got < 110*time.Millisecond {
		t.Errorf("request sent %v after the block started, want >= 120ms", got)
	}
}

func TestServerErrorsRetried(t *testing.T) {
	tests := []struct {
		name     string
		failures int
		wantReqs int
		wantErr  bool
	}{
		{"one failure then ok", 1, 2, false},
		{"two failures then ok", 2, 3, false},
		{"always failing", 100, 3, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			api := newFakeAPI(t, loadFixture(t))
			api.override = func(n int, w http.ResponseWriter, _ *http.Request) bool {
				if n <= tc.failures {
					http.Error(w, `{"object":"error","status":503,"code":"unavailable","details":"x"}`, http.StatusServiceUnavailable)
					return true
				}
				return false
			}
			c := newTestClient(t, api.srv.URL)
			_, _, err := lookup3(c, context.Background(), ids("7ed", "253"))
			if (err != nil) != tc.wantErr || len(api.requests()) != tc.wantReqs {
				t.Errorf("err=%v requests=%d, want err=%v requests=%d", err, len(api.requests()), tc.wantErr, tc.wantReqs)
			}
		})
	}
}

func TestNotFoundNotRetried(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "error_404.json"))
	if err != nil {
		t.Fatal(err)
	}
	api := newFakeAPI(t, nil)
	api.override = func(_ int, w http.ResponseWriter, _ *http.Request) bool {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write(body)
		return true
	}
	c := newTestClient(t, api.srv.URL)
	_, _, err = lookup3(c, context.Background(), ids("7ed", "9999"))
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != "not_found" || ae.Status != 404 || ae.Details == "" {
		t.Fatalf("err = %v", err)
	}
	if n := len(api.requests()); n != 1 {
		t.Errorf("requests = %d, want 1", n)
	}
}

func TestContextCancelledWhileWaiting(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	t.Run("429 pause", func(t *testing.T) {
		c := newTestClient(t, api.srv.URL)
		c.maxBlockWait = 2 * time.Hour // the test waits on a 1 h block until cancelled
		c.setBlocked(time.Now().Add(time.Hour))
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(20*time.Millisecond, cancel)
		start := time.Now()
		_, _, err := lookup3(c, ctx, ids("7ed", "253"))
		if !errors.Is(err, context.Canceled) || time.Since(start) > 2*time.Second {
			t.Errorf("err = %v after %v", err, time.Since(start))
		}
	})
	t.Run("limiter", func(t *testing.T) {
		c := newTestClient(t, api.srv.URL)
		c.collLim = rate.NewLimiter(rate.Every(time.Hour), 1)
		c.collLim.Allow() // use the burst token
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(20*time.Millisecond, cancel)
		start := time.Now()
		_, _, err := lookup3(c, ctx, ids("7ed", "253"))
		if !errors.Is(err, context.Canceled) || time.Since(start) > 2*time.Second {
			t.Errorf("err = %v after %v", err, time.Since(start))
		}
	})
}

func testJPEG(t testing.TB) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for y := range 30 {
		for x := range 40 {
			img.Set(x, y, color.RGBA{uint8(x * 6), uint8(y * 8), 120, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestArtCrop(t *testing.T) {
	var hits atomic.Int32
	body := testJPEG(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if strings.Contains(r.URL.Path, "bad") {
			_, _ = w.Write([]byte("definitely not an image"))
			return
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	c := newTestClient(t, "http://unused")
	ctx := context.Background()
	card := func(p string) Card {
		return Card{Name: "X", ImageURIs: &ImageURIs{ArtCrop: srv.URL + p}}
	}

	img, p, err := c.ArtCrop(ctx, card("/art_crop/front/a/b/x.jpg?111"))
	if err != nil || img.Bounds().Dx() != 40 {
		t.Fatalf("%v %v", img, err)
	}
	if want := filepath.Join(c.cacheDir, "images", "art_crop", "front", "a", "b", "x.jpg"); p != want {
		t.Errorf("path = %q, want %q", p, want)
	}
	if _, _, err := c.ArtCrop(ctx, card("/art_crop/front/a/b/x.jpg?222")); err != nil || hits.Load() != 1 {
		t.Errorf("second call with other timestamp: err=%v hits=%d", err, hits.Load())
	}

	// Concurrent calls for the same URL download once.
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := c.ArtCrop(ctx, card("/art_crop/same.jpg")); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if hits.Load() != 2 {
		t.Errorf("hits = %d, want 2", hits.Load())
	}

	// Non-image body: error, nothing cached.
	_, p, err = c.ArtCrop(ctx, card("/art_crop/bad.jpg"))
	if err == nil {
		t.Fatal("non-image body accepted")
	}
	u, _ := c.checkImageURL(srv.URL + "/art_crop/bad.jpg")
	badPath, _ := c.imagePath(u)
	if _, statErr := os.Stat(badPath); !os.IsNotExist(statErr) {
		t.Errorf("bad image cached at %q (%v)", badPath, statErr)
	}
}

func TestArtCropErrors(t *testing.T) {
	c := newTestClient(t, "http://unused")
	c.allowAnyImage = false
	cards := loadFixture(t)
	var delver Card
	for _, cd := range cards {
		if cd.Layout == "transform" {
			delver = cd
		}
	}
	if _, _, err := c.ArtCrop(context.Background(), delver); err == nil || !strings.Contains(err.Error(), "no top-level art_crop") {
		t.Errorf("transform card: %v", err)
	}
	for _, raw := range []string{
		"http://cards.scryfall.io/art_crop/x.jpg",
		"https://evil.example/art_crop/x.jpg",
		"https://scryfall.io.evil.example/x.jpg",
		"https://notscryfall.io/x.jpg",
		"file:///etc/passwd",
	} {
		card := Card{Name: "X", ImageURIs: &ImageURIs{ArtCrop: raw}}
		if _, _, err := c.ArtCrop(context.Background(), card); err == nil {
			t.Errorf("%s accepted", raw)
		}
	}
	for _, raw := range []string{"https://cards.scryfall.io/a.jpg", "https://scryfall.io/a.jpg"} {
		if _, err := c.checkImageURL(raw); err != nil {
			t.Errorf("%s rejected: %v", raw, err)
		}
	}
	u, _ := c.checkImageURL("https://cards.scryfall.io/../../../etc/x.jpg")
	p, err := c.imagePath(u)
	if err != nil || !strings.HasPrefix(p, filepath.Join(c.cacheDir, "images")+string(filepath.Separator)) {
		t.Errorf("traversal path = %q, %v", p, err)
	}
}

func TestImageConcurrencyBound(t *testing.T) {
	var cur, peak atomic.Int32
	body := testJPEG(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := cur.Add(1)
		defer cur.Add(-1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	c, err := New(Config{CacheDir: t.TempDir(), ImageConcurrency: 2}, zap.NewNop().Sugar())
	if err != nil {
		t.Fatal(err)
	}
	c.allowAnyImage = true
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			card := Card{Name: "X", ImageURIs: &ImageURIs{ArtCrop: srv.URL + "/art_crop/" + strconv.Itoa(i) + ".jpg"}}
			if _, _, err := c.ArtCrop(context.Background(), card); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if peak.Load() > 2 || peak.Load() < 1 {
		t.Errorf("peak concurrency = %d, want <= 2", peak.Load())
	}
}

func TestToRenderCardFixtures(t *testing.T) {
	cards := loadFixture(t)
	byName := map[string]Card{}
	for _, c := range cards {
		byName[c.Name] = c
	}
	tests := []struct {
		name string
		want render.Card
	}{
		{"Llanowar Elves", render.Card{Name: "Llanowar Elves", ManaCost: "{G}", TypeLine: "Creature — Elf Druid", OracleText: "{T}: Add {G}.",
			FlavorText: "Llanowar covers a million square miles, yet nobody enters the forest without the elves knowing it.",
			Power:      "1", Toughness: "1", Colors: []string{"G"}, ColorIdentity: []string{"G"}, Artist: "Jerry Tiritilli"}},
		{"Serra Angel", render.Card{Name: "Serra Angel", ManaCost: "{3}{W}{W}", TypeLine: "Creature — Angel",
			OracleText: "Flying\nVigilance (Attacking doesn't cause this creature to tap.)",
			FlavorText: "Her sword sings more beautifully than any choir.", Power: "4", Toughness: "4",
			Colors: []string{"W"}, ColorIdentity: []string{"W"}, Artist: "Mark Zug"}},
		{"Wrath of God", render.Card{Name: "Wrath of God", ManaCost: "{2}{W}{W}", TypeLine: "Sorcery",
			OracleText: "Destroy all creatures. They can't be regenerated.",
			Colors:     []string{"W"}, ColorIdentity: []string{"W"}, Artist: "Kev Walker"}},
		{"Prodigal Sorcerer", render.Card{Name: "Prodigal Sorcerer", ManaCost: "{2}{U}", TypeLine: "Creature — Human Wizard Sorcerer",
			OracleText: "{T}: This creature deals 1 damage to any target.",
			FlavorText: "He wastes his amazing talents on proving how amazing he really is.",
			Power:      "1", Toughness: "1", Colors: []string{"U"}, ColorIdentity: []string{"U"}, Artist: "Tony Szczudlo"}},
		{"Lightning Helix", render.Card{Name: "Lightning Helix", ManaCost: "{R}{W}", TypeLine: "Instant",
			OracleText: "Lightning Helix deals 3 damage to any target and you gain 3 life.",
			FlavorText: "Though less well-known than its army of soldiers, the Boros Legion's mage-priests are as respected by the innocent as they are hated by the ghosts of the guilty.",
			Colors:     []string{"R", "W"}, ColorIdentity: []string{"R", "W"}, Artist: "Kev Walker"}},
		{"Adarkar Wastes", render.Card{Name: "Adarkar Wastes", TypeLine: "Land",
			OracleText:    "{T}: Add {C}.\n{T}: Add {W} or {U}. This land deals 1 damage to you.",
			ColorIdentity: []string{"U", "W"}, Artist: "John Avon"}},
		{"Forest", render.Card{Name: "Forest", TypeLine: "Basic Land — Forest", OracleText: "({T}: Add {G}.)",
			ColorIdentity: []string{"G"}, Artist: "D. J. Cleland-Hura"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ToRenderCard(byName[tc.name])
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got.Colors, tc.want.Colors) || !slices.Equal(got.ColorIdentity, tc.want.ColorIdentity) {
				t.Errorf("colors = %v / %v", got.Colors, got.ColorIdentity)
			}
			got.Colors, got.ColorIdentity = nil, nil
			want := tc.want
			want.Colors, want.ColorIdentity = nil, nil
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v\nwant %+v", got, want)
			}
		})
	}

	_, err := ToRenderCard(byName["Delver of Secrets // Insectile Aberration"])
	if !errors.Is(err, render.ErrUnsupported) || !strings.Contains(err.Error(), "transform") || !strings.Contains(err.Error(), "Delver") {
		t.Errorf("transform err = %v", err)
	}
}

func TestMappedCardRenders(t *testing.T) {
	var elves Card
	for _, c := range loadFixture(t) {
		if c.Name == "Llanowar Elves" {
			elves = c
		}
	}
	rc, err := ToRenderCard(elves)
	if err != nil {
		t.Fatal(err)
	}
	art, err := decodeImage(testJPEG(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := render.Render(rc, art); err != nil {
		t.Fatalf("render: %v", err)
	}
}

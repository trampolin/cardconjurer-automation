package scryfall

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // register decoders for art_crop images
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const maxImageBytes = 32 << 20

// ErrNotFound is wrapped by LookupResult.For when Scryfall has no such printing.
var ErrNotFound = errors.New("scryfall: printing not found")

// LookupResult is the outcome of Lookup. When Lookup returns a nil error, every requested
// identifier ends up in exactly one of Cards, NotFound or Failed. After a cancellation
// error the result is partial: identifiers not yet resolved are in none of them.
type LookupResult struct {
	Cards    map[Identifier]Card  // keyed by Identifier.Key()
	NotFound []Identifier         // normalized, input order
	Failed   map[Identifier]error // keyed by Key(): chunk failed and no stale copy exists
}

// For returns the card for a raw (CSV-style) identifier, applying Key itself. The error
// wraps ErrNotFound for unknown or empty identifiers, or is the per-identifier failure.
func (r LookupResult) For(id Identifier) (Card, error) {
	k := id.Key()
	if card, ok := r.Cards[k]; ok {
		return card, nil
	}
	if err, ok := r.Failed[k]; ok {
		return Card{}, fmt.Errorf("lookup %s/%s: %w", k.Set, k.CollectorNumber, err)
	}
	return Card{}, fmt.Errorf("%w: set %q collector number %q", ErrNotFound, k.Set, k.CollectorNumber)
}

// keyLocks is a cancellable mutex per key whose entries are removed when nobody holds or
// waits.
type keyLocks struct {
	mu sync.Mutex
	m  map[string]*keyLock
}

type keyLock struct {
	ch   chan struct{} // capacity 1; a token in the channel means "held"
	refs int           // holders + waiters, guarded by keyLocks.mu
}

// release drops one reference and removes the entry when it was the last.
func (k *keyLocks) release(key string, e *keyLock) {
	k.mu.Lock()
	e.refs--
	if e.refs == 0 {
		delete(k.m, key)
	}
	k.mu.Unlock()
}

// lock blocks until the key is held or ctx is done. On success it returns the unlock
// func; on cancellation it returns a wrapped ctx error and holds no reference.
func (k *keyLocks) lock(ctx context.Context, key string) (func(), error) {
	k.mu.Lock()
	if k.m == nil {
		k.m = make(map[string]*keyLock)
	}
	e := k.m[key]
	if e == nil {
		e = &keyLock{ch: make(chan struct{}, 1)}
		k.m[key] = e
	}
	e.refs++
	k.mu.Unlock()
	select {
	case e.ch <- struct{}{}:
		var once sync.Once
		return func() {
			// Idempotent: a second call must not steal another holder's token.
			once.Do(func() {
				<-e.ch
				k.release(key, e)
			})
		}, nil
	case <-ctx.Done():
		k.release(key, e)
		return nil, fmt.Errorf("waiting for image lock: %w", ctx.Err())
	}
}

func (k *keyLocks) size() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.m)
}

// Source is what the rendering pipeline needs from Scryfall; *Client implements it.
type Source interface {
	Lookup(ctx context.Context, ids []Identifier) (LookupResult, error)
	ArtCrop(ctx context.Context, card Card) (image.Image, string, error)
}

var _ Source = (*Client)(nil)

// safeName makes s usable as one file name: lowercase (macOS is case-insensitive), and
// every byte outside [a-z0-9_-] percent-escaped, so no "..", "/" or "." survives.
func safeName(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch >= 'a' && ch <= 'z', ch >= '0' && ch <= '9', ch == '-', ch == '_':
			b.WriteByte(ch)
		default:
			fmt.Fprintf(&b, "%%%02X", ch)
		}
	}
	return b.String()
}

func (c *Client) cardPath(k Identifier) string {
	return filepath.Join(c.cacheDir, "cards", safeName(k.Set), safeName(k.CollectorNumber)+".json")
}

// writeFileAtomic writes data to a temp file in the target directory and renames it.
func writeFileAtomic(p string, data []byte) error {
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create cache dir: %w", err)
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmp) // best effort cleanup of the partial file
		if werr != nil {
			return fmt.Errorf("write temp file: %w", werr)
		}
		return fmt.Errorf("close temp file: %w", cerr)
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp) // best effort cleanup
		return fmt.Errorf("rename cache file: %w", err)
	}
	return nil
}

// readCard returns a cached card and its modification time. Missing, unreadable and
// corrupt files are misses.
func (c *Client) readCard(k Identifier) (Card, time.Time, bool) {
	p := c.cardPath(k)
	st, err := os.Stat(p)
	if err != nil {
		return Card{}, time.Time{}, false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return Card{}, time.Time{}, false
	}
	var card Card
	if err := json.Unmarshal(data, &card); err != nil || card.ID == "" ||
		(Identifier{Set: card.Set, CollectorNumber: card.CollectorNumber}).Key() != k {
		c.logger.Warnw("corrupt scryfall cache entry, refetching", "path", p)
		return Card{}, time.Time{}, false
	}
	return card, st.ModTime(), true
}

func (c *Client) writeCard(k Identifier, card Card) {
	data, err := json.Marshal(card)
	if err == nil {
		p := c.cardPath(k)
		if err = writeFileAtomic(p, data); err == nil {
			now := c.now()
			err = os.Chtimes(p, now, now)
		}
	}
	if err != nil {
		c.logger.Warnw("cannot write scryfall cache entry", "set", k.Set, "number", k.CollectorNumber, "error", err)
	}
}

// Lookup resolves printings. Cards are keyed by the normalized identifier
// (Identifier.Key); NotFound is normalized, in input order, deduplicated. Fresh cache
// entries are served without network access. A failing chunk does not abort the lookup:
// its cards fall back to a stale cache entry when one exists, otherwise they go to
// Failed. The error is non-nil only when ctx is cancelled (the partial result is still
// returned); stale entries are never used then.
//
// After a chunk fails with HTTP 429 (retries exhausted) no further chunk is requested:
// the remaining identifiers use their stale entry or go to Failed with an error wrapping
// the 429. Callers must not loop on Failed; retry later (the client-wide pause still
// applies to every request).
func (c *Client) Lookup(ctx context.Context, ids []Identifier) (LookupResult, error) {
	res := LookupResult{Cards: make(map[Identifier]Card), Failed: make(map[Identifier]error)}
	type miss struct {
		key   Identifier
		stale *Card
	}
	var misses []miss
	seen := make(map[Identifier]bool)

	for _, id := range ids {
		k := id.Key()
		if seen[k] {
			continue
		}
		seen[k] = true
		if k.Set == "" || k.CollectorNumber == "" {
			res.NotFound = append(res.NotFound, k)
			continue
		}
		card, mtime, ok := c.readCard(k)
		switch {
		case ok && c.now().Sub(mtime) < c.cardTTL:
			res.Cards[k] = card
		case ok:
			misses = append(misses, miss{k, &card})
		default:
			misses = append(misses, miss{key: k})
		}
	}

	// fail serves stale entries and records the rest as failed.
	fail := func(chunk []miss, err error) {
		stale := 0
		for _, m := range chunk {
			if m.stale != nil {
				res.Cards[m.key] = *m.stale
				stale++
			} else {
				res.Failed[m.key] = err
			}
		}
		if stale > 0 {
			c.logger.Warnw("scryfall refetch failed, using stale cache", "stale", stale, "count", len(chunk), "error", err)
		}
	}

	for start := 0; start < len(misses); start += MaxCollectionChunk {
		chunk := misses[start:min(start+MaxCollectionChunk, len(misses))]
		keys := make([]Identifier, len(chunk))
		for i, m := range chunk {
			keys[i] = m.key
		}
		got, err := c.fetchCollection(ctx, keys)
		if err != nil {
			if ctx.Err() != nil {
				return res, fmt.Errorf("scryfall lookup: %w", err)
			}
			fail(chunk, err)
			if isAPIStatus(err, http.StatusTooManyRequests) {
				if rest := misses[start+len(chunk):]; len(rest) > 0 {
					c.logger.Warnw("scryfall rate limited, not requesting the remaining chunks", "skipped", len(rest))
					fail(rest, fmt.Errorf("not requested after rate limit: %w", err))
				}
				break
			}
			continue
		}
		for _, m := range chunk {
			if card, ok := got[m.key]; ok {
				res.Cards[m.key] = card
				c.writeCard(m.key, card)
			} else {
				res.NotFound = append(res.NotFound, m.key)
			}
		}
	}
	return res, nil
}

// fetchCollection posts one chunk (at most MaxCollectionChunk keys) and matches the
// returned cards back by set + collector number; the response order is not guaranteed.
func (c *Client) fetchCollection(ctx context.Context, keys []Identifier) (map[Identifier]Card, error) {
	body, err := json.Marshal(struct {
		Identifiers []Identifier `json:"identifiers"`
	}{keys})
	if err != nil {
		return nil, fmt.Errorf("encode collection request: %w", err)
	}
	data, err := c.doAPI(ctx, classCollection, http.MethodPost, "/cards/collection", body)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Data []Card `json:"data"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("decode collection response: %w", err)
	}
	wanted := make(map[Identifier]bool, len(keys))
	for _, k := range keys {
		wanted[k] = true
	}
	got := make(map[Identifier]Card, len(resp.Data))
	for _, card := range resp.Data {
		k := Identifier{Set: card.Set, CollectorNumber: card.CollectorNumber}.Key()
		if wanted[k] {
			got[k] = card
		}
	}
	return got, nil
}

// checkImageURL accepts only https URLs on scryfall.io or *.scryfall.io.
func (c *Client) checkImageURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid image URL %q: %w", raw, err)
	}
	if c.allowAnyImage || (c.testImageHost != "" && u.Host == c.testImageHost) {
		return u, nil
	}
	host := strings.ToLower(u.Hostname())
	if u.Scheme != "https" || (host != "scryfall.io" && !strings.HasSuffix(host, ".scryfall.io")) {
		return nil, fmt.Errorf("refusing image URL %q: only https on scryfall.io is allowed", raw)
	}
	return u, nil
}

// imagePath maps an image URL to a file below <CacheDir>/images (query stripped).
func (c *Client) imagePath(u *url.URL) (string, error) {
	rel := path.Clean("/" + u.Path)
	if rel == "/" || strings.ContainsAny(rel, "\\\x00") {
		return "", fmt.Errorf("image URL %q has no usable path", u.String())
	}
	root := filepath.Join(c.cacheDir, "images")
	p := filepath.Join(root, filepath.FromSlash(rel))
	if r, err := filepath.Rel(root, p); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("image URL %q escapes the cache", u.String())
	}
	return p, nil
}

func decodeImage(data []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	return img, err
}

// ArtCrop returns the decoded art_crop image of a single-faced card and the cache file
// it is stored in. Downloads are cached forever by URL path (without the query).
func (c *Client) ArtCrop(ctx context.Context, card Card) (image.Image, string, error) {
	if card.ImageURIs == nil || card.ImageURIs.ArtCrop == "" {
		return nil, "", fmt.Errorf("card %q (%s %s, layout %q) has no top-level art_crop image",
			card.Name, card.Set, card.CollectorNumber, card.Layout)
	}
	u, err := c.checkImageURL(card.ImageURIs.ArtCrop)
	if err != nil {
		return nil, "", err
	}
	p, err := c.imagePath(u)
	if err != nil {
		return nil, "", err
	}

	if img, ok := c.readImage(p); ok {
		return img, p, nil
	}
	unlock, err := c.imgLocks.lock(ctx, p)
	if err != nil {
		return nil, "", fmt.Errorf("card %q: %w", card.Name, err)
	}
	defer unlock()
	if img, ok := c.readImage(p); ok { // another goroutine finished meanwhile
		return img, p, nil
	}

	select {
	case c.imgSem <- struct{}{}:
		defer func() { <-c.imgSem }()
	case <-ctx.Done():
		return nil, "", fmt.Errorf("card %q: waiting for image download slot: %w", card.Name, ctx.Err())
	}

	data, err := c.download(ctx, u.String())
	if err != nil {
		return nil, "", fmt.Errorf("card %q: %w", card.Name, err)
	}
	img, err := decodeImage(data)
	if err != nil {
		return nil, "", fmt.Errorf("card %q: decode art_crop: %w", card.Name, err)
	}
	if err := writeFileAtomic(p, data); err != nil {
		return nil, "", fmt.Errorf("card %q: %w", card.Name, err)
	}
	return img, p, nil
}

func (c *Client) readImage(p string) (image.Image, bool) {
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	img, err := decodeImage(data)
	if err != nil {
		c.logger.Warnw("corrupt cached image, refetching", "path", p)
		return nil, false
	}
	return img, true
}

func (c *Client) download(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build image request: %w", err)
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "image/*")
	resp, err := c.imgHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download image: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download image: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read image: %w", err)
	}
	if len(data) > maxImageBytes {
		return nil, fmt.Errorf("image exceeds %d bytes", maxImageBytes)
	}
	return data, nil
}

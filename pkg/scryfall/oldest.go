package scryfall

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// NoPrintingError is returned by OldestPrinting when Scryfall has no paper
// printing with that name. It matches ErrNotFound with errors.Is.
type NoPrintingError struct{ Name string }

func (e *NoPrintingError) Error() string {
	return fmt.Sprintf("no paper printing of %q found on Scryfall", e.Name)
}

// Is makes errors.Is(err, ErrNotFound) true.
func (e *NoPrintingError) Is(target error) bool { return target == ErrNotFound }

// oldestEntry is the on-disk form of a cached oldest-printing search.
type oldestEntry struct {
	Version int    `json:"cc_cache_version"`
	Name    string `json:"name"` // normalized name, guards against hash collisions
	Card    *Card  `json:"card"`
}

// NormalizeName lowercases, trims and collapses white space, so "Sol  Ring" and
// "sol ring" share one search and one cache entry.
func NormalizeName(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}

func (c *Client) oldestPath(norm string) string {
	sum := sha256.Sum256([]byte(norm))
	base := safeName(norm)
	if len(base) > 80 {
		base = base[:80]
		// Do not cut a %XX escape in half.
		if i := strings.LastIndexByte(base, '%'); i >= 0 && i > len(base)-3 {
			base = base[:i]
		}
	}
	return filepath.Join(c.cacheDir, "oldest", base+"-"+hex.EncodeToString(sum[:8])+".json")
}

func (c *Client) readOldest(norm string) (Card, time.Time, bool) {
	p := c.oldestPath(norm)
	st, err := os.Stat(p)
	if err != nil {
		return Card{}, time.Time{}, false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return Card{}, time.Time{}, false
	}
	var entry oldestEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		c.logger.Warnw("corrupt scryfall oldest-printing cache entry, refetching", "path", p)
		return Card{}, time.Time{}, false
	}
	if entry.Name != norm || entry.Card == nil {
		return Card{}, time.Time{}, false
	}
	switch entry.Version {
	case cacheEntryVersion:
		return *entry.Card, st.ModTime(), true
	case previousCacheEntryVersion:
		// Expired on purpose: refetched, served only when that fails.
		return *entry.Card, time.Time{}, true
	}
	return Card{}, time.Time{}, false
}

func (c *Client) writeOldest(norm string, card Card) {
	data, err := json.Marshal(oldestEntry{Version: cacheEntryVersion, Name: norm, Card: &card})
	if err == nil {
		p := c.oldestPath(norm)
		if err = writeFileAtomic(p, data); err == nil {
			now := c.now()
			err = os.Chtimes(p, now, now)
		}
	}
	if err != nil {
		c.logger.Warnw("cannot write scryfall oldest-printing cache entry", "name", norm, "error", err)
	}
}

// OldestPrintingQuery returns the Scryfall search query of OldestPrinting for a
// card name: exact name, paper only, no oversized cards, no gold-bordered
// reprints, no memorabilia. Scryfall does not accept backslash escapes: the name
// is quoted with double quotes, or with single quotes when it contains a double
// quote. A name with both kinds of quote cannot be expressed (ok is false).
func OldestPrintingQuery(name string) (q string, ok bool) {
	quote := `"`
	if strings.Contains(name, `"`) {
		if strings.Contains(name, `'`) {
			return "", false
		}
		quote = `'`
	}
	return `!` + quote + name + quote + ` game:paper -is:oversized -border:gold -st:memorabilia`, true
}

// OldestPrinting returns the oldest paper printing of the card with this
// (front) name: one search, first page only, see PickOldest. A name Scryfall does
// not know gives a *NoPrintingError. The result is cached on disk for the card
// TTL; an expired entry is served when the refetch fails (never after a
// cancellation).
func (c *Client) OldestPrinting(ctx context.Context, name string) (Card, error) {
	norm := NormalizeName(name)
	if norm == "" {
		return Card{}, fmt.Errorf("scryfall: oldest printing: empty name")
	}
	cached, mtime, ok := c.readOldest(norm)
	if ok && c.now().Sub(mtime) < c.cardTTL {
		return cached, nil
	}
	fresh, err := c.fetchOldest(ctx, strings.Join(strings.Fields(name), " "))
	if err != nil {
		var noPrint *NoPrintingError
		if ok && ctx.Err() == nil && !errors.As(err, &noPrint) {
			c.logger.Warnw("scryfall oldest-printing refetch failed, using stale cache", "name", name, "error", err)
			return cached, nil
		}
		return Card{}, err
	}
	c.writeOldest(norm, fresh)
	return fresh, nil
}

func (c *Client) fetchOldest(ctx context.Context, name string) (Card, error) {
	q := url.Values{}
	query, ok := OldestPrintingQuery(name)
	if !ok {
		return Card{}, &NoPrintingError{Name: name}
	}
	q.Set("q", query)
	q.Set("unique", "prints")
	q.Set("order", "released")
	q.Set("dir", "asc")
	data, err := c.doAPI(ctx, classSearch, http.MethodGet, "/cards/search?"+q.Encode(), nil)
	if err != nil {
		if isAPIStatus(err, http.StatusNotFound) {
			return Card{}, &NoPrintingError{Name: name}
		}
		return Card{}, fmt.Errorf("search oldest printing of %q: %w", name, err)
	}
	var resp struct {
		Data []Card `json:"data"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return Card{}, fmt.Errorf("decode search response for %q: %w", name, err)
	}
	card, ok := PickOldest(resp.Data)
	if !ok {
		return Card{}, &NoPrintingError{Name: name}
	}
	return card, nil
}

// PickOldest chooses the printing with the earliest released_at; ties go to the
// lowest collector number (leading digits numerically, then the whole text),
// then to the lowest set code.
func PickOldest(cards []Card) (Card, bool) {
	if len(cards) == 0 {
		return Card{}, false
	}
	best := cards[0]
	for _, cd := range cards[1:] {
		if olderPrinting(cd, best) {
			best = cd
		}
	}
	if !best.IsStamped() {
		return best, true
	}
	// A stamped pick is replaced by the oldest unstamped printing of the same art.
	ill := best.FrontIllustrationID()
	if ill == "" {
		return best, true
	}
	var alt *Card
	for i := range cards {
		cd := cards[i]
		if cd.IsStamped() || cd.FrontIllustrationID() != ill {
			continue
		}
		if alt == nil || olderPrinting(cd, *alt) {
			alt = &cards[i]
		}
	}
	if alt != nil {
		return *alt, true
	}
	return best, true
}

func olderPrinting(a, b Card) bool {
	// An unknown date sorts last.
	if a.ReleasedAt != b.ReleasedAt {
		if a.ReleasedAt == "" {
			return false
		}
		if b.ReleasedAt == "" {
			return true
		}
		return a.ReleasedAt < b.ReleasedAt
	}
	if cmp := compareCollector(a.CollectorNumber, b.CollectorNumber); cmp != 0 {
		return cmp < 0
	}
	return a.Set < b.Set
}

// compareCollector orders collector numbers by their leading digits as a number
// (so 9 < 10), then by the full text. A number without leading digits sorts
// after numbers with them.
func compareCollector(a, b string) int {
	na, oka := leadingNumber(a)
	nb, okb := leadingNumber(b)
	switch {
	case oka && okb && na != nb:
		if na < nb {
			return -1
		}
		return 1
	case oka && !okb:
		return -1
	case !oka && okb:
		return 1
	}
	return strings.Compare(a, b)
}

func leadingNumber(s string) (int, bool) {
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0, false
	}
	n, err := strconv.Atoi(s[:end])
	if err != nil {
		return 0, false
	}
	return n, true
}

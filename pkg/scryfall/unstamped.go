package scryfall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

// unstampedEntry is the on-disk form of a cached unstamped-printing search. A nil
// Card caches "no replacement".
type unstampedEntry struct {
	Version        int    `json:"cc_cache_version"`
	IllustrationID string `json:"illustration_id"`
	OracleID       string `json:"oracle_id"`
	Card           *Card  `json:"card"`
}

func (c *Client) unstampedPath(illustrationID string) string {
	return filepath.Join(c.cacheDir, "unstamped", safeName(illustrationID)+".json")
}

func (c *Client) readUnstamped(illustrationID, oracleID string) (*Card, time.Time, bool) {
	p := c.unstampedPath(illustrationID)
	st, err := os.Stat(p)
	if err != nil {
		return nil, time.Time{}, false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, time.Time{}, false
	}
	var entry unstampedEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		c.logger.Warnw("corrupt scryfall unstamped cache entry, refetching", "path", p)
		return nil, time.Time{}, false
	}
	if entry.Version != cacheEntryVersion || entry.IllustrationID != illustrationID || entry.OracleID != oracleID {
		return nil, time.Time{}, false
	}
	return entry.Card, st.ModTime(), true
}

func (c *Client) writeUnstamped(illustrationID, oracleID string, card *Card) {
	data, err := json.Marshal(unstampedEntry{Version: cacheEntryVersion, IllustrationID: illustrationID, OracleID: oracleID, Card: card})
	if err == nil {
		p := c.unstampedPath(illustrationID)
		if err = writeFileAtomic(p, data); err == nil {
			now := c.now()
			err = os.Chtimes(p, now, now)
		}
	}
	if err != nil {
		c.logger.Warnw("cannot write scryfall unstamped cache entry", "illustrationId", illustrationID, "error", err)
	}
}

// UnstampedPrinting returns the oldest unstamped paper printing with the same
// front artwork as a stamped card (datestamped or promo-pack stamped art): one
// search, first page only. It returns card, false, nil without any request when
// the card is not stamped or has no oracle or front illustration id, and when
// Scryfall has no usable result (404). Results, including "none", are cached per
// illustration for the card TTL; an expired entry is served when the refetch
// fails (never after a cancellation).
func (c *Client) UnstampedPrinting(ctx context.Context, card Card) (Card, bool, error) {
	if !card.IsStamped() {
		return card, false, nil
	}
	oracleID, illID := card.EffectiveOracleID(), card.FrontIllustrationID()
	if oracleID == "" || illID == "" {
		return card, false, nil
	}
	result := func(r *Card) (Card, bool, error) {
		if r == nil {
			return card, false, nil
		}
		return *r, true, nil
	}
	cached, mtime, ok := c.readUnstamped(illID, oracleID)
	if ok && c.now().Sub(mtime) < c.cardTTL {
		return result(cached)
	}
	fresh, err := c.fetchUnstamped(ctx, oracleID, illID)
	if err != nil {
		if ok && ctx.Err() == nil && !errors.Is(err, context.Canceled) {
			c.logger.Warnw("scryfall unstamped refetch failed, using stale cache", "illustrationId", illID, "error", err)
			return result(cached)
		}
		return card, false, err
	}
	c.writeUnstamped(illID, oracleID, fresh)
	return result(fresh)
}

func (c *Client) fetchUnstamped(ctx context.Context, oracleID, illID string) (*Card, error) {
	q := url.Values{}
	q.Set("q", "oracleid:"+oracleID+" illustrationid:"+illID+
		" game:paper -is:datestamped -is:stamped -is:oversized -border:gold -st:memorabilia")
	q.Set("unique", "prints")
	q.Set("order", "released")
	q.Set("dir", "asc")
	data, err := c.doAPI(ctx, classSearch, http.MethodGet, "/cards/search?"+q.Encode(), nil)
	if err != nil {
		if isAPIStatus(err, http.StatusNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("search unstamped printing of illustration %s: %w", illID, err)
	}
	var resp struct {
		Data []Card `json:"data"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("decode unstamped search response: %w", err)
	}
	var usable []Card
	for _, cd := range resp.Data {
		if cd.IsStamped() || cd.FrontIllustrationID() != illID || cd.EffectiveOracleID() != oracleID {
			continue
		}
		usable = append(usable, cd)
	}
	best, ok := PickOldest(usable)
	if !ok {
		return nil, nil
	}
	return &best, nil
}

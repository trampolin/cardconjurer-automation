package scryfall

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// MaxSearchPages is the number of /cards/search pages Printings follows (175 cards
// per page); further pages are cut off and logged.
const MaxSearchPages = 10

// searchEntry is the on-disk form of a cached printings search.
type searchEntry struct {
	Version int    `json:"cc_cache_version"`
	Cards   []Card `json:"cards"`
}

func (c *Client) searchPath(oracleID string) string {
	return filepath.Join(c.cacheDir, "search", safeName(oracleID)+".json")
}

// readSearch returns a cached printings list and its modification time. Missing,
// corrupt and other-version files are misses.
func (c *Client) readSearch(oracleID string) ([]Card, time.Time, bool) {
	p := c.searchPath(oracleID)
	st, err := os.Stat(p)
	if err != nil {
		return nil, time.Time{}, false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, time.Time{}, false
	}
	var entry searchEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		c.logger.Warnw("corrupt scryfall search cache entry, refetching", "path", p)
		return nil, time.Time{}, false
	}
	if entry.Version == previousCacheEntryVersion {
		return entry.Cards, time.Time{}, true
	}
	if entry.Version != cacheEntryVersion {
		c.logger.Debugw("scryfall search cache entry of another version, refetching", "path", p, "version", entry.Version)
		return nil, time.Time{}, false
	}
	return entry.Cards, st.ModTime(), true
}

func (c *Client) writeSearch(oracleID string, cards []Card) {
	if cards == nil {
		cards = []Card{}
	}
	data, err := json.Marshal(searchEntry{Version: cacheEntryVersion, Cards: cards})
	if err == nil {
		p := c.searchPath(oracleID)
		if err = writeFileAtomic(p, data); err == nil {
			now := c.now()
			err = os.Chtimes(p, now, now)
		}
	}
	if err != nil {
		c.logger.Warnw("cannot write scryfall search cache entry", "oracleId", oracleID, "error", err)
	}
}

// Printings lists the paper printings of the card with this oracle id, one per
// distinct artwork (unique=art), newest first, following next_page for up to
// MaxSearchPages pages. Scryfall answers 404 for no results; that is an empty list.
// The list is cached on disk for the card TTL; an expired entry is served when the
// refetch fails (never after a cancellation).
func (c *Client) Printings(ctx context.Context, oracleID string) ([]Card, error) {
	oracleID = strings.TrimSpace(oracleID)
	if oracleID == "" {
		return nil, fmt.Errorf("scryfall: printings: empty oracle id")
	}
	cached, mtime, ok := c.readSearch(oracleID)
	if ok && c.now().Sub(mtime) < c.cardTTL {
		return cached, nil
	}
	fresh, err := c.fetchPrintings(ctx, oracleID)
	if err != nil {
		if ok && ctx.Err() == nil {
			c.logger.Warnw("scryfall printings refetch failed, using stale cache", "oracleId", oracleID, "error", err)
			return cached, nil
		}
		return nil, err
	}
	c.writeSearch(oracleID, fresh)
	return fresh, nil
}

func (c *Client) fetchPrintings(ctx context.Context, oracleID string) ([]Card, error) {
	q := url.Values{}
	q.Set("q", "oracleid:"+oracleID+" game:paper")
	q.Set("unique", "art")
	q.Set("order", "released")
	q.Set("dir", "desc")
	path := "/cards/search?" + q.Encode()

	all := []Card{}
	for page := 1; ; page++ {
		data, err := c.doAPI(ctx, classSearch, http.MethodGet, path, nil)
		if err != nil {
			if page == 1 && isAPIStatus(err, http.StatusNotFound) {
				return all, nil
			}
			return nil, fmt.Errorf("search printings of %s (page %d): %w", oracleID, page, err)
		}
		var resp struct {
			Data     []Card `json:"data"`
			HasMore  bool   `json:"has_more"`
			NextPage string `json:"next_page"`
		}
		if err := json.Unmarshal(data, &resp); err != nil {
			return nil, fmt.Errorf("decode search response (page %d): %w", page, err)
		}
		all = append(all, resp.Data...)
		if !resp.HasMore || resp.NextPage == "" {
			return all, nil
		}
		if page >= MaxSearchPages {
			c.logger.Warnw("scryfall printings cut off after the page limit", "oracleId", oracleID,
				"pages", page, "printings", len(all))
			return all, nil
		}
		if path, err = c.nextPagePath(resp.NextPage); err != nil {
			return nil, err
		}
	}
}

// nextPagePath turns Scryfall's absolute next_page URL into the request path and query
// for doAPI. It must point at the API host, so a response cannot redirect us elsewhere.
func (c *Client) nextPagePath(next string) (string, error) {
	u, err := url.Parse(next)
	if err != nil {
		return "", fmt.Errorf("invalid next_page %q: %w", next, err)
	}
	base, err := url.Parse(c.baseURL)
	if err != nil || u.Host != base.Host {
		return "", fmt.Errorf("refusing next_page %q: not on the API host", next)
	}
	return strings.TrimPrefix(u.RequestURI(), strings.TrimRight(base.Path, "/")), nil
}

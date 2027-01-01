package scryfall

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestUnstampedPrintingStaleNotServedAfterCancel(t *testing.T) {
	api := newOldestAPI(t, []Card{stampCard("xln", "46", "2017-09-29", "art1")})
	c := newTestClient(t, api.srv.URL)
	stamped := stampCard("pxln", "46s", "", "art1", "datestamped")
	if _, ok, err := c.UnstampedPrinting(t.Context(), stamped); err != nil || !ok {
		t.Fatalf("first: ok=%v err=%v", ok, err)
	}
	c.now = func() time.Time { return time.Now().Add(30 * 24 * time.Hour) }
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	got, ok, err := c.UnstampedPrinting(ctx, stamped)
	if err == nil || ok || !errors.Is(err, context.Canceled) || got.CollectorNumber != "46s" {
		t.Fatalf("cancelled: %+v ok=%v err=%v", got, ok, err)
	}
}

func TestUnstampedPrintingCachedNoneStaleFallback(t *testing.T) {
	api := newOldestAPI(t, nil)
	api.status = http.StatusNotFound
	c := newTestClient(t, api.srv.URL)
	stamped := stampCard("pxln", "46s", "", "art1", "datestamped")
	if _, ok, err := c.UnstampedPrinting(t.Context(), stamped); err != nil || ok {
		t.Fatalf("first: ok=%v err=%v", ok, err)
	}
	c.now = func() time.Time { return time.Now().Add(30 * 24 * time.Hour) }
	api.mu.Lock()
	api.status = http.StatusBadRequest
	api.mu.Unlock()
	got, ok, err := c.UnstampedPrinting(t.Context(), stamped)
	if err != nil || ok || got.CollectorNumber != "46s" {
		t.Fatalf("stale none: %+v ok=%v err=%v", got, ok, err)
	}
}

func TestUnstampedPrintingCacheMismatchRefetches(t *testing.T) {
	api := newOldestAPI(t, []Card{stampCard("xln", "46", "2017-09-29", "art1")})
	c := newTestClient(t, api.srv.URL)
	data, err := json.Marshal(unstampedEntry{Version: cacheEntryVersion - 1, IllustrationID: "art1", OracleID: "o1", Card: &Card{Set: "old", CollectorNumber: "1"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(c.unstampedPath("art1"), data); err != nil {
		t.Fatal(err)
	}
	got, ok, err := c.UnstampedPrinting(t.Context(), stampCard("pxln", "46s", "", "art1", "datestamped"))
	if err != nil || !ok || got.Set != "xln" || api.count() != 1 {
		t.Fatalf("got %+v ok=%v err=%v requests=%d", got, ok, err, api.count())
	}
}

func TestUnstampedPrintingCorruptCacheRefetches(t *testing.T) {
	api := newOldestAPI(t, []Card{stampCard("xln", "46", "2017-09-29", "art1")})
	c := newTestClient(t, api.srv.URL)
	if err := writeFileAtomic(c.unstampedPath("art1"), []byte("{not json")); err != nil {
		t.Fatal(err)
	}
	got, ok, err := c.UnstampedPrinting(t.Context(), stampCard("pxln", "46s", "", "art1", "datestamped"))
	if err != nil || !ok || got.Set != "xln" {
		t.Fatalf("got %+v ok=%v err=%v", got, ok, err)
	}
}

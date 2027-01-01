package scryfall

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func stampCard(set, num, date, ill string, promo ...string) Card {
	return Card{Set: set, CollectorNumber: num, ReleasedAt: date, OracleID: "o1", IllustrationID: ill, PromoTypes: promo}
}

func TestIsStamped(t *testing.T) {
	tests := []struct {
		name  string
		promo []string
		want  bool
	}{
		{"none", nil, false},
		{"other promo", []string{"setpromo", "prerelease"}, false},
		{"datestamped", []string{"setpromo", "prerelease", "datestamped"}, true},
		{"stamped", []string{"setpromo", "promopack", "stamped"}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := (Card{PromoTypes: tc.promo}).IsStamped(); got != tc.want {
				t.Fatalf("IsStamped = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPickOldestAvoidsStamped(t *testing.T) {
	tests := []struct {
		name  string
		cards []Card
		num   string
	}{
		{"stamped oldest, unstamped same art later", []Card{
			stampCard("pxln", "46s", "2017-09-01", "art1", "datestamped"),
			stampCard("xln", "46", "2017-09-29", "art1"),
			stampCard("plst", "XLN-46", "2023-11-03", "art1"),
		}, "46"},
		{"only a different art is unstamped", []Card{
			stampCard("pxln", "46s", "2017-09-01", "art1", "datestamped"),
			stampCard("xln", "47", "2017-09-29", "art2"),
		}, "46s"},
		{"unstamped oldest stays", []Card{
			stampCard("xln", "46", "2017-09-29", "art1"),
			stampCard("pxln", "46s", "2017-10-01", "art1", "datestamped"),
		}, "46"},
		{"no illustration id", []Card{
			stampCard("pxln", "46s", "2017-09-01", "", "datestamped"),
			stampCard("xln", "46", "2017-09-29", ""),
		}, "46s"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := PickOldest(tc.cards)
			if !ok || got.CollectorNumber != tc.num {
				t.Fatalf("PickOldest = %s, want %s", got.CollectorNumber, tc.num)
			}
		})
	}
}

func TestUnstampedPrintingQueryAndFilter(t *testing.T) {
	api := newOldestAPI(t, []Card{
		stampCard("pxln", "46p", "2017-09-01", "art1", "stamped"),
		stampCard("other", "1", "2017-09-15", "art2"),                                                        // other artwork
		{Set: "bad", CollectorNumber: "1", ReleasedAt: "2017-09-16", OracleID: "o2", IllustrationID: "art1"}, // other card
		stampCard("xln", "46", "2017-09-29", "art1"),
		stampCard("plst", "XLN-46", "2023-11-03", "art1"),
	})
	c := newTestClient(t, api.srv.URL)
	got, ok, err := c.UnstampedPrinting(t.Context(), stampCard("pxln", "46s", "2017-09-01", "art1", "datestamped"))
	if err != nil || !ok || got.Set != "xln" || got.CollectorNumber != "46" {
		t.Fatalf("got %s %s ok=%v err=%v", got.Set, got.CollectorNumber, ok, err)
	}
	q := api.queries[0]
	want := map[string]string{
		"q":      "oracleid:o1 illustrationid:art1 game:paper -is:datestamped -is:stamped -is:oversized -border:gold -st:memorabilia",
		"unique": "prints", "order": "released", "dir": "asc",
	}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("query %s = %q, want %q", k, q.Get(k), v)
		}
	}

	// Cached per illustration: another stamped printing of the same art costs no request.
	got, ok, err = c.UnstampedPrinting(t.Context(), stampCard("pxln", "46p", "2017-09-01", "art1", "stamped"))
	if err != nil || !ok || got.CollectorNumber != "46" || api.count() != 1 {
		t.Fatalf("cached: %+v ok=%v err=%v requests=%d", got, ok, err, api.count())
	}
	if _, err := os.Stat(filepath.Join(c.cacheDir, "unstamped", "art1.json")); err != nil {
		t.Errorf("cache file: %v", err)
	}
}

func TestUnstampedPrintingDFCFaceIDs(t *testing.T) {
	api := newOldestAPI(t, []Card{{
		Set: "soi", CollectorNumber: "5", ReleasedAt: "2016-04-08",
		CardFaces: []CardFace{{OracleID: "o-dfc", IllustrationID: "front"}, {OracleID: "o-dfc", IllustrationID: "back"}},
	}})
	c := newTestClient(t, api.srv.URL)
	stamped := Card{
		Set: "psoi", CollectorNumber: "5s", PromoTypes: []string{"datestamped"},
		CardFaces: []CardFace{{OracleID: "o-dfc", IllustrationID: "front"}, {OracleID: "o-dfc", IllustrationID: "back"}},
	}
	got, ok, err := c.UnstampedPrinting(t.Context(), stamped)
	if err != nil || !ok || got.Set != "soi" {
		t.Fatalf("got %+v ok=%v err=%v", got, ok, err)
	}
	if q := api.queries[0].Get("q"); q != "oracleid:o-dfc illustrationid:front game:paper -is:datestamped -is:stamped -is:oversized -border:gold -st:memorabilia" {
		t.Fatalf("q = %q", q)
	}
}

func TestUnstampedPrintingNoRequest(t *testing.T) {
	api := newOldestAPI(t, nil)
	c := newTestClient(t, api.srv.URL)
	for name, card := range map[string]Card{
		"not stamped":     stampCard("xln", "46", "", "art1"),
		"no illustration": {OracleID: "o1", PromoTypes: []string{"stamped"}},
		"no oracle":       {IllustrationID: "art1", PromoTypes: []string{"datestamped"}},
	} {
		got, ok, err := c.UnstampedPrinting(t.Context(), card)
		if err != nil || ok || got.CollectorNumber != card.CollectorNumber {
			t.Errorf("%s: got %+v ok=%v err=%v", name, got, ok, err)
		}
	}
	if api.count() != 0 {
		t.Fatalf("%d requests, want 0", api.count())
	}
}

func TestUnstampedPrintingNoneIsCached(t *testing.T) {
	api := newOldestAPI(t, nil)
	api.status = http.StatusNotFound
	c := newTestClient(t, api.srv.URL)
	stamped := stampCard("pxln", "46s", "", "art1", "datestamped")
	for i := range 2 {
		got, ok, err := c.UnstampedPrinting(t.Context(), stamped)
		if err != nil || ok || got.CollectorNumber != "46s" {
			t.Fatalf("call %d: %+v ok=%v err=%v", i, got, ok, err)
		}
	}
	if api.count() != 1 {
		t.Fatalf("%d requests, want 1 (none is cached)", api.count())
	}
}

func TestUnstampedPrintingOnlyStampedResults(t *testing.T) {
	api := newOldestAPI(t, []Card{stampCard("pxln", "46p", "2017-09-01", "art1", "stamped")})
	c := newTestClient(t, api.srv.URL)
	_, ok, err := c.UnstampedPrinting(t.Context(), stampCard("pxln", "46s", "", "art1", "datestamped"))
	if err != nil || ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestUnstampedPrintingStaleAndErrors(t *testing.T) {
	api := newOldestAPI(t, []Card{stampCard("xln", "46", "2017-09-29", "art1")})
	c := newTestClient(t, api.srv.URL)
	stamped := stampCard("pxln", "46s", "", "art1", "datestamped")
	if _, ok, err := c.UnstampedPrinting(t.Context(), stamped); err != nil || !ok {
		t.Fatalf("first: ok=%v err=%v", ok, err)
	}
	c.now = func() time.Time { return time.Now().Add(30 * 24 * time.Hour) }
	api.mu.Lock()
	api.status = http.StatusBadRequest
	api.mu.Unlock()
	got, ok, err := c.UnstampedPrinting(t.Context(), stamped)
	if err != nil || !ok || got.CollectorNumber != "46" {
		t.Fatalf("stale: %+v ok=%v err=%v", got, ok, err)
	}
	// Without a cache entry the error propagates and the card stays.
	other := stampCard("pxln", "99s", "", "art9", "datestamped")
	got, ok, err = c.UnstampedPrinting(t.Context(), other)
	var ae *APIError
	if err == nil || ok || got.CollectorNumber != "99s" || !errors.As(err, &ae) {
		t.Fatalf("error: %+v ok=%v err=%v", got, ok, err)
	}
}

func TestCacheVersion3IsStaleFallback(t *testing.T) {
	// A version-3 oldest entry (no promo_types) is refetched, and served when that fails.
	api := newOldestAPI(t, []Card{{Name: "Sol Ring", Set: "lea", CollectorNumber: "269", ReleasedAt: "1993-08-05"}})
	c := newTestClient(t, api.srv.URL)
	data, err := json.Marshal(map[string]any{
		"cc_cache_version": 3, "name": "sol ring",
		"card": Card{Name: "Sol Ring", Set: "old", CollectorNumber: "1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(c.oldestPath("sol ring"), data); err != nil {
		t.Fatal(err)
	}

	got, err := c.OldestPrinting(t.Context(), "Sol Ring")
	if err != nil || got.Set != "lea" || api.count() != 1 {
		t.Fatalf("refetch: %+v err=%v requests=%d", got, err, api.count())
	}

	// Rewrite the v3 entry, then fail the refetch: the stale v3 card is served.
	if err := writeFileAtomic(c.oldestPath("sol ring"), data); err != nil {
		t.Fatal(err)
	}
	api.mu.Lock()
	api.status = http.StatusBadRequest
	api.mu.Unlock()
	got, err = c.OldestPrinting(t.Context(), "Sol Ring")
	if err != nil || got.Set != "old" {
		t.Fatalf("stale v3: %+v err=%v", got, err)
	}

	// Version 2 stays a plain miss.
	data2 := []byte(`{"cc_cache_version":2,"name":"sol ring","card":{"set":"v2"}}`)
	if err := writeFileAtomic(c.oldestPath("sol ring"), data2); err != nil {
		t.Fatal(err)
	}
	if _, err := c.OldestPrinting(t.Context(), "Sol Ring"); err == nil {
		t.Fatal("version 2 must not be served")
	}

	// Printings search cache, version 3.
	sdata, _ := json.Marshal(map[string]any{"cc_cache_version": 3, "cards": []Card{{Set: "s3", CollectorNumber: "1"}}})
	if err := writeFileAtomic(c.searchPath("oid"), sdata); err != nil {
		t.Fatal(err)
	}
	list, err := c.Printings(t.Context(), "oid")
	if err != nil || len(list) != 1 || list[0].Set != "s3" {
		t.Fatalf("stale v3 search: %+v err=%v", list, err)
	}
}

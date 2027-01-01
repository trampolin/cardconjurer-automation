package scryfall

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Cache entries written before the cache format had a version (the bare Card JSON, no
// border_color) must be refetched, and the refetched entry must then be served from the
// cache.
func TestOldFormatCardCacheEntryRefetched(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	c := newTestClient(t, api.srv.URL)
	k := Identifier{"7ed", "253"}
	if err := os.MkdirAll(filepath.Dir(c.cardPath(k)), 0o755); err != nil {
		t.Fatal(err)
	}
	old, _ := json.Marshal(Card{ID: "x", Name: "Old", Layout: "normal", Set: "7ed", CollectorNumber: "253"})
	if err := os.WriteFile(c.cardPath(k), old, 0o644); err != nil {
		t.Fatal(err)
	}
	found, _, err := lookup3(c, context.Background(), []Identifier{k})
	if err != nil || found[k].Name != "Llanowar Elves" || len(api.requests()) != 1 {
		t.Fatalf("found=%q err=%v reqs=%d", found[k].Name, err, len(api.requests()))
	}
	found, _, err = lookup3(c, context.Background(), []Identifier{k})
	if err != nil || found[k].Name != "Llanowar Elves" || len(api.requests()) != 1 {
		t.Fatalf("second lookup: found=%q err=%v reqs=%d, want a cache hit", found[k].Name, err, len(api.requests()))
	}
}

func TestBorderColorMapped(t *testing.T) {
	var c Card
	if err := json.Unmarshal([]byte(`{"id":"a","border_color":"borderless"}`), &c); err != nil || c.BorderColor != "borderless" {
		t.Fatalf("border color = %q, err %v", c.BorderColor, err)
	}
}

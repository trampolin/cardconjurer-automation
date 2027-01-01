package scryfall

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestOldestPrintingStaleOnServerError(t *testing.T) {
	api := newOldestAPI(t, []Card{{Name: "Sol Ring", Set: "lea", CollectorNumber: "269", ReleasedAt: "1993-08-05"}})
	c := newTestClient(t, api.srv.URL)
	if _, err := c.OldestPrinting(t.Context(), "Sol Ring"); err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return time.Now().Add(30 * 24 * time.Hour) }
	api.mu.Lock()
	api.status = http.StatusServiceUnavailable
	api.mu.Unlock()
	got, err := c.OldestPrinting(t.Context(), "sol ring")
	if err != nil || got.Set != "lea" || got.CollectorNumber != "269" {
		t.Fatalf("stale on 503: %+v, %v", got, err)
	}
}

func TestOldestPrintingOddNamesCache(t *testing.T) {
	names := []string{`"Ach! Hans, Run!"`, "Lim-Dûl’s Vault", "Fire // Ice", strings.Repeat("Very Long Name ", 20)}
	api := newOldestAPI(t, []Card{{Name: "X", Set: "s", CollectorNumber: "1", ReleasedAt: "2000-01-01"}})
	c := newTestClient(t, api.srv.URL)
	for _, n := range names {
		if _, err := c.OldestPrinting(t.Context(), n); err != nil {
			t.Fatalf("%q: %v", n, err)
		}
	}
	before := api.count()
	for _, n := range names {
		if _, err := c.OldestPrinting(t.Context(), n); err != nil {
			t.Fatalf("%q: %v", n, err)
		}
	}
	if api.count() != before {
		t.Fatalf("second round hit HTTP: %d -> %d", before, api.count())
	}
}

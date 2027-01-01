package scryfall

import (
	"context"
	"encoding/json"
	"image"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestIsCreatureSagaEdgeCases(t *testing.T) {
	for _, tc := range []struct {
		typeLine string
		want     bool
	}{
		{"Enchantment Creature — Saga Knight", true},
		{"Enchantment — Saga", false},
		{"Legendary Creature — Avatar", false},
		{"Creature — Saga", true},
		{"Enchantment Land — Urza's Saga", false},
		{"Artifact Creature — Saga Construct", true},
		{"", false},
		{"Enchantment Creature - Saga Knight", false}, // ASCII hyphen is not the separator
	} {
		t.Run(tc.typeLine, func(t *testing.T) {
			if got := IsCreatureSaga(tc.typeLine); got != tc.want {
				t.Errorf("IsCreatureSaga(%q) = %v, want %v", tc.typeLine, got, tc.want)
			}
		})
	}
}

func TestCreatureSagaArtBounds(t *testing.T) {
	tests := []struct {
		name       string
		rect       image.Rectangle
		borderless bool
		unchanged  bool
	}{
		{"non-zero min", image.Rect(-30, 50, 70, 250), false, false},
		{"non-zero min borderless", image.Rect(-30, 50, 70, 250), true, false},
		{"wide image", image.Rect(0, 0, 2000, 100), false, false},
		{"tiny 1x1", image.Rect(0, 0, 1, 1), false, true},
		{"tiny 4x4 borderless", image.Rect(0, 0, 4, 4), true, true},
		{"empty", image.Rect(0, 0, 0, 0), false, true},
		{"10 px high", image.Rect(0, 0, 10, 10), false, true}, // 1..8 = 7 rows < 8
		{"10 px high borderless", image.Rect(0, 0, 10, 10), true, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			src := image.NewRGBA(tc.rect)
			got := CreatureSagaArt(src, tc.borderless).Bounds()
			if tc.unchanged {
				if got != tc.rect {
					t.Fatalf("bounds %v, want unchanged %v", got, tc.rect)
				}
				return
			}
			h := float64(tc.rect.Dy())
			top := tc.rect.Min.Y
			if !tc.borderless {
				top += int(h * creatureSagaTopTrim)
			}
			want := image.Rect(tc.rect.Min.X, top, tc.rect.Max.X, tc.rect.Min.Y+int(h*creatureSagaBottomStart))
			if got != want || got.Empty() {
				t.Fatalf("bounds %v, want %v", got, want)
			}
		})
	}
}

// Trimmed real crops must keep the full width and the art must not be empty.
func TestCreatureSagaArtRealCropsKeepsWidth(t *testing.T) {
	for _, tc := range sagaCrops {
		src := loadCrop(t, tc.file)
		got := CreatureSagaArt(src, tc.borderless)
		if got.Bounds().Dx() != src.Bounds().Dx() || got.Bounds().Dy() < src.Bounds().Dy()*7/10 {
			t.Errorf("%s: trimmed bounds %v from %v", tc.file, got.Bounds(), src.Bounds())
		}
	}
}

func writeRawCache(t *testing.T, c *Client, k Identifier, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(c.cardPath(k)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.cardPath(k), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCardCacheEntryVariants(t *testing.T) {
	k := Identifier{"7ed", "253"}
	card := Card{ID: "x", Name: "Cached", Layout: "normal", Set: "7ed", CollectorNumber: "253"}
	entry := func(v int, c *Card) []byte {
		data, err := json.Marshal(struct {
			Version int   `json:"cc_cache_version"`
			Card    *Card `json:"card"`
		}{v, c})
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	old, _ := json.Marshal(card)
	tests := []struct {
		name      string
		data      []byte
		wantCache bool
	}{
		{"current version", entry(cacheEntryVersion, &card), true},
		{"old unversioned", old, false},
		{"corrupt", []byte(`{"cc_cache_version": 2, "card": {`), false},
		{"empty file", nil, false},
		{"version 2 entry is outdated", entry(2, &card), false},
		{"version 2 with null card", entry(2, nil), false},
		{"future version 3", entry(cacheEntryVersion+1, &card), false}, // unknown format: refetch, never trusted
		{"version 0 explicit", entry(0, &card), false},
		{"wrong printing in entry", func() []byte { o := card; o.Set = "9ed"; return entry(cacheEntryVersion, &o) }(), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			api := newFakeAPI(t, loadFixture(t))
			c := newTestClient(t, api.srv.URL)
			writeRawCache(t, c, k, tc.data)
			found, _, err := lookup3(c, context.Background(), []Identifier{k})
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantCache {
				if found[k].Name != "Cached" || len(api.requests()) != 0 {
					t.Fatalf("name %q reqs %d, want cache hit", found[k].Name, len(api.requests()))
				}
				return
			}
			if found[k].Name != "Llanowar Elves" || len(api.requests()) != 1 {
				t.Fatalf("name %q reqs %d, want refetch", found[k].Name, len(api.requests()))
			}
		})
	}
}

// With a working network an old-format entry is refetched and rewritten as the
// current version.
func TestOldFormatEntryRefetchedAndRewritten(t *testing.T) {
	api := newFakeAPI(t, loadFixture(t))
	c := newTestClient(t, api.srv.URL)
	k := Identifier{"7ed", "253"}
	old, _ := json.Marshal(Card{ID: "x", Name: "Old", Layout: "normal", Set: "7ed", CollectorNumber: "253"})
	writeRawCache(t, c, k, old)
	found, _, err := lookup3(c, context.Background(), []Identifier{k})
	if err != nil {
		t.Fatal(err)
	}
	if found[k].Name != "Llanowar Elves" || len(api.requests()) != 1 {
		t.Fatalf("name %q reqs %d, want one refetch", found[k].Name, len(api.requests()))
	}
	data, err := os.ReadFile(c.cardPath(k))
	if err != nil {
		t.Fatal(err)
	}
	var written struct {
		Version int  `json:"cc_cache_version"`
		Card    Card `json:"card"`
	}
	if err := json.Unmarshal(data, &written); err != nil {
		t.Fatal(err)
	}
	if written.Version != cacheEntryVersion || written.Card.Name != "Llanowar Elves" {
		t.Errorf("written entry version %d name %q, want version %d and the fetched card", written.Version, written.Card.Name, cacheEntryVersion)
	}
}

// With the network failing, only an old-format entry is served as stale (it lacks
// border_color, which is accepted); every other unusable entry is a failure.
func TestCacheEntryVariantsNetworkFailure(t *testing.T) {
	k := Identifier{"7ed", "253"}
	card := Card{ID: "x", Name: "Old", Layout: "normal", Set: "7ed", CollectorNumber: "253"}
	old, _ := json.Marshal(card)
	versioned := func(v int, c *Card) []byte {
		data, err := json.Marshal(struct {
			Version int   `json:"cc_cache_version"`
			Card    *Card `json:"card"`
		}{v, c})
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	tests := []struct {
		name      string
		data      []byte
		wantStale bool
	}{
		{"old unversioned", old, true},
		{"corrupt", []byte(`{not json`), false},
		{"empty file", nil, false},
		{"version 2 null card", versioned(2, nil), false},
		{"future version", versioned(cacheEntryVersion+1, &card), false},
		{"wrong printing", func() []byte { o := card; o.Set = "9ed"; d, _ := json.Marshal(o); return d }(), false},
	}
	for _, status := range []int{http.StatusInternalServerError, http.StatusTooManyRequests} {
		for _, tc := range tests {
			t.Run(http.StatusText(status)+"/"+tc.name, func(t *testing.T) {
				api := newFakeAPI(t, loadFixture(t))
				api.override = func(_ int, w http.ResponseWriter, _ *http.Request) bool {
					http.Error(w, "boom", status)
					return true
				}
				c := newTestClient(t, api.srv.URL)
				writeRawCache(t, c, k, tc.data)
				found, _, _ := lookup3(c, context.Background(), []Identifier{k})
				got, ok := found[k]
				if ok != tc.wantStale || (ok && got.Name != "Old") {
					t.Errorf("served=%v name %q, want served=%v", ok, got.Name, tc.wantStale)
				}
			})
		}
	}
}

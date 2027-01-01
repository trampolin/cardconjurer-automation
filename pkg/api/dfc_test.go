package api

import (
	"encoding/json"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const dfcDeck = "count,name,set,number\n1,Llanowar Elves,7ed,1\n2,Delver of Secrets,isd,dfc\n1,Missing,7ed,2\n"

func TestDoubleFacedCardBackFieldsAndEndpoints(t *testing.T) {
	e := newEnv(t, envOpts{missing: map[string]bool{"2": true}})
	v := e.startJob(text("project", "deck"), text("decklistText", dfcDeck))
	e.waitDone(v.ID)
	done := e.job(v.ID)
	if done.Summary["rendered"] != 2 || done.Summary["failed"] != 1 {
		t.Fatalf("summary = %v", done.Summary)
	}

	// Single-faced and failed cards: back fields are null.
	for _, i := range []int{0, 2} {
		c := done.Cards[i]
		if c.BackName != nil || c.BackImageURL != nil || c.BackThumbURL != nil {
			t.Errorf("card %d: back fields must be null: %+v", i, c)
		}
	}
	dfc := done.Cards[1]
	if dfc.BackName == nil || *dfc.BackName != "Insectile Aberration" ||
		dfc.BackImageURL == nil || *dfc.BackImageURL != "/api/jobs/"+v.ID+"/cards/1/back/image" ||
		dfc.BackThumbURL == nil || *dfc.BackThumbURL != "/api/jobs/"+v.ID+"/cards/1/back/thumbnail" {
		t.Fatalf("double-faced card = %+v", dfc)
	}

	// The wire format has the keys, with null for single-faced cards (never omitted).
	resp := e.get("/api/jobs/" + v.ID)
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var generic struct {
		Cards []map[string]json.RawMessage `json:"cards"`
	}
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"backName", "backImageUrl", "backThumbnailUrl"} {
		if string(generic.Cards[0][k]) != "null" {
			t.Errorf("single-faced %s = %s, want null", k, generic.Cards[0][k])
		}
	}

	// Both files exist under the expected names.
	for _, name := range []string{"deck_delver_of_secrets_isd_dfc.png", "deck_insectile_aberration_isd_dfc.png"} {
		if _, err := os.Stat(filepath.Join(e.dir, "deck", "cards", name)); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}

	resp = e.get(*dfc.BackImageURL)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" {
		t.Errorf("back image: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if _, err := png.Decode(resp.Body); err != nil {
		t.Errorf("decode back image: %v", err)
	}
	resp.Body.Close()
	resp = e.get(*dfc.BackThumbURL)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" {
		t.Errorf("back thumbnail: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if th, err := jpeg.Decode(resp.Body); err != nil || th.Bounds().Dx() != 375 {
		t.Errorf("decode back thumbnail: %v", err)
	}
	resp.Body.Close()

	// The XML carries the back.
	resp = e.get(*done.XML.URL)
	xml, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(xml), "<backs>") || !strings.Contains(string(xml), "<query>Insectile Aberration</query>") {
		t.Errorf("XML lacks the back:\n%s", xml)
	}

	// No back: 404 for single-faced, failed and unknown cards, with the front still served.
	for _, p := range []string{"0", "2", "3", "-1", "abc"} {
		e.wantError(e.get("/api/jobs/"+v.ID+"/cards/"+p+"/back/image"), 404, "not_found")
		e.wantError(e.get("/api/jobs/"+v.ID+"/cards/"+p+"/back/thumbnail"), 404, "not_found")
	}
	e.wantError(e.get("/api/jobs/nope/cards/1/back/image"), 404, "not_found")
	if resp := e.get(*dfc.ImageURL); resp.StatusCode != http.StatusOK {
		t.Errorf("front image status = %d", resp.StatusCode)
	} else {
		resp.Body.Close()
	}
}

func TestOpenProjectKeepsDoubleFacedBack(t *testing.T) {
	e := newEnv(t, envOpts{})
	first := e.startJob(text("project", "deck"), text("decklistText", "1,Llanowar Elves,7ed,1\n2,Delver of Secrets,isd,dfc\n"))
	e.waitDone(first.ID)
	rendersBefore := len(e.rf.cards)

	v := e.openOK("deck")
	e.waitDone(v.ID)
	done := e.job(v.ID)
	if done.Summary["skipped"] != 2 || len(e.rf.cards) != rendersBefore {
		t.Fatalf("summary = %v, renders %d -> %d", done.Summary, rendersBefore, len(e.rf.cards))
	}
	c := done.Cards[1]
	if c.Status != "skipped" || c.BackName == nil || *c.BackName != "Insectile Aberration" ||
		c.BackImageURL == nil || *c.BackImageURL != "/api/jobs/"+v.ID+"/cards/1/back/image" ||
		c.BackThumbURL == nil || *c.BackThumbURL != "/api/jobs/"+v.ID+"/cards/1/back/thumbnail" {
		t.Fatalf("dfc card = %+v", c)
	}
	if c0 := done.Cards[0]; c0.BackName != nil || c0.BackImageURL != nil {
		t.Errorf("single-faced card has back fields: %+v", c0)
	}
	resp := e.get(*c.BackImageURL)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("back image status = %d", resp.StatusCode)
	}
}

// Front and back thumbnails are cached apart (two entries, one per file).
func TestBackThumbnailCacheKeptApart(t *testing.T) {
	e := newEnv(t, envOpts{})
	v := e.startJob(text("project", "deck"), text("decklistText", "1,Delver of Secrets,isd,dfc\n"))
	e.waitDone(v.ID)
	c := e.job(v.ID).Cards[0]
	for _, u := range []string{*c.ThumbnailURL, *c.BackThumbURL} {
		resp := e.get(u)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("%s: %d", u, resp.StatusCode)
		}
	}
	if len(e.api.thumbs.m) != 2 {
		t.Errorf("thumbnail cache entries = %d, want 2", len(e.api.thumbs.m))
	}
}

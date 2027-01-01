package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cardconjurer-automation/pkg/render"
)

type projectsView struct {
	Projects []struct {
		Name       string `json:"name"`
		ModifiedAt string `json:"modifiedAt"`
	} `json:"projects"`
}

func (e *env) mkProject(name, csv string, mod time.Time) {
	e.t.Helper()
	dir := filepath.Join(e.dir, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.t.Fatal(err)
	}
	p := filepath.Join(dir, name+".csv")
	if err := os.WriteFile(p, []byte(csv), 0o644); err != nil {
		e.t.Fatal(err)
	}
	if err := os.Chtimes(p, mod, mod); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) listProjects() projectsView {
	e.t.Helper()
	resp := e.get("/api/projects")
	if resp.StatusCode != http.StatusOK {
		e.t.Fatalf("GET /api/projects = %d", resp.StatusCode)
	}
	var v projectsView
	decodeJSON(e.t, resp, &v)
	return v
}

func (e *env) open(name string) *http.Response {
	e.t.Helper()
	return e.postPath("/api/projects/" + name + "/open")
}

func (e *env) openOK(name string) jobView {
	e.t.Helper()
	resp := e.open(name)
	if resp.StatusCode != http.StatusAccepted {
		var ev errView
		decodeJSON(e.t, resp, &ev)
		e.t.Fatalf("open status = %d (%+v)", resp.StatusCode, ev.Error)
	}
	if loc := resp.Header.Get("Location"); !strings.HasPrefix(loc, "/api/jobs/") {
		e.t.Errorf("Location = %q", loc)
	}
	var v jobView
	decodeJSON(e.t, resp, &v)
	return v
}

func TestListProjects(t *testing.T) {
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	t.Run("missing projects dir", func(t *testing.T) {
		e := newEnv(t, envOpts{})
		if err := os.Remove(e.dir); err != nil {
			t.Fatal(err)
		}
		v := e.listProjects()
		if v.Projects == nil || len(v.Projects) != 0 {
			t.Errorf("projects = %+v, want empty list", v.Projects)
		}
	})

	t.Run("filters and ordering", func(t *testing.T) {
		e := newEnv(t, envOpts{})
		e.mkProject("old", deck2, base)
		e.mkProject("new", deck2, base.Add(2*time.Hour))
		e.mkProject("tie_b", deck2, base.Add(time.Hour))
		e.mkProject("tie_a", deck2, base.Add(time.Hour))
		// The XML is newer than the CSV and decides the time.
		e.mkProject("withxml", deck2, base.Add(-time.Hour))
		xml := filepath.Join(e.dir, "withxml", "withxml.xml")
		if err := os.WriteFile(xml, []byte("<order/>"), 0o644); err != nil {
			t.Fatal(err)
		}
		xmlTime := base.Add(3 * time.Hour)
		if err := os.Chtimes(xml, xmlTime, xmlTime); err != nil {
			t.Fatal(err)
		}

		// Not listed.
		e.mkProject("My Deck", deck2, base)
		e.mkProject("UPPER", deck2, base)
		e.mkProject(".hidden", deck2, base)
		if err := os.MkdirAll(filepath.Join(e.dir, "nocsv"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(e.dir, "csvdir", "csvdir.csv"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(e.dir, "afile"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(e.dir, "afile.csv"), []byte(deck2), 0o644); err != nil {
			t.Fatal(err)
		}
		target := t.TempDir()
		if err := os.WriteFile(filepath.Join(target, "linked.csv"), []byte(deck2), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(e.dir, "linked")); err != nil {
			t.Skipf("symlinks not supported: %v", err)
		}

		v := e.listProjects()
		var got []string
		for _, p := range v.Projects {
			got = append(got, p.Name)
		}
		want := []string{"withxml", "new", "tie_a", "tie_b", "old"}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("projects = %v, want %v", got, want)
		}
		if v.Projects[0].ModifiedAt != xmlTime.Format(time.RFC3339) {
			t.Errorf("modifiedAt = %q, want %q", v.Projects[0].ModifiedAt, xmlTime.Format(time.RFC3339))
		}
	})

	t.Run("wrong method", func(t *testing.T) {
		e := newEnv(t, envOpts{})
		e.wantError(e.postPath("/api/projects"), http.StatusMethodNotAllowed, codeInvalidRequest)
		e.wantError(e.get("/api/projects/deck/open"), http.StatusMethodNotAllowed, codeInvalidRequest)
	})
}

func TestCreateJobWritesSettings(t *testing.T) {
	cases := []struct {
		name  string
		parts []part
		want  string
	}{
		{
			name: "defaults",
			want: "{\n  \"darkTextOnWhite\": false,\n  \"modernTap\": false,\n  \"artistLine\": false,\n  \"bottomText\": \"" +
				render.DefaultBottomLine + "\",\n  \"workers\": 3\n}\n",
		},
		{
			name:  "custom",
			parts: []part{text("darkTextOnWhite", "true"), text("modernTap", "true"), text("artistLine", "true"), text("bottomText", "Mine"), text("workers", "2")},
			want:  "{\n  \"darkTextOnWhite\": true,\n  \"modernTap\": true,\n  \"artistLine\": true,\n  \"bottomText\": \"Mine\",\n  \"workers\": 2\n}\n",
		},
		{
			name:  "no bottom line",
			parts: []part{text("bottomText", "  ")},
			want:  "{\n  \"darkTextOnWhite\": false,\n  \"modernTap\": false,\n  \"artistLine\": false,\n  \"bottomText\": null,\n  \"workers\": 3\n}\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, envOpts{})
			parts := append([]part{text("project", "deck"), text("decklistText", deck2)}, tc.parts...)
			v := e.startJob(parts...)
			e.waitDone(v.ID)
			if got := e.readFile(filepath.Join(e.dir, "deck", "settings.json")); got != tc.want {
				t.Errorf("settings.json = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOpenProjectArtistLine(t *testing.T) {
	cases := []struct {
		name     string
		settings string
		want     bool
		wantOpts int
	}{
		{"missing key", `{"workers": 2}`, false, 1},
		{"true", `{"artistLine": true}`, true, 0},
		{"false", `{"artistLine": false}`, false, 1},
		{"wrong type", `{"artistLine": "yes"}`, false, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, envOpts{})
			e.mkProject("deck", deck2, time.Now())
			if err := os.WriteFile(filepath.Join(e.dir, "deck", "settings.json"), []byte(tc.settings), 0o644); err != nil {
				t.Fatal(err)
			}
			v := e.openOK("deck")
			e.waitDone(v.ID)
			var raw struct {
				Options struct {
					ArtistLine bool `json:"artistLine"`
				} `json:"options"`
			}
			decodeJSON(t, e.get("/api/jobs/"+v.ID), &raw)
			if raw.Options.ArtistLine != tc.want {
				t.Errorf("artistLine = %v, want %v", raw.Options.ArtistLine, tc.want)
			}
			for i, n := range e.rf.optCounts {
				if n != tc.wantOpts {
					t.Errorf("render %d got %d options, want %d", i, n, tc.wantOpts)
				}
			}
		})
	}
}

func TestOpenProject(t *testing.T) {
	t.Run("skips existing cards and reuses options", func(t *testing.T) {
		e := newEnv(t, envOpts{})
		first := e.startJob(text("project", "deck"), text("decklistText", deck2), text("darkTextOnWhite", "true"),
			text("modernTap", "true"), text("bottomText", "Mine"), text("workers", "2"),
			file("cardback", "b.png", pngBytes(t)))
		e.waitDone(first.ID)
		// One card is missing on disk.
		if err := os.Remove(filepath.Join(e.dir, "deck", "cards", "deck_card_b_7ed_2.png")); err != nil {
			entries, _ := os.ReadDir(filepath.Join(e.dir, "deck", "cards"))
			t.Fatalf("remove png: %v (have %v)", err, entries)
		}
		csvBefore := e.readFile(filepath.Join(e.dir, "deck", "deck.csv"))
		setBefore := e.readFile(filepath.Join(e.dir, "deck", "settings.json"))
		rendersBefore := len(e.rf.cards)

		v := e.openOK("deck")
		e.waitDone(v.ID)
		var got struct {
			jobView
			Options struct {
				SkipExisting    bool    `json:"skipExisting"`
				DarkTextOnWhite bool    `json:"darkTextOnWhite"`
				ModernTap       bool    `json:"modernTap"`
				BottomText      *string `json:"bottomText"`
				CardsFilter     string  `json:"cardsFilter"`
				Workers         int     `json:"workers"`
				Cardback        *string `json:"cardback"`
			} `json:"options"`
			DecklistFormat string `json:"decklistFormat"`
		}
		decodeJSON(t, e.get("/api/jobs/"+v.ID), &got)
		o := got.Options
		if !o.SkipExisting || !o.DarkTextOnWhite || !o.ModernTap || o.CardsFilter != "" || o.Workers != 2 ||
			o.BottomText == nil || *o.BottomText != "Mine" || o.Cardback == nil || *o.Cardback != "cardback.png" {
			t.Errorf("options = %+v", o)
		}
		if got.DecklistFormat != "csv" || got.Project != "deck" || got.Total != 2 {
			t.Errorf("format %q project %q total %d", got.DecklistFormat, got.Project, got.Total)
		}
		if got.Summary["skipped"] != 1 || got.Summary["rendered"] != 1 {
			t.Errorf("summary = %v, want 1 skipped 1 rendered", got.Summary)
		}
		if len(e.rf.cards) != rendersBefore+1 {
			t.Errorf("renders = %d, want %d", len(e.rf.cards), rendersBefore+1)
		}
		if !got.XML.Written {
			t.Errorf("xml = %+v, want written", got.XML)
		}
		if s := e.readFile(filepath.Join(e.dir, "deck", "deck.csv")); s != csvBefore {
			t.Errorf("csv changed: %q", s)
		}
		if s := e.readFile(filepath.Join(e.dir, "deck", "settings.json")); s != setBefore {
			t.Errorf("settings.json changed: %q", s)
		}
	})

	settingsCases := []struct {
		name     string
		settings *string // nil: no file
		workers  int
		bottom   *string
	}{
		{name: "missing file", workers: 3, bottom: strp(render.DefaultBottomLine)},
		{name: "malformed", settings: strp("{nope"), workers: 3, bottom: strp(render.DefaultBottomLine)},
		{name: "not an object", settings: strp("[1]"), workers: 3, bottom: strp(render.DefaultBottomLine)},
		{name: "partial", settings: strp(`{"darkTextOnWhite": true}`), workers: 3, bottom: strp(render.DefaultBottomLine)},
		{name: "workers too high", settings: strp(`{"workers": 65}`), workers: 3, bottom: strp(render.DefaultBottomLine)},
		{name: "workers zero", settings: strp(`{"workers": 0, "bottomText": "X"}`), workers: 3, bottom: strp("X")},
		{name: "no bottom line", settings: strp(`{"bottomText": null, "workers": 5}`), workers: 5, bottom: nil},
	}
	for _, tc := range settingsCases {
		t.Run("settings "+tc.name, func(t *testing.T) {
			e := newEnv(t, envOpts{})
			e.mkProject("deck", deck2, time.Now())
			if tc.settings != nil {
				if err := os.WriteFile(filepath.Join(e.dir, "deck", "settings.json"), []byte(*tc.settings), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			v := e.openOK("deck")
			e.waitDone(v.ID)
			v = e.job(v.ID)
			if v.Options.Workers != tc.workers {
				t.Errorf("workers = %d, want %d", v.Options.Workers, tc.workers)
			}
			if (v.Options.BottomText == nil) != (tc.bottom == nil) || (tc.bottom != nil && *v.Options.BottomText != *tc.bottom) {
				t.Errorf("bottomText = %v, want %v", v.Options.BottomText, tc.bottom)
			}
			if v.Summary["rendered"] != 2 {
				t.Errorf("summary = %v", v.Summary)
			}
		})
	}

	t.Run("partial settings keep the given key", func(t *testing.T) {
		e := newEnv(t, envOpts{})
		e.mkProject("deck", deck2, time.Now())
		if err := os.WriteFile(filepath.Join(e.dir, "deck", "settings.json"), []byte(`{"darkTextOnWhite": true}`), 0o644); err != nil {
			t.Fatal(err)
		}
		v := e.openOK("deck")
		e.waitDone(v.ID)
		var raw struct {
			Options struct {
				DarkTextOnWhite bool `json:"darkTextOnWhite"`
				ModernTap       bool `json:"modernTap"`
			} `json:"options"`
		}
		decodeJSON(t, e.get("/api/jobs/"+v.ID), &raw)
		if !raw.Options.DarkTextOnWhite || raw.Options.ModernTap {
			t.Errorf("options = %+v", raw.Options)
		}
		for i, n := range e.rf.optCounts {
			if n != 2 {
				t.Errorf("render %d got %d options, want 2 (dark text, no artist line)", i, n)
			}
		}
	})

	t.Run("cardback jpg", func(t *testing.T) {
		e := newEnv(t, envOpts{})
		e.mkProject("deck", deck2, time.Now())
		if err := os.WriteFile(filepath.Join(e.dir, "deck", "cardback.jpg"), jpgBytes(t), 0o644); err != nil {
			t.Fatal(err)
		}
		v := e.openOK("deck")
		e.waitDone(v.ID)
		if got := e.job(v.ID).Options.Cardback; got == nil || *got != "cardback.jpg" {
			t.Errorf("cardback = %v", got)
		}
	})

	t.Run("no cardback writes nothing but folders", func(t *testing.T) {
		e := newEnv(t, envOpts{})
		e.mkProject("deck", deck2, time.Now())
		v := e.openOK("deck")
		e.waitDone(v.ID)
		if got := e.job(v.ID).Options.Cardback; got != nil {
			t.Errorf("cardback = %q, want null", *got)
		}
		e.mustExist(filepath.Join(e.dir, "deck", "settings.json"), false)
		e.mustExist(filepath.Join(e.dir, "deck", "cardback.png"), false)
	})
}

func TestOpenProjectErrors(t *testing.T) {
	t.Run("not found", func(t *testing.T) {
		e := newEnv(t, envOpts{})
		e.mkProject("My Deck", deck2, time.Now())
		if err := os.MkdirAll(filepath.Join(e.dir, "nocsv"), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"unknown", "..", "My%20Deck", "nocsv", "UPPER", "%2e%2e"} {
			e.wantError(e.open(name), http.StatusNotFound, codeNotFound)
		}
	})

	t.Run("invalid decklist", func(t *testing.T) {
		cases := map[string]string{
			"bad csv":     "count,name,set,number\nx,Card A,7ed,1\n",
			"field count": "1,Island,lea\n",
			"name list":   "4 Forest\nSol Ring\n",
			"header only": "count,name,set,number\n",
			"empty":       "",
		}
		for name, content := range cases {
			t.Run(name, func(t *testing.T) {
				e := newEnv(t, envOpts{})
				e.mkProject("deck", content, time.Now())
				e.wantError(e.open("deck"), http.StatusBadRequest, codeInvalidDecklist)
				if len(e.api.jobs) != 0 {
					t.Error("a job was started")
				}
			})
		}
	})

	t.Run("too large", func(t *testing.T) {
		e := newEnv(t, envOpts{})
		e.mkProject("deck", deck2+strings.Repeat("#", maxDecklistBytes), time.Now())
		e.wantError(e.open("deck"), http.StatusRequestEntityTooLarge, codePayloadTooLarge)
	})

	t.Run("job running", func(t *testing.T) {
		e := newEnv(t, envOpts{gated: true})
		e.mkProject("other", deck2, time.Now())
		v := e.startJob(text("project", "deck"), text("decklistText", deck2))
		<-e.rf.started
		ev := e.wantError(e.open("other"), http.StatusConflict, codeJobRunning)
		if ev.Error.JobID == nil || *ev.Error.JobID != v.ID {
			t.Errorf("jobId = %v, want %s", ev.Error.JobID, v.ID)
		}
		// Busy is checked before the project exists.
		e.wantError(e.open("unknown"), http.StatusConflict, codeJobRunning)
		e.rf.release()
		e.waitDone(v.ID)
	})

	t.Run("edit in progress", func(t *testing.T) {
		e := newEnv(t, envOpts{})
		e.mkProject("deck", deck2, time.Now())
		e.api.mu.Lock()
		e.api.editing = true
		e.api.mu.Unlock()
		e.wantError(e.open("deck"), http.StatusConflict, codeBusy)
	})

	t.Run("shutting down", func(t *testing.T) {
		e := newEnv(t, envOpts{})
		e.mkProject("deck", deck2, time.Now())
		e.api.mu.Lock()
		e.api.closing = true
		e.api.mu.Unlock()
		e.wantError(e.open("deck"), http.StatusInternalServerError, codeInternal)
	})
}

func TestOpenProjectEdgeCases(t *testing.T) {
	settingsCases := []struct {
		name     string
		settings string
		workers  int
		bottom   *string
	}{
		{"workers string", `{"workers": "8"}`, 3, strp(render.DefaultBottomLine)},
		{"workers float", `{"workers": 2.5}`, 3, strp(render.DefaultBottomLine)},
		{"workers negative", `{"workers": -1}`, 3, strp(render.DefaultBottomLine)},
		{"workers max", `{"workers": 64}`, 64, strp(render.DefaultBottomLine)},
		{"empty bottom text", `{"bottomText": ""}`, 3, nil},
		{"blank bottom text", `{"bottomText": "   "}`, 3, nil},
		{"bottom text wrong type", `{"bottomText": 5}`, 3, strp(render.DefaultBottomLine)},
		{"bool wrong type", `{"modernTap": "yes"}`, 3, strp(render.DefaultBottomLine)},
		{"json null", `null`, 3, strp(render.DefaultBottomLine)},
	}
	for _, tc := range settingsCases {
		t.Run("settings "+tc.name, func(t *testing.T) {
			e := newEnv(t, envOpts{})
			e.mkProject("deck", deck2, time.Now())
			if err := os.WriteFile(filepath.Join(e.dir, "deck", "settings.json"), []byte(tc.settings), 0o644); err != nil {
				t.Fatal(err)
			}
			v := e.openOK("deck")
			e.waitDone(v.ID)
			v = e.job(v.ID)
			if v.Options.Workers != tc.workers {
				t.Errorf("workers = %d, want %d", v.Options.Workers, tc.workers)
			}
			if (v.Options.BottomText == nil) != (tc.bottom == nil) || (tc.bottom != nil && *v.Options.BottomText != *tc.bottom) {
				t.Errorf("bottomText = %v, want %v", v.Options.BottomText, tc.bottom)
			}
		})
	}

	t.Run("open twice outdates the first", func(t *testing.T) {
		e := newEnv(t, envOpts{})
		e.mkProject("deck", deck2, time.Now())
		first := e.openOK("deck")
		e.waitDone(first.ID)
		second := e.openOK("deck")
		e.waitDone(second.ID)
		if first.ID == second.ID {
			t.Fatal("same job id")
		}
		if s := e.job(second.ID).Summary; s["skipped"] != 2 {
			t.Errorf("second summary = %v, want 2 skipped", s)
		}
	})

	t.Run("csv symlink is openable", func(t *testing.T) {
		e := newEnv(t, envOpts{})
		dir := filepath.Join(e.dir, "deck")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(t.TempDir(), "real.csv")
		if err := os.WriteFile(target, []byte(deck2), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, "deck.csv")); err != nil {
			t.Skipf("symlinks not supported: %v", err)
		}
		v := e.openOK("deck")
		e.waitDone(v.ID)
	})

	t.Run("names that are not listable", func(t *testing.T) {
		e := newEnv(t, envOpts{})
		e.mkProject("deck_", deck2, time.Now())
		for _, name := range []string{"a%2Fb", "..%2F..", "deck%2F..%2Fdeck", "Deck", "%20", "deck%00"} {
			e.wantError(e.open(name), http.StatusNotFound, codeNotFound)
		}
	})

	t.Run("project fallback name", func(t *testing.T) {
		e := newEnv(t, envOpts{})
		e.mkProject("project", deck2, time.Now())
		v := e.openOK("project")
		e.waitDone(v.ID)
	})
}

func TestOpenReadsUnderLock(t *testing.T) {
	t.Run("csv changed before the lock is read fresh", func(t *testing.T) {
		e := newEnv(t, envOpts{})
		e.mkProject("deck", deck2, time.Now())
		e.api.beforeOpenLock = func() {
			// Like a card edit or POST /api/jobs finishing just before open locks.
			p := filepath.Join(e.dir, "deck", "deck.csv")
			if err := os.WriteFile(p, []byte("count,name,set,number\n1,Card C,7ed,3\n"), 0o644); err != nil {
				t.Error(err)
			}
		}
		v := e.openOK("deck")
		e.waitDone(v.ID)
		if got := e.job(v.ID); got.Total != 1 || got.Cards[0].Name != "Card C" {
			t.Errorf("job = total %d cards %+v, want the new CSV", got.Total, got.Cards)
		}
	})

	t.Run("edit starting before the lock wins", func(t *testing.T) {
		e := newEnv(t, envOpts{})
		e.mkProject("deck", deck2, time.Now())
		e.api.beforeOpenLock = func() {
			e.api.mu.Lock()
			e.api.editing = true
			e.api.mu.Unlock()
		}
		e.wantError(e.open("deck"), http.StatusConflict, codeBusy)
	})
}

func TestCardEditOnOpenedJob(t *testing.T) {
	e, first := setupEdit(t, nil, deckEdit)
	v := e.openOK("deck")
	e.waitDone(v.ID)

	// The first job is outdated, the opened one is the newest.
	resp := e.putJSON("/api/jobs/"+first.ID+"/cards/0/printing", `{"set":"m10","collectorNumber":"146"}`)
	e.wantError(resp, http.StatusConflict, codeJobOutdated)

	resp = e.putJSON("/api/jobs/"+v.ID+"/cards/0/printing", `{"set":"m10","collectorNumber":"146"}`)
	if resp.StatusCode != http.StatusOK {
		var ev errView
		decodeJSON(t, resp, &ev)
		t.Fatalf("switch printing = %d (%+v)", resp.StatusCode, ev.Error)
	}
	var ev editView
	decodeJSON(t, resp, &ev)
	if ev.Cards[0].Set != "m10" || ev.Cards[0].Status != "rendered" {
		t.Errorf("card = %+v", ev.Cards[0])
	}
	e.mustExist(e.cardPNG("card_a_m10_146"), true)
}

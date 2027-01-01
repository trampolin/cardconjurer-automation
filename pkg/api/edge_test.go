package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEdgeInvalidOptions(t *testing.T) {
	tests := []struct {
		name  string
		extra []part
		code  string
	}{
		{"workers zero", []part{text("workers", "0")}, codeInvalidOption},
		{"workers 65", []part{text("workers", "65")}, codeInvalidOption},
		{"workers abc", []part{text("workers", "abc")}, codeInvalidOption},
		{"workers negative", []part{text("workers", "-1")}, codeInvalidOption},
		{"workers float", []part{text("workers", "1.5")}, codeInvalidOption},
		{"bool yes", []part{text("modernTap", "yes")}, codeInvalidOption},
		{"artistLine yes", []part{text("artistLine", "yes")}, codeInvalidOption},
		{"bool TRUE", []part{text("skipExisting", "TRUE")}, codeInvalidOption},
		{"filter matches nothing", []part{text("cardsFilter", "Nope")}, codeInvalidOption},
		{"cardback text named png", []part{file("cardback", "x.png", []byte("hello world"))}, codeInvalidCardback},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, envOpts{})
			parts := append([]part{text("project", "p"), text("decklistText", deck2)}, tc.extra...)
			e.wantError(e.post(parts...), http.StatusBadRequest, tc.code)
			if _, err := os.Stat(filepath.Join(e.dir, "p")); err == nil {
				t.Error("project folder was created despite validation failure")
			}
		})
	}
}

func TestEdgeWorkersBounds(t *testing.T) {
	for _, w := range []string{"1", "64"} {
		e := newEnv(t, envOpts{})
		v := e.startJob(text("project", "p"), text("decklistText", deck2), text("workers", w))
		e.waitDone(v.ID)
		if got := e.job(v.ID).Options.Workers; got < 1 {
			t.Errorf("workers %s -> %d", w, got)
		}
	}
}

func TestEdgeProjectTraversal(t *testing.T) {
	for _, name := range []string{"../x", "a/b", "..", "../../etc"} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, envOpts{})
			resp := e.post(text("project", name), text("decklistText", deck2))
			if resp.StatusCode == http.StatusAccepted {
				var v jobView
				decodeJSON(t, resp, &v)
				e.waitDone(v.ID)
				if strings.ContainsAny(v.Project, "/.\\") {
					t.Errorf("project %q contains path characters", v.Project)
				}
				if _, err := os.Stat(filepath.Join(e.dir, v.Project, v.Project+".csv")); err != nil {
					t.Errorf("csv not inside projects dir: %v", err)
				}
				if _, err := os.Stat(filepath.Join(filepath.Dir(e.dir), "x")); err == nil {
					t.Error("wrote outside the projects dir")
				}
				return
			}
			e.wantError(resp, http.StatusBadRequest, codeInvalidProject)
		})
	}
}

func TestEdgeCardIndexes(t *testing.T) {
	e := newEnv(t, envOpts{})
	v := e.startJob(text("project", "p"), text("decklistText", deck2))
	e.waitDone(v.ID)
	for _, idx := range []string{"-1", "2", "99999999999999999999", "abc", "0x1", "1.0"} {
		for _, kind := range []string{"image", "thumbnail"} {
			resp := e.get("/api/jobs/" + v.ID + "/cards/" + idx + "/" + kind)
			e.wantError(resp, http.StatusNotFound, codeNotFound)
		}
	}
}

func TestEdgeMethodNotAllowedIsJSON(t *testing.T) {
	e := newEnv(t, envOpts{})
	req, err := http.NewRequest(http.MethodDelete, e.srv.URL+"/api/jobs", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	e.wantError(resp, http.StatusMethodNotAllowed, codeInvalidRequest)
}

func TestEdgeStopFinishedJob(t *testing.T) {
	e := newEnv(t, envOpts{})
	v := e.startJob(text("project", "p"), text("decklistText", deck2))
	e.waitDone(v.ID)
	e.wantError(e.postPath("/api/jobs/"+v.ID+"/stop"), http.StatusConflict, codeJobNotRunning)
	e.wantError(e.postPath("/api/jobs/nope/stop"), http.StatusNotFound, codeNotFound)
}

func TestEdgeSummaryAddsUp(t *testing.T) {
	e := newEnv(t, envOpts{missing: map[string]bool{"2": true}})
	v := e.startJob(text("project", "p"), text("decklistText", deck2))
	e.waitDone(v.ID)
	j := e.job(v.ID)
	sum := 0
	for _, n := range j.Summary {
		sum += n
	}
	if sum != j.Total || j.Total != len(j.Cards) {
		t.Errorf("summary %v total %d cards %d", j.Summary, j.Total, len(j.Cards))
	}
}

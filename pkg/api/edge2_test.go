package api

import (
	"net/http"
	"testing"
)

func TestEdgeEmptyWorkersAndBooleansMeanDefault(t *testing.T) {
	e := newEnv(t, envOpts{})
	v := e.startJob(text("project", "p"), text("decklistText", deck2),
		text("workers", "  "), text("skipExisting", ""), text("darkTextOnWhite", " "), text("modernTap", ""))
	e.waitDone(v.ID)
	if got := e.job(v.ID).Options.Workers; got != 3 {
		t.Errorf("workers = %d, want default 3", got)
	}
}

func TestEdgeJobRunningWinsOverBadBody(t *testing.T) {
	e := newEnv(t, envOpts{gated: true})
	v := e.startJob(text("project", "p"), text("decklistText", deck2))
	// Invalid body (no project, no decklist) must still give 409.
	ev := e.wantError(e.post(text("workers", "abc")), http.StatusConflict, codeJobRunning)
	if ev.Error.JobID == nil || *ev.Error.JobID != v.ID {
		t.Errorf("jobId = %v, want %s", ev.Error.JobID, v.ID)
	}
	e.rf.release()
	e.waitDone(v.ID)
}

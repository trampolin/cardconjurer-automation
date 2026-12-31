package api

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
)

// handleEvents streams the job as Server-Sent Events: snapshot, card..., done.
func (a *Api) handleEvents(w http.ResponseWriter, r *http.Request) {
	j := a.jobByID(chi.URLParam(r, "id"))
	if j == nil {
		writeError(w, http.StatusNotFound, codeNotFound, "job not found", nil)
		return
	}
	rc := http.NewResponseController(w)
	// A server ReadTimeout must not cut a long stream. Unsupported writers
	// return an error, which is fine to ignore.
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})
	snapshot, sub, doneEvent := j.subscribe()
	if sub != nil {
		defer j.unsubscribe(sub)
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	send := func(b []byte) bool {
		if _, err := w.Write(b); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !send(snapshot) {
		return
	}
	if sub == nil {
		send(doneEvent)
		return
	}

	ticker := time.NewTicker(a.cfg.PingInterval)
	defer ticker.Stop()
	for {
		for _, ev := range sub.drain() {
			if !send(ev.payload) || ev.final {
				return
			}
		}
		select {
		case <-sub.notify:
		case <-ticker.C:
			if !send([]byte(": ping\n\n")) {
				return
			}
		case <-r.Context().Done():
			return
		}
	}
}

package api

import (
	"net/http"
	"testing"
)

// Card edits must render with the artist line setting of the job: one render
// option (WithoutArtistLine) when off, none when on.
func TestEditsHonorArtistLine(t *testing.T) {
	cases := []struct {
		name     string
		extra    []part
		wantOpts int
	}{
		{"default off", nil, 1},
		{"explicit off", []part{text("artistLine", "false")}, 1},
		{"on", []part{text("artistLine", "true")}, 0},
		{"on with dark text", []part{text("artistLine", "true"), text("darkTextOnWhite", "true")}, 1},
		{"off with dark text", []part{text("darkTextOnWhite", "true")}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := setupEdit(t, nil, deckEdit, tc.extra...)
			before := len(e.rf.optCounts)

			resp := e.switchTo(0, "m10", "146")
			if resp.StatusCode != http.StatusOK {
				e.wantError(resp, 200, "")
				return
			}
			resp.Body.Close()
			resp = e.putArtwork("/api/jobs/job1/cards/1/artwork/0", file("artwork", "x.png", pngBytes(t)))
			if resp.StatusCode != http.StatusOK {
				e.wantError(resp, 200, "")
				return
			}
			resp.Body.Close()

			if len(e.rf.optCounts) != before+2 {
				t.Fatalf("renders = %d, want %d", len(e.rf.optCounts), before+2)
			}
			for i, n := range e.rf.optCounts {
				if n != tc.wantOpts {
					t.Errorf("render %d got %d options, want %d", i, n, tc.wantOpts)
				}
			}
		})
	}
}

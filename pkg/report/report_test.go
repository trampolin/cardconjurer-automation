package report

import (
	"errors"
	"strings"
	"testing"

	"cardconjurer-automation/pkg/decklist_parser"
)

func res(name string, st Status, err error) Result {
	return Result{Card: &decklist_parser.Card{Count: 1, Name: name, NameFront: name, Set: "lea", CollectorNumber: "1"}, Status: st, Err: err}
}

func TestExitCode(t *testing.T) {
	ok := Summarize([]Result{res("A", StatusRendered, nil), res("B", StatusSkipped, nil)})
	failed := Summarize([]Result{res("A", StatusRendered, nil), res("B", StatusFailed, errors.New("x"))})
	tests := []struct {
		name        string
		s           Summary
		interrupted bool
		xmlErr      error
		want        int
	}{
		{"all ok", ok, false, nil, 0},
		{"failed", failed, false, nil, 1},
		{"xml error", ok, false, errors.New("disk"), 1},
		{"interrupted", ok, true, nil, 130},
		{"interrupted with failures", failed, true, errors.New("disk"), 130},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExitCode(tc.s, tc.interrupted, tc.xmlErr); got != tc.want {
				t.Errorf("ExitCode = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestFormat(t *testing.T) {
	s := Summarize([]Result{
		res("A", StatusRendered, nil),
		res("B", StatusRendered, nil),
		res("C", StatusSkipped, nil),
		res("D", StatusFailed, errors.New("import card: timeout")),
		res("E", StatusNotProcessed, nil),
	})
	if s.Available() != 3 {
		t.Errorf("Available = %d, want 3", s.Available())
	}
	got := s.Format()
	for _, want := range []string{
		"2 rendered, 1 skipped (already existed), 1 failed, 1 not processed",
		"FAILED: D (LEA #1): import card: timeout",
		"NOT PROCESSED: E (LEA #1)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("summary missing %q:\n%s", want, got)
		}
	}
}

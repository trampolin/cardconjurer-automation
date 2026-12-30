package report

import (
	"errors"
	"strings"
	"testing"
)

func TestExitCodePrecedenceTable(t *testing.T) {
	ok := Summarize([]Result{res("A", StatusRendered, nil)})
	failed := Summarize([]Result{res("A", StatusFailed, errors.New("x"))})
	notDone := Summarize([]Result{res("A", StatusNotProcessed, nil)})
	empty := Summarize(nil)
	xerr := errors.New("disk")
	tests := []struct {
		name        string
		s           Summary
		interrupted bool
		xmlErr      error
		want        int
	}{
		{"empty ok", empty, false, nil, 0},
		{"not processed without interrupt", notDone, false, nil, 1},
		{"failed + xml error", failed, false, xerr, 1},
		{"not processed interrupted", notDone, true, nil, 130},
		{"empty interrupted", empty, true, nil, 130},
		{"interrupted xml error", ok, true, xerr, 130},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExitCode(tc.s, tc.interrupted, tc.xmlErr); got != tc.want {
				t.Errorf("got %d, want %d", got, tc.want)
			}
		})
	}
}

func TestFormatZeroCards(t *testing.T) {
	got := Summarize(nil).Format()
	want := "Summary: 0 rendered, 0 skipped (already existed), 0 failed, 0 not processed"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFormatErrorEdgeCases(t *testing.T) {
	s := Summarize([]Result{
		res("A", StatusFailed, nil),
		res("B", StatusFailed, errors.New("a\r\n\n b\n")),
		res("C", StatusNotProcessed, errors.New("context canceled")),
		res("D", StatusNotProcessed, nil),
	})
	got := s.Format()
	for _, want := range []string{
		"FAILED: A (LEA #1): unknown error",
		"FAILED: B (LEA #1): a; b\n",
		"NOT PROCESSED: C (LEA #1) (aborted: context canceled)",
		"NOT PROCESSED: D (LEA #1)",
	} {
		if !strings.Contains(got+"\n", want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "<nil>") || strings.Contains(got, "D (LEA #1) (") {
		t.Errorf("unexpected output:\n%s", got)
	}
}

func TestFormatMultilineErrorAndNilCard(t *testing.T) {
	s := Summarize([]Result{
		res("Fire // Ice", StatusFailed, errors.New("line one\nline two")),
		{Status: StatusNotProcessed},
	})
	got := s.Format() // must not panic on nil Card
	if !strings.Contains(got, "FAILED: Fire // Ice") || !strings.Contains(got, "line one; line two") {
		t.Errorf("unexpected output:\n%s", got)
	}
	if !strings.Contains(got, "<unknown card>") {
		t.Errorf("nil card not handled:\n%s", got)
	}
}

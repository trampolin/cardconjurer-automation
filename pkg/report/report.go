// Package report defines the per-card outcome of a run, the end-of-run summary
// and the process exit code. It has no dependencies on the file
// system so it can be used by every stage of the pipeline and unit tested.
package report

import (
	"fmt"
	"strings"

	"cardconjurer-automation/pkg/common"
)

// Status is the final outcome of one input card.
type Status string

const (
	// StatusRendered means the card was rendered and saved in this run.
	StatusRendered Status = "rendered"
	// StatusSkipped means the card file already existed (--skip-existing).
	StatusSkipped Status = "skipped"
	// StatusFailed means processing was attempted and failed.
	StatusFailed Status = "failed"
	// StatusNotProcessed means the card was never started or was aborted by
	// an interruption.
	StatusNotProcessed Status = "not_processed"
)

// Result is the outcome of one card. Exactly one Result is produced per input card.
type Result struct {
	Card   common.CardInfo
	Status Status
	Err    error
	// HasBack is true when the card is physically double-faced and its back
	// image exists (rendered now or found with --skip-existing). Only meaningful
	// for available results.
	HasBack bool
	// BackName is the back face name from Scryfall when HasBack is set. It is
	// the single source of the back file name (common.CardFileNameBackFace) for
	// pkg/mpc and pkg/api; empty means "use the decklist's back name".
	BackName string
}

// Available reports whether the card file exists and belongs in the XML order.
func (r Result) Available() bool {
	return r.Status == StatusRendered || r.Status == StatusSkipped
}

// Summary aggregates results.
type Summary struct {
	Rendered     int
	Skipped      int
	Failed       []Result
	NotProcessed []Result
}

// Summarize counts results by status.
func Summarize(results []Result) Summary {
	var s Summary
	for _, r := range results {
		switch r.Status {
		case StatusRendered:
			s.Rendered++
		case StatusSkipped:
			s.Skipped++
		case StatusNotProcessed:
			s.NotProcessed = append(s.NotProcessed, r)
		default:
			s.Failed = append(s.Failed, r)
		}
	}
	return s
}

// Available is the number of cards that belong in the XML order.
func (s Summary) Available() int { return s.Rendered + s.Skipped }

func name(r Result) string {
	if r.Card == nil {
		return "<unknown card>"
	}
	return r.Card.GetFullName()
}

// oneLine renders an error on a single line; nil becomes "unknown error".
func oneLine(err error) string {
	if err == nil {
		return "unknown error"
	}
	parts := strings.FieldsFunc(err.Error(), func(r rune) bool { return r == '\n' || r == '\r' })
	var kept []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			kept = append(kept, p)
		}
	}
	if len(kept) == 0 {
		return "unknown error"
	}
	return strings.Join(kept, "; ")
}

// Format renders the human readable summary (no trailing newline).
func (s Summary) Format() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Summary: %d rendered, %d skipped (already existed), %d failed, %d not processed",
		s.Rendered, s.Skipped, len(s.Failed), len(s.NotProcessed))
	for _, r := range s.Failed {
		fmt.Fprintf(&b, "\n  FAILED: %s: %s", name(r), oneLine(r.Err))
	}
	for _, r := range s.NotProcessed {
		fmt.Fprintf(&b, "\n  NOT PROCESSED: %s", name(r))
		if r.Err != nil {
			fmt.Fprintf(&b, " (aborted: %s)", oneLine(r.Err))
		}
	}
	return b.String()
}

// Exit codes of the CLI.
const (
	ExitOK          = 0
	ExitFailure     = 1
	ExitInterrupted = 130
)

// ExitCode decides the process exit code. An interruption takes precedence;
// otherwise any failed card, not-processed card or XML write error gives 1.
func ExitCode(s Summary, interrupted bool, xmlErr error) int {
	switch {
	case interrupted:
		return ExitInterrupted
	case len(s.Failed) > 0 || len(s.NotProcessed) > 0 || xmlErr != nil:
		return ExitFailure
	default:
		return ExitOK
	}
}

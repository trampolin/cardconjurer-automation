package cardconjurer

import (
	"context"
	"errors"
	"testing"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/report"
)

func okFactory(*harness, int) func(context.Context, common.CardInfo) (report.Status, error) {
	return okFn
}

func assertNoNilCards(t *testing.T, rs []Result) {
	t.Helper()
	for i, r := range rs {
		if r.Card == nil {
			t.Errorf("result %d has nil Card: %+v", i, r)
		}
	}
}

func TestRunStopBeforeRun(t *testing.T) {
	cards := makeCards(4)
	h := newHarness(t, 2, cards, okFactory, nil)
	h.cc.Stop()
	h.cc.Stop()
	got := h.runAndCollect(t, context.Background(), nil)
	if len(got) != 4 || countStatus(got, report.StatusNotProcessed) != 4 {
		t.Fatalf("got %+v", got)
	}
	assertNoNilCards(t, got)
	if h.closed != 2 {
		t.Errorf("closed = %d, want 2", h.closed)
	}
}

func TestRunCancelBeforeRun(t *testing.T) {
	cards := makeCards(4)
	h := newHarness(t, 2, cards, okFactory, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got := h.runAndCollect(t, ctx, nil)
	if len(got) != 4 || countStatus(got, report.StatusNotProcessed) != 4 {
		t.Fatalf("got %+v", got)
	}
	assertNoNilCards(t, got)
}

func TestRunStopAndCancelTogether(t *testing.T) {
	cards := makeCards(5)
	h := newHarness(t, 2, cards, okFactory, nil)
	ctx, cancel := context.WithCancel(context.Background())
	h.cc.Stop()
	cancel()
	got := h.runAndCollect(t, ctx, func() { h.cc.Stop() })
	if len(got) != 5 || countStatus(got, report.StatusNotProcessed) != 5 {
		t.Fatalf("got %+v", got)
	}
}

func TestRunStopAfterRunReturnedIsSafe(t *testing.T) {
	h := newHarness(t, 1, makeCards(1), okFactory, nil)
	h.runAndCollect(t, context.Background(), nil)
	h.cc.Stop() // must not panic
}

func TestRunWorkerCounts(t *testing.T) {
	tests := []struct {
		name        string
		workers     int
		cards       int
		wantClosers int32
	}{
		{"more workers than cards", 8, 2, 8},
		{"zero workers falls back to one", 0, 3, 1},
		{"negative workers falls back to one", -4, 3, 1},
		{"one worker", 1, 5, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, tc.workers, makeCards(tc.cards), okFactory, nil)
			got := h.runAndCollect(t, context.Background(), nil)
			if len(got) != tc.cards || countStatus(got, report.StatusRendered) != tc.cards {
				t.Fatalf("got %+v", got)
			}
			assertNoNilCards(t, got)
			if h.closed != tc.wantClosers {
				t.Errorf("closed = %d, want %d", h.closed, tc.wantClosers)
			}
		})
	}
}

func TestRunDuplicateCardPointer(t *testing.T) {
	c := makeCards(1)[0]
	cards := []common.CardInfo{c, c, c}
	h := newHarness(t, 2, cards, okFactory, nil)
	got := h.runAndCollect(t, context.Background(), nil)
	if len(got) != 3 || countStatus(got, report.StatusRendered) != 3 {
		t.Fatalf("got %+v", got)
	}
	assertNoNilCards(t, got)
}

func TestRunStartFailureWhenAlreadyInterrupted(t *testing.T) {
	startErr := errors.New("no chrome")
	h := newHarness(t, 2, makeCards(3), nil, startErr)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got := h.runAndCollect(t, ctx, nil)
	if len(got) != 3 || countStatus(got, report.StatusNotProcessed) != 3 {
		t.Fatalf("interrupted run must report not_processed, got %+v", got)
	}
}

func TestRunProcessorErrorKeepsOtherCards(t *testing.T) {
	cards := makeCards(6)
	boom := errors.New("boom")
	h := newHarness(t, 1, cards, func(*harness, int) func(context.Context, common.CardInfo) (report.Status, error) {
		return func(ctx context.Context, c common.CardInfo) (report.Status, error) {
			if c.GetCollectorNumber() == "2" {
				return "", boom
			}
			return report.StatusRendered, nil
		}
	}, nil)
	got := h.runAndCollect(t, context.Background(), nil)
	if len(got) != 6 || countStatus(got, report.StatusFailed) != 1 || countStatus(got, report.StatusRendered) != 5 {
		t.Fatalf("got %+v", got)
	}
}

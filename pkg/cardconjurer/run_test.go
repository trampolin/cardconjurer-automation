package cardconjurer

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/report"
)

const testTimeout = 5 * time.Second

func makeCards(n int) []common.CardInfo {
	var cards []common.CardInfo
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("Card%d", i)
		cards = append(cards, &decklist_parser.Card{Count: 1, Name: name, NameFront: name, Set: "lea", CollectorNumber: fmt.Sprint(i)})
	}
	return cards
}

// fakeProc runs fn for each card; closed counts Close calls.
type fakeProc struct {
	fn     func(ctx context.Context, card common.CardInfo) (report.Status, error)
	back   func(card common.CardInfo) bool // reports HasBack; nil means false
	closed *int32
	mu     *sync.Mutex
}

func (p *fakeProc) Process(ctx context.Context, card common.CardInfo) (Outcome, error) {
	st, err := p.fn(ctx, card)
	return Outcome{Status: st, HasBack: p.back != nil && p.back(card)}, err
}

func (p *fakeProc) Close() {
	p.mu.Lock()
	*p.closed++
	p.mu.Unlock()
}

type harness struct {
	cc     *CardConjurer
	closed int32
	mu     sync.Mutex
}

func newHarness(t *testing.T, workers int, cards []common.CardInfo,
	factory func(h *harness, id int) func(ctx context.Context, card common.CardInfo) (report.Status, error), startErr error) *harness {
	t.Helper()
	cc, err := New(&Config{Workers: workers}, zap.NewNop().Sugar(), cards)
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{cc: cc}
	cc.newProcessor = func(ctx context.Context, id int) (cardProcessor, error) {
		if startErr != nil {
			return nil, startErr
		}
		return &fakeProc{fn: factory(h, id), closed: &h.closed, mu: &h.mu}, nil
	}
	return h
}

// runAndCollect runs cc.Run and returns all results; fails on deadlock or if
// the channel is not closed afterwards.
func (h *harness) runAndCollect(t *testing.T, ctx context.Context, during func()) []Result {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		h.cc.Run(ctx)
	}()
	if during != nil {
		during()
	}
	select {
	case <-done:
	case <-time.After(testTimeout):
		t.Fatal("Run did not return (deadlock)")
	}
	var got []Result
	for {
		select {
		case r, ok := <-h.cc.GetOutputChan():
			if !ok {
				return got
			}
			got = append(got, r)
		case <-time.After(testTimeout):
			t.Fatal("output channel not closed")
		}
	}
}

func byName(rs []Result) map[string]Result {
	m := map[string]Result{}
	for _, r := range rs {
		m[r.Card.GetFullName()] = r
	}
	return m
}

func countStatus(rs []Result, st report.Status) int {
	n := 0
	for _, r := range rs {
		if r.Status == st {
			n++
		}
	}
	return n
}

func okFn(ctx context.Context, card common.CardInfo) (report.Status, error) {
	return report.StatusRendered, nil
}

func TestRunAllSucceed(t *testing.T) {
	cards := makeCards(7)
	h := newHarness(t, 3, cards, func(*harness, int) func(context.Context, common.CardInfo) (report.Status, error) { return okFn }, nil)
	got := h.runAndCollect(t, context.Background(), nil)
	if len(got) != 7 || countStatus(got, report.StatusRendered) != 7 {
		t.Fatalf("got %+v", got)
	}
	if h.closed != 3 {
		t.Errorf("closed processors = %d, want 3", h.closed)
	}
}

func TestRunMixedOutcomes(t *testing.T) {
	cards := makeCards(3)
	boom := errors.New("boom")
	h := newHarness(t, 2, cards, func(*harness, int) func(context.Context, common.CardInfo) (report.Status, error) {
		return func(ctx context.Context, card common.CardInfo) (report.Status, error) {
			switch card.GetCollectorNumber() {
			case "1":
				return "", boom
			case "2":
				return report.StatusSkipped, nil
			}
			return report.StatusRendered, nil
		}
	}, nil)
	got := byName(h.runAndCollect(t, context.Background(), nil))
	if len(got) != 3 {
		t.Fatalf("got %d results", len(got))
	}
	if r := got[cards[0].GetFullName()]; r.Status != report.StatusRendered {
		t.Errorf("card0: %+v", r)
	}
	if r := got[cards[1].GetFullName()]; r.Status != report.StatusFailed || !errors.Is(r.Err, boom) {
		t.Errorf("card1: %+v", r)
	}
	if r := got[cards[2].GetFullName()]; r.Status != report.StatusSkipped {
		t.Errorf("card2: %+v", r)
	}
}

func TestRunAllWorkersFailToStart(t *testing.T) {
	cards := makeCards(5)
	startErr := errors.New("no chrome")
	h := newHarness(t, 2, cards, nil, startErr)
	got := h.runAndCollect(t, context.Background(), nil)
	if len(got) != 5 || countStatus(got, report.StatusFailed) != 5 {
		t.Fatalf("got %+v", got)
	}
	for _, r := range got {
		if !errors.Is(r.Err, startErr) {
			t.Errorf("err = %v, want wrapping %v", r.Err, startErr)
		}
	}
}

func TestRunSomeWorkersFailToStart(t *testing.T) {
	cards := makeCards(4)
	cc, _ := New(&Config{Workers: 2}, zap.NewNop().Sugar(), cards)
	var mu sync.Mutex
	var n int32
	cc.newProcessor = func(ctx context.Context, id int) (cardProcessor, error) {
		if id == 0 {
			return nil, errors.New("fail")
		}
		return &fakeProc{fn: okFn, closed: &n, mu: &mu}, nil
	}
	h := &harness{cc: cc}
	got := h.runAndCollect(t, context.Background(), nil)
	if len(got) != 4 || countStatus(got, report.StatusRendered) != 4 {
		t.Fatalf("got %+v", got)
	}
}

func TestRunGracefulStop(t *testing.T) {
	cards := makeCards(6)
	started := make(chan string, 6)
	release := make(chan struct{})
	h := newHarness(t, 2, cards, func(*harness, int) func(context.Context, common.CardInfo) (report.Status, error) {
		return func(ctx context.Context, card common.CardInfo) (report.Status, error) {
			started <- card.GetFullName()
			<-release // ignores ctx: in-flight work finishes on its own
			return report.StatusRendered, nil
		}
	}, nil)

	got := h.runAndCollect(t, context.Background(), func() {
		for i := 0; i < 2; i++ {
			select {
			case <-started:
			case <-time.After(testTimeout):
				t.Fatal("workers did not start cards")
			}
		}
		h.cc.Stop()
		h.cc.Stop() // idempotent
		close(release)
	})
	if len(got) != 6 {
		t.Fatalf("got %d results", len(got))
	}
	if n := countStatus(got, report.StatusRendered); n != 2 {
		t.Errorf("rendered = %d, want 2 (in-flight finished)", n)
	}
	if n := countStatus(got, report.StatusNotProcessed); n != 4 {
		t.Errorf("not processed = %d, want 4", n)
	}
	if len(started) != 0 {
		t.Errorf("a new card was started after stop")
	}
	if h.closed != 2 {
		t.Errorf("closed processors = %d, want 2", h.closed)
	}
}

func TestRunHardCancel(t *testing.T) {
	cards := makeCards(5)
	started := make(chan struct{}, 5)
	h := newHarness(t, 2, cards, func(*harness, int) func(context.Context, common.CardInfo) (report.Status, error) {
		return func(ctx context.Context, card common.CardInfo) (report.Status, error) {
			started <- struct{}{}
			<-ctx.Done()
			return "", ctx.Err()
		}
	}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	got := h.runAndCollect(t, ctx, func() {
		for i := 0; i < 2; i++ {
			select {
			case <-started:
			case <-time.After(testTimeout):
				t.Fatal("workers did not start cards")
			}
		}
		cancel()
	})
	if len(got) != 5 || countStatus(got, report.StatusNotProcessed) != 5 {
		t.Fatalf("got %+v", got)
	}
	if h.closed != 2 {
		t.Errorf("closed processors = %d, want 2", h.closed)
	}
}

// HasBack reported by the processor reaches the Result.
func TestRunPropagatesHasBack(t *testing.T) {
	cards := makeCards(2)
	cc, _ := New(&Config{Workers: 1}, zap.NewNop().Sugar(), cards)
	var mu sync.Mutex
	var n int32
	cc.newProcessor = func(ctx context.Context, id int) (cardProcessor, error) {
		return &fakeProc{fn: okFn, closed: &n, mu: &mu,
			back: func(c common.CardInfo) bool { return c.GetCollectorNumber() == "1" }}, nil
	}
	got := byName((&harness{cc: cc}).runAndCollect(t, context.Background(), nil))
	if got[cards[0].GetFullName()].HasBack || !got[cards[1].GetFullName()].HasBack {
		t.Errorf("HasBack not propagated: %+v", got)
	}
}

func TestRunNoCards(t *testing.T) {
	h := newHarness(t, 2, nil, func(*harness, int) func(context.Context, common.CardInfo) (report.Status, error) { return okFn }, nil)
	if got := h.runAndCollect(t, context.Background(), nil); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
}

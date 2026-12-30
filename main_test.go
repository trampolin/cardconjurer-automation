package main

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"
)

func TestResolveCardback(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "back.png")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got, err := resolveCardback(""); err != nil || got != "" {
		t.Errorf("empty: got %q, %v", got, err)
	}
	if got, err := resolveCardback(file); err != nil || got != file {
		t.Errorf("absolute file: got %q, %v", got, err)
	}
	t.Run("relative becomes absolute", func(t *testing.T) {
		t.Chdir(dir)
		got, err := resolveCardback("back.png")
		if err != nil || !filepath.IsAbs(got) {
			t.Fatalf("got %q, %v", got, err)
		}
		want, _ := filepath.EvalSymlinks(file)
		if g, _ := filepath.EvalSymlinks(got); g != want {
			t.Errorf("got %q, want %q", got, file)
		}
	})
	if _, err := resolveCardback(filepath.Join(dir, "missing.png")); err == nil {
		t.Error("missing file must fail")
	}
	if _, err := resolveCardback(dir); err == nil {
		t.Error("directory must fail")
	}
}

type sigHarness struct {
	sigCh                    chan os.Signal
	done                     chan struct{}
	exited                   chan struct{}
	stops, cancels, releases atomic.Int32
	interrupted              atomic.Bool
}

func startWatch(t *testing.T) *sigHarness {
	t.Helper()
	h := &sigHarness{
		sigCh:  make(chan os.Signal, 2),
		done:   make(chan struct{}),
		exited: make(chan struct{}),
	}
	go func() {
		defer close(h.exited)
		watchSignals(h.sigCh, h.done, zap.NewNop().Sugar(),
			func() { h.stops.Add(1) },
			func() { h.cancels.Add(1) },
			func() { h.releases.Add(1) },
			&h.interrupted)
	}()
	return h
}

func (h *sigHarness) waitExit(t *testing.T) {
	t.Helper()
	select {
	case <-h.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("watchSignals did not return")
	}
}

func TestWatchSignalsNoSignal(t *testing.T) {
	h := startWatch(t)
	close(h.done)
	h.waitExit(t)
	if h.stops.Load() != 0 || h.cancels.Load() != 0 || h.interrupted.Load() {
		t.Errorf("unexpected effects: stops=%d cancels=%d", h.stops.Load(), h.cancels.Load())
	}
}

func TestWatchSignalsOneSignal(t *testing.T) {
	h := startWatch(t)
	h.sigCh <- os.Interrupt
	for h.stops.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	close(h.done) // run finished
	h.waitExit(t)
	if h.stops.Load() != 1 || h.cancels.Load() != 0 || h.releases.Load() != 0 || !h.interrupted.Load() {
		t.Errorf("stops=%d cancels=%d releases=%d interrupted=%v",
			h.stops.Load(), h.cancels.Load(), h.releases.Load(), h.interrupted.Load())
	}
}

func TestWatchSignalsTwoSignals(t *testing.T) {
	h := startWatch(t)
	h.sigCh <- os.Interrupt
	h.sigCh <- os.Interrupt
	h.waitExit(t) // returns by itself after the second signal
	if h.stops.Load() != 1 || h.cancels.Load() != 1 || h.releases.Load() != 1 || !h.interrupted.Load() {
		t.Errorf("stops=%d cancels=%d releases=%d interrupted=%v",
			h.stops.Load(), h.cancels.Load(), h.releases.Load(), h.interrupted.Load())
	}
}

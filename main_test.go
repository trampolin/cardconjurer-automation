package main

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/render"
	"cardconjurer-automation/pkg/scryfall"
)

func TestParseServeFlags(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		want    serveOptions
		wantErr bool
	}{
		{"defaults", nil, serveOptions{addr: "127.0.0.1:8080", projectsDir: "projects", frontendDir: "frontend/dist/frontend/browser"}, false},
		{"all flags", []string{"--addr", ":9000", "--projects-dir", "/p", "--frontend-dir", "/f", "--scryfall-cache", "/c"},
			serveOptions{addr: ":9000", projectsDir: "/p", frontendDir: "/f", scryfallCache: "/c"}, false},
		{"unknown flag", []string{"--nope"}, serveOptions{}, true},
		{"stray argument", []string{"deck.csv"}, serveOptions{}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseServeFlags(tc.args)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestUserAgentFor(t *testing.T) {
	tests := []struct {
		name string
		info *debug.BuildInfo
		ok   bool
		want string
	}{
		{"no build info", nil, false, scryfall.DefaultUserAgent},
		{"nil info", nil, true, scryfall.DefaultUserAgent},
		{"devel", &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, true, scryfall.DefaultUserAgent},
		{"empty version", &debug.BuildInfo{}, true, scryfall.DefaultUserAgent},
		{"tagged", &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}}, true, "cardconjurer-automation/v1.2.3"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := userAgentFor(tc.info, tc.ok); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestBottomLineSettings(t *testing.T) {
	tests := []struct {
		name     string
		value    string
		set      bool
		wantText string
		wantNone bool
	}{
		{"default value, not set", render.DefaultBottomLine, false, render.DefaultBottomLine, false},
		{"custom", "My proxy", true, "My proxy", false},
		{"explicit empty", "", true, "", true},
		{"empty but not set", "", false, "", false},
		{"whitespace only", "  \t", true, "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			text, none := bottomLineSettings(tc.value, tc.set)
			if text != tc.wantText || none != tc.wantNone {
				t.Errorf("got (%q, %v), want (%q, %v)", text, none, tc.wantText, tc.wantNone)
			}
		})
	}
}

func TestValidateWorkers(t *testing.T) {
	tests := []struct {
		n       int
		wantErr bool
	}{{-1, true}, {0, true}, {1, false}, {8, false}}
	for _, tc := range tests {
		if err := validateWorkers(tc.n); (err != nil) != tc.wantErr {
			t.Errorf("validateWorkers(%d) error = %v, wantErr %v", tc.n, err, tc.wantErr)
		}
	}
}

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

func (h *sigHarness) waitFor(t *testing.T, cond func() bool, timeout time.Duration, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %s waiting for %s", timeout, msg)
		}
		time.Sleep(time.Millisecond)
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
	h.waitFor(t, func() bool { return h.stops.Load() != 0 }, 5*time.Second, "stop callback")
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

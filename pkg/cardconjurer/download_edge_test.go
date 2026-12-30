package cardconjurer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/browser"
)

func TestDownloadTrackerSequences(t *testing.T) {
	begin := func(g string) *browser.EventDownloadWillBegin { return &browser.EventDownloadWillBegin{GUID: g} }

	t.Run("progress before begin then begin and complete", func(t *testing.T) {
		tr := newDownloadTracker()
		tr.Handle(progress("g1", browser.DownloadProgressStateCompleted)) // ignored
		tr.Handle(begin("g1"))
		tr.Handle(progress("g1", browser.DownloadProgressStateCompleted))
		g, err := tr.Wait(context.Background(), time.Second)
		if err != nil || g != "g1" {
			t.Fatalf("g=%q err=%v", g, err)
		}
	})
	t.Run("other guid ignored then own completes", func(t *testing.T) {
		tr := newDownloadTracker()
		tr.Handle(begin("g1"))
		tr.Handle(progress("zzz", browser.DownloadProgressStateCanceled))
		tr.Handle(progress("g1", browser.DownloadProgressStateCompleted))
		if g, err := tr.Wait(context.Background(), time.Second); err != nil || g != "g1" {
			t.Fatalf("g=%q err=%v", g, err)
		}
	})
	t.Run("second willBegin does not replace guid", func(t *testing.T) {
		tr := newDownloadTracker()
		tr.Handle(begin("g1"))
		tr.Handle(begin("g2"))
		tr.Handle(progress("g1", browser.DownloadProgressStateCompleted))
		if g, err := tr.Wait(context.Background(), time.Second); err != nil || g != "g1" {
			t.Fatalf("g=%q err=%v", g, err)
		}
	})
	t.Run("duplicate completed does not block or panic", func(t *testing.T) {
		tr := newDownloadTracker()
		tr.Handle(begin("g1"))
		for i := 0; i < 3; i++ {
			tr.Handle(progress("g1", browser.DownloadProgressStateCompleted))
		}
		if g, err := tr.Wait(context.Background(), time.Second); err != nil || g != "g1" {
			t.Fatalf("g=%q err=%v", g, err)
		}
	})
	t.Run("canceled then completed keeps first result", func(t *testing.T) {
		tr := newDownloadTracker()
		tr.Handle(begin("g1"))
		tr.Handle(progress("g1", browser.DownloadProgressStateCanceled))
		tr.Handle(progress("g1", browser.DownloadProgressStateCompleted))
		if _, err := tr.Wait(context.Background(), time.Second); err == nil || !strings.Contains(err.Error(), "canceled") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("in progress only times out", func(t *testing.T) {
		tr := newDownloadTracker()
		tr.Handle(begin("g1"))
		tr.Handle(progress("g1", browser.DownloadProgressStateInProgress))
		if _, err := tr.Wait(context.Background(), 20*time.Millisecond); err == nil || !strings.Contains(err.Error(), "timeout") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("unrelated event types ignored", func(t *testing.T) {
		tr := newDownloadTracker()
		tr.Handle("string")
		tr.Handle(nil)
		if _, err := tr.Wait(context.Background(), 10*time.Millisecond); err == nil {
			t.Fatal("expected timeout")
		}
	})
	t.Run("ctx cancel while waiting", func(t *testing.T) {
		tr := newDownloadTracker()
		ctx, cancel := context.WithCancel(context.Background())
		go func() { time.Sleep(10 * time.Millisecond); cancel() }()
		if _, err := tr.Wait(ctx, 5*time.Second); err == nil || !strings.Contains(err.Error(), "context canceled") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestMoveFileAtomic(t *testing.T) {
	write := func(t *testing.T, p, s string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("creates nested missing target dir", func(t *testing.T) {
		src := filepath.Join(t.TempDir(), "g")
		write(t, src, "new")
		dst := filepath.Join(t.TempDir(), "a", "b", "c.png")
		if err := moveFileAtomic(src, dst); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(dst); string(b) != "new" {
			t.Errorf("dst = %q", b)
		}
	})
	t.Run("overwrites existing target on re-render", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(t.TempDir(), "g")
		dst := filepath.Join(dir, "c.png")
		write(t, dst, "old")
		write(t, src, "new")
		if err := moveFileAtomic(src, dst); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(dst); string(b) != "new" {
			t.Errorf("dst = %q", b)
		}
	})
	t.Run("copy fallback overwrites existing target", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(t.TempDir(), "g")
		dst := filepath.Join(dir, "c.png")
		write(t, dst, "old")
		write(t, src, "new")
		if err := copyThenRename(src, dst); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(dst); string(b) != "new" {
			t.Errorf("dst = %q", b)
		}
		if e, _ := os.ReadDir(dir); len(e) != 1 {
			t.Errorf("leftovers: %v", e)
		}
	})
	t.Run("missing source leaves no partial files", func(t *testing.T) {
		dir := t.TempDir()
		if err := moveFileAtomic(filepath.Join(t.TempDir(), "nope"), filepath.Join(dir, "c.png")); err == nil {
			t.Fatal("expected error")
		}
		if e, _ := os.ReadDir(dir); len(e) != 0 {
			t.Errorf("leftovers: %v", e)
		}
	})
	t.Run("target dir is a file", func(t *testing.T) {
		src := filepath.Join(t.TempDir(), "g")
		write(t, src, "x")
		blocker := filepath.Join(t.TempDir(), "file")
		write(t, blocker, "x")
		if err := moveFileAtomic(src, filepath.Join(blocker, "c.png")); err == nil {
			t.Fatal("expected error")
		}
		if _, err := os.Stat(src); err != nil {
			t.Errorf("source must survive failure: %v", err)
		}
	})
	t.Run("target is a directory: copy fails, no partial left", func(t *testing.T) {
		dir := t.TempDir()
		dst := filepath.Join(dir, "c.png")
		if err := os.Mkdir(dst, 0o755); err != nil {
			t.Fatal(err)
		}
		src := filepath.Join(t.TempDir(), "g")
		write(t, src, "x")
		if err := copyThenRename(src, dst); err == nil {
			t.Fatal("expected error")
		}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".partial-") {
				t.Errorf("partial left: %s", e.Name())
			}
		}
	})
}

func TestSessionCloseIdempotentAndNilSafe(t *testing.T) {
	ws, err := newWorkspace(7)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(filepath.Base(ws.root), "cardconjurer-worker7-") {
		t.Errorf("root = %s", ws.root)
	}
	s := &browserSession{ws: ws}
	if err := s.close(); err != nil {
		t.Fatal(err)
	}
	if err := s.close(); err != nil {
		t.Fatalf("second close: %v", err)
	}
	if _, err := os.Stat(ws.root); !os.IsNotExist(err) {
		t.Errorf("root exists: %v", err)
	}
	var nilWS *workspace
	if err := nilWS.remove(); err != nil {
		t.Error(err)
	}
	if err := (&browserSession{}).close(); err != nil {
		t.Errorf("empty session close: %v", err)
	}
}

func TestWorkspacesAreUnique(t *testing.T) {
	a, err := newWorkspace(1)
	if err != nil {
		t.Fatal(err)
	}
	defer a.remove()
	b, err := newWorkspace(1)
	if err != nil {
		t.Fatal(err)
	}
	defer b.remove()
	if a.root == b.root {
		t.Fatal("same root for two workspaces")
	}
}

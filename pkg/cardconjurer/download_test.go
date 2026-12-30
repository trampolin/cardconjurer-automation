package cardconjurer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/browser"
	"go.uber.org/zap"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
)

func TestSessionCloseRemovesOnlyCreatedDir(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)

	// A dir in the CWD named like the old relative tempDirName must survive.
	old := "proj_1"
	if err := os.Mkdir(old, 0o755); err != nil {
		t.Fatal(err)
	}

	ws, err := newWorkspace(1)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsRune(filepath.Base(ws.root), filepath.Separator) {
		t.Fatalf("unexpected separator in %q", ws.root)
	}
	for _, d := range []string{ws.profileDir, ws.downloadDir} {
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			t.Fatalf("expected dir %s: %v", d, err)
		}
	}
	if ws.profileDir == ws.downloadDir {
		t.Fatal("profile and download dir must differ")
	}

	var order []string
	s := &browserSession{
		ws:           ws,
		closeBrowser: func() error { order = append(order, "browser"); return nil },
		cancelCtx:    func() { order = append(order, "ctx") },
		cancelAlloc: func() {
			order = append(order, "alloc")
			if _, err := os.Stat(ws.root); err != nil {
				t.Errorf("temp dir removed before allocator cancel: %v", err)
			}
		},
	}
	if err := s.close(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(order, ","); got != "browser,ctx,alloc" {
		t.Errorf("shutdown order = %s", got)
	}
	if _, err := os.Stat(ws.root); !os.IsNotExist(err) {
		t.Errorf("temp dir still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cwd, old)); err != nil {
		t.Errorf("CWD dir %q was removed: %v", old, err)
	}
}

func TestSessionCloseRunsAllStepsOnError(t *testing.T) {
	ws, err := newWorkspace(2)
	if err != nil {
		t.Fatal(err)
	}
	called := map[string]bool{}
	s := &browserSession{
		ws:           ws,
		closeBrowser: func() error { return errors.New("close failed") },
		cancelCtx:    func() { called["ctx"] = true },
		cancelAlloc:  func() { called["alloc"] = true },
	}
	if err := s.close(); err == nil {
		t.Error("expected error from closeBrowser")
	}
	if !called["ctx"] || !called["alloc"] {
		t.Errorf("cancel funcs not all called: %v", called)
	}
	if _, err := os.Stat(ws.root); !os.IsNotExist(err) {
		t.Errorf("temp dir still exists: %v", err)
	}
}

// After a hard stop chromedp.Cancel returns context.Canceled; that is not an
// error, but the cleanup must still run.
func TestSessionCloseIgnoresContextCanceled(t *testing.T) {
	ws, err := newWorkspace(3)
	if err != nil {
		t.Fatal(err)
	}
	s := &browserSession{ws: ws, closeBrowser: func() error { return fmt.Errorf("cancel: %w", context.Canceled) }}
	if err := s.close(); err != nil {
		t.Errorf("close = %v, want nil", err)
	}
	if _, err := os.Stat(ws.root); !os.IsNotExist(err) {
		t.Errorf("temp dir still exists: %v", err)
	}
}

func progress(guid string, state browser.DownloadProgressState) *browser.EventDownloadProgress {
	return &browser.EventDownloadProgress{GUID: guid, State: state}
}

func TestDownloadTracker(t *testing.T) {
	begin := &browser.EventDownloadWillBegin{GUID: "g1"}
	tests := []struct {
		name     string
		events   []any
		ctx      func() (context.Context, context.CancelFunc)
		timeout  time.Duration
		wantGUID string
		wantErr  string
	}{
		{
			name:     "completed",
			events:   []any{begin, progress("g1", browser.DownloadProgressStateInProgress), progress("g1", browser.DownloadProgressStateCompleted)},
			timeout:  time.Second,
			wantGUID: "g1",
		},
		{
			name:    "canceled",
			events:  []any{begin, progress("g1", browser.DownloadProgressStateCanceled)},
			timeout: time.Second,
			wantErr: "canceled",
		},
		{
			name:    "other guid ignored then timeout",
			events:  []any{begin, progress("other", browser.DownloadProgressStateCompleted)},
			timeout: 20 * time.Millisecond,
			wantErr: "timeout",
		},
		{
			name:    "progress without begin ignored",
			events:  []any{progress("g1", browser.DownloadProgressStateCompleted)},
			timeout: 20 * time.Millisecond,
			wantErr: "timeout",
		},
		{
			name:   "context canceled",
			events: nil,
			ctx: func() (context.Context, context.CancelFunc) {
				c, f := context.WithCancel(context.Background())
				f()
				return c, f
			},
			timeout: time.Second,
			wantErr: "context canceled",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tr := newDownloadTracker()
			for _, e := range tc.events {
				tr.Handle(e)
			}
			ctx, cancel := context.WithCancel(context.Background())
			if tc.ctx != nil {
				ctx, cancel = tc.ctx()
			}
			defer cancel()
			guid, err := tr.Wait(ctx, tc.timeout)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || guid != tc.wantGUID {
				t.Fatalf("guid=%q err=%v", guid, err)
			}
		})
	}
}

func TestFinishDownloadMovesAtomically(t *testing.T) {
	dl := t.TempDir()
	out := filepath.Join(t.TempDir(), "cards") // does not exist yet
	if err := os.WriteFile(filepath.Join(dl, "guid-1"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(out, "deck_x.png")
	if err := finishDownload(dl, "guid-1", target); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != "png" {
		t.Fatalf("target: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dl, "guid-1")); !os.IsNotExist(err) {
		t.Errorf("source not removed: %v", err)
	}
	entries, _ := os.ReadDir(out)
	if len(entries) != 1 {
		t.Errorf("unexpected leftovers in output: %v", entries)
	}
}

func TestCopyThenRenameFallback(t *testing.T) {
	src := filepath.Join(t.TempDir(), "src")
	if err := os.WriteFile(src, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	dst := filepath.Join(out, "dst.png")
	if err := copyThenRename(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "data" {
		t.Errorf("dst = %q", b)
	}
	if entries, _ := os.ReadDir(out); len(entries) != 1 {
		t.Errorf("temp file left behind: %v", entries)
	}
	if err := copyThenRename(filepath.Join(out, "missing"), dst); err == nil {
		t.Error("expected error for missing source")
	}
}

func TestFinishDownloadErrors(t *testing.T) {
	if err := finishDownload(t.TempDir(), "", "x"); err == nil {
		t.Error("expected error for empty guid")
	}
	if err := finishDownload(t.TempDir(), "missing", filepath.Join(t.TempDir(), "x.png")); err == nil {
		t.Error("expected error for missing file")
	}
}

// The skip-existing check and the download target must use the same name as
// the MPC <name> (common.CardFileName).
func TestSkipExistingUsesSameNameAsTarget(t *testing.T) {
	out := t.TempDir()
	cfg := &Config{ProjectName: "deck", OutputCardsFolder: out}
	w := newWorker(1, zap.NewNop().Sugar(), cfg)
	var card common.CardInfo = &decklist_parser.Card{Count: 1, Name: "Mjölnir", NameFront: "Mjölnir", Set: "KHM", CollectorNumber: "263★"}

	want := filepath.Join(out, "deck_mjolnir_khm_263star.png")
	if got := cardTargetPath(cfg, card); got != want {
		t.Fatalf("target = %q, want %q", got, want)
	}
	if got := filepath.Base(cardTargetPath(cfg, card)); got != common.CardFileName("deck", card) {
		t.Errorf("target name %q != xml name", got)
	}
	if ok, err := w.checkIfCardAlreadyExistsInTargetFolder(card); err != nil || ok {
		t.Fatalf("before: ok=%v err=%v", ok, err)
	}
	if err := os.WriteFile(want, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, err := w.checkIfCardAlreadyExistsInTargetFolder(card); err != nil || !ok {
		t.Fatalf("after: ok=%v err=%v", ok, err)
	}
}

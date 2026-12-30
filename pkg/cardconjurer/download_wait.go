package cardconjurer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/chromedp/cdproto/browser"
)

const downloadTimeout = 30 * time.Second

// downloadTracker follows a single download through CDP events. Handle is
// called from the chromedp listener goroutine and never blocks.
type downloadTracker struct {
	mu   sync.Mutex
	guid string
	done chan error // buffered, receives exactly one result
}

func newDownloadTracker() *downloadTracker {
	return &downloadTracker{done: make(chan error, 1)}
}

// Handle accepts CDP browser events; other event types are ignored.
func (t *downloadTracker) Handle(ev any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch e := ev.(type) {
	case *browser.EventDownloadWillBegin:
		if t.guid == "" {
			t.guid = e.GUID
		}
	case *browser.EventDownloadProgress:
		if t.guid == "" || e.GUID != t.guid {
			return
		}
		switch e.State {
		case browser.DownloadProgressStateCompleted:
			t.finish(nil)
		case browser.DownloadProgressStateCanceled:
			t.finish(fmt.Errorf("download %s was canceled", e.GUID))
		}
	}
}

func (t *downloadTracker) finish(err error) {
	select {
	case t.done <- err:
	default:
	}
}

// Wait blocks until the download completes, is canceled, the timeout elapses
// or ctx is done. It returns the GUID, which AllowAndName uses as file name.
func (t *downloadTracker) Wait(ctx context.Context, timeout time.Duration) (string, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-t.done:
		if err != nil {
			return "", err
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		return t.guid, nil
	case <-timer.C:
		return "", fmt.Errorf("timeout after %s waiting for download", timeout)
	case <-ctx.Done():
		return "", fmt.Errorf("waiting for download: %w", ctx.Err())
	}
}

// moveFileAtomic moves src to dst so that dst only ever appears complete. It
// renames directly when possible. Only a cross-device rename error (EXDEV)
// falls back to copying to a temp file in dst's directory, renaming that, and
// removing src. Any other rename error is returned as is.
func moveFileAtomic(src, dst string) error {
	dstDir := filepath.Dir(dst)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return fmt.Errorf("create output folder %s: %w", dstDir, err)
	}
	err := os.Rename(src, dst)
	if err == nil {
		return nil
	}
	if !isCrossDevice(err) {
		return fmt.Errorf("rename %s to %s: %w", src, dst, err)
	}
	if err := copyThenRename(src, dst); err != nil {
		return err
	}
	if err := os.Remove(src); err != nil {
		return fmt.Errorf("remove downloaded file %s: %w", src, err)
	}
	return nil
}

// isCrossDevice reports whether err is a rename across filesystems.
func isCrossDevice(err error) bool {
	var le *os.LinkError
	return errors.As(err, &le) && errors.Is(le.Err, syscall.EXDEV)
}

// copyThenRename copies src to a temp file next to dst and renames it into
// place. A crash mid-copy can leave a ".partial-*" file in the output folder;
// it is harmless (it never has a card file name).
func copyThenRename(src, dst string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open downloaded file: %w", err)
	}
	defer in.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dst), ".partial-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(tmpName) // best effort: drop the partial copy
		}
	}()

	if _, err = io.Copy(tmp, in); err != nil {
		_ = tmp.Close() // copy error is the one to report
		return fmt.Errorf("copy to %s: %w", tmpName, err)
	}
	if err = tmp.Chmod(0o644); err != nil {
		_ = tmp.Close() // chmod error is the one to report
		return fmt.Errorf("chmod %s: %w", tmpName, err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", tmpName, err)
	}
	if err = os.Rename(tmpName, dst); err != nil {
		return fmt.Errorf("rename %s to %s: %w", tmpName, dst, err)
	}
	return nil
}

// finishDownload resolves the downloaded file (named by GUID) in downloadDir
// and moves it to targetPath.
func finishDownload(downloadDir, guid, targetPath string) error {
	if guid == "" {
		return errors.New("download finished without a GUID")
	}
	if err := moveFileAtomic(filepath.Join(downloadDir, guid), targetPath); err != nil {
		return fmt.Errorf("move card to output folder: %w", err)
	}
	return nil
}

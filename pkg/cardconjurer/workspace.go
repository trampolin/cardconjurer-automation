package cardconjurer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// workspace is the per-worker temp directory. It holds the Chrome profile and
// the download directory in separate subdirectories.
type workspace struct {
	root        string // exactly the path returned by os.MkdirTemp
	profileDir  string
	downloadDir string
}

// newWorkspace creates a temp dir under the OS temp dir. The pattern is fixed
// and contains no path separators, so the project name never influences it.
func newWorkspace(workerID int) (*workspace, error) {
	root, err := os.MkdirTemp("", fmt.Sprintf("cardconjurer-worker%d-*", workerID))
	if err != nil {
		return nil, fmt.Errorf("create worker temp dir: %w", err)
	}
	ws := &workspace{
		root:        root,
		profileDir:  filepath.Join(root, "profile"),
		downloadDir: filepath.Join(root, "downloads"),
	}
	for _, d := range []string{ws.profileDir, ws.downloadDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			_ = os.RemoveAll(root) // best effort: do not leak the dir we just created
			return nil, fmt.Errorf("create %s: %w", d, err)
		}
	}
	return ws, nil
}

// remove deletes exactly the directory created by newWorkspace.
func (ws *workspace) remove() error {
	if ws == nil || ws.root == "" {
		return nil
	}
	if err := os.RemoveAll(ws.root); err != nil {
		return fmt.Errorf("remove temp dir %s: %w", ws.root, err)
	}
	return nil
}

// browserSession owns everything one worker allocates for its Chrome instance.
type browserSession struct {
	cancelCtx   context.CancelFunc
	cancelAlloc context.CancelFunc
	ws          *workspace
	// closeBrowser gracefully closes the browser (chromedp.Cancel); may be nil.
	closeBrowser func() error
}

// close shuts down in order: browser, allocator (process exits), temp dir.
// All steps run even if an earlier one fails; errors are joined.
func (s *browserSession) close() error {
	var errs []error
	if s.closeBrowser != nil {
		if err := s.closeBrowser(); err != nil && !errors.Is(err, context.Canceled) {
			// context.Canceled is expected after a hard stop; not an error.
			errs = append(errs, fmt.Errorf("close browser: %w", err))
		}
	}
	if s.cancelCtx != nil {
		s.cancelCtx()
	}
	if s.cancelAlloc != nil {
		s.cancelAlloc()
	}
	if err := s.ws.remove(); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

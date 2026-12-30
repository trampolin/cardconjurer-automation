package cardconjurer

import (
	"context"
	"fmt"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/chromedp"
	"go.uber.org/zap"
)

func (w *worker) openBrowser(parentCtx context.Context) (context.Context, error) {
	w.logger.Info("Starting new browser session")
	ws, err := newWorkspace(w.workerID)
	if err != nil {
		return nil, err
	}
	w.logger.Infof("Worker temp directory: %s (downloads: %s)", ws.root, ws.downloadDir)

	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.DisableGPU,
		chromedp.UserDataDir(ws.profileDir),
		// DefaultExecAllocatorOptions already enables headless; this sets it explicitly.
		chromedp.Flag("headless", w.config.Headless),
	)
	if w.config.Headless {
		// Headless Chrome defaults to 800x600; use a desktop-sized viewport so
		// the page layout matches the visible window.
		opts = append(opts, chromedp.WindowSize(1920, 1080))
	}

	allocCtx, cancelAlloc := chromedp.NewExecAllocator(parentCtx, opts...)
	taskCtx, cancelCtx := chromedp.NewContext(allocCtx, chromedp.WithLogf(w.logger.Infof))
	session := &browserSession{
		cancelCtx:    cancelCtx,
		cancelAlloc:  cancelAlloc,
		ws:           ws,
		closeBrowser: func() error { return chromedp.Cancel(taskCtx) },
	}

	w.logger.Infof("Opening browser at %s and sleeping for two seconds", w.config.BaseUrl)
	if err := chromedp.Run(taskCtx,
		// Per-worker download directory; files are named by GUID.
		browser.SetDownloadBehavior(browser.SetDownloadBehaviorBehaviorAllowAndName).
			WithDownloadPath(ws.downloadDir).
			WithEventsEnabled(true),
		chromedp.Navigate(w.config.BaseUrl),
		// Wait until the document is fully loaded
		chromedp.WaitReady("body"),
		chromedp.Sleep(2*time.Second),
	); err != nil {
		if cerr := session.close(); cerr != nil {
			w.logger.Errorw("Error cleaning up failed browser session", "error", cerr)
		}
		return nil, fmt.Errorf("open browser: %w", err)
	}

	w.session = session
	return taskCtx, nil
}

func (w *worker) closeBrowser() {
	w.logger.Info("Closing browser session")
	if w.session == nil {
		return
	}
	if err := w.session.close(); err != nil {
		w.logger.Errorw("Error closing browser session", "error", err)
	} else {
		w.logger.Infof("Browser closed, temp directory deleted: %s", w.session.ws.root)
	}
	w.session = nil
}

// openTab opens a tab by its name (e.g. "import", "frame").
// It can wait for any number of selectors after the click.
func (w *worker) openTab(log *zap.SugaredLogger, ctx context.Context, tabName string, waitForSelectors ...string) error {
	selector := fmt.Sprintf(`h3.selectable.readable-background[onclick*="toggleCreatorTabs"][onclick*="%s"]`, tabName)
	log.Infof("Opening tab: %s", tabName)
	actions := []chromedp.Action{
		chromedp.Click(selector),
	}
	for _, sel := range waitForSelectors {
		if sel != "" {
			log.Infof("Waiting for element after tab switch: %s", sel)
			actions = append(actions, chromedp.WaitVisible(sel))
		}
	}
	return chromedp.Run(ctx, actions...)
}

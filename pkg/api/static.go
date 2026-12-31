package api

import (
	"net/http"
	"os"
	"path"

	"go.uber.org/zap"
)

// newSPAHandler serves the built Angular app from dir: existing files as they
// are, every other GET path as index.html (client side routing). A missing dir
// is logged and every request gets 404.
func newSPAHandler(dir string, logger *zap.SugaredLogger) http.Handler {
	if dir == "" {
		return http.NotFoundHandler()
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		logger.Warnw("Frontend directory not found: serving only /api/", "dir", dir)
		return http.NotFoundHandler()
	}
	fs := http.Dir(dir)

	serve := func(w http.ResponseWriter, r *http.Request, name string) bool {
		f, err := fs.Open(name)
		if err != nil {
			return false
		}
		defer f.Close() // read only
		info, err := f.Stat()
		if err != nil || info.IsDir() {
			return false
		}
		http.ServeContent(w, r, info.Name(), info.ModTime(), f)
		return true
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		// Clean with a leading slash: ".." can never leave dir.
		name := path.Clean("/" + r.URL.Path)
		if name != "/" && serve(w, r, name) {
			return
		}
		if !serve(w, r, "/index.html") {
			http.NotFound(w, r)
		}
	})
}

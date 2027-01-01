// Package api implements the HTTP API of the local web UI (docs/api.md): jobs
// with live progress over Server-Sent Events, rendered card images and
// thumbnails, the XML order download and the static single page app.
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"go.uber.org/zap"

	"cardconjurer-automation/pkg/pipeline"
	"cardconjurer-automation/pkg/render"
	"cardconjurer-automation/pkg/scryfall"
)

// Limits of the contract.
const (
	// MaxWorkers is the highest accepted number of workers.
	MaxWorkers = 64

	maxBodyBytes     = 25 << 20
	maxDecklistBytes = 1 << 20
	maxCardbackBytes = 20 << 20
	maxArtworkBytes  = 20 << 20
	maxFieldBytes    = 64 << 10

	defaultPingInterval = 15 * time.Second
	maxThumbnails       = 512
)

// Config holds the dependencies of the API. Everything is injected so tests run
// with temp dirs, fakes and httptest.
type Config struct {
	// ProjectsDir is the folder with one sub folder per project. Required; it
	// is made absolute.
	ProjectsDir string
	// FrontendDir is the built Angular app. If it does not exist, only /api/ is served.
	FrontendDir string
	// Scryfall is the card source shared by all jobs. Required.
	Scryfall scryfall.Source
	// Render renders one card; nil means the shared default renderer.
	Render pipeline.RenderFunc
	// DefaultWorkers is Defaults.workers; 0 means the CPU count. Capped at MaxWorkers.
	DefaultWorkers int
	// PingInterval is the SSE keep-alive interval; 0 means 15 s.
	PingInterval time.Duration
	// Now returns the current time; nil means time.Now.
	Now func() time.Time
	// NewID returns a new unique URL safe job id; nil means 8 random hex characters.
	NewID func() string
}

// Api is the HTTP API. Create it with New, serve Handler, call Shutdown on exit.
type Api struct {
	cfg    Config
	logger *zap.SugaredLogger

	baseCtx context.Context
	cancel  context.CancelFunc

	mu      sync.Mutex
	jobs    map[string]*job
	running *job // the job that is not done yet, if any
	closing bool
	editing bool            // a card edit is in progress
	latest  map[string]*job // newest job per project

	// beforeOpenLock is a test hook called by the open handler after its quick
	// checks and before it takes mu.
	beforeOpenLock func()
	// beforeStampRewrite is a test hook called by a CSV job after the stamp
	// check and before the last stop check and the CSV rewrite.
	beforeStampRewrite func(j *job)

	thumbs *thumbCache
}

// New validates cfg and creates the API.
func New(cfg Config, logger *zap.SugaredLogger) (*Api, error) {
	if cfg.ProjectsDir == "" {
		return nil, errors.New("api: projects dir is empty")
	}
	if cfg.Scryfall == nil {
		return nil, errors.New("api: scryfall source is nil")
	}
	abs, err := filepath.Abs(cfg.ProjectsDir)
	if err != nil {
		return nil, fmt.Errorf("api: resolve projects dir %q: %w", cfg.ProjectsDir, err)
	}
	cfg.ProjectsDir = abs
	if cfg.DefaultWorkers <= 0 {
		cfg.DefaultWorkers = runtime.NumCPU()
	}
	cfg.DefaultWorkers = min(cfg.DefaultWorkers, MaxWorkers)
	if cfg.PingInterval <= 0 {
		cfg.PingInterval = defaultPingInterval
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.NewID == nil {
		cfg.NewID = randomID
	}
	if logger == nil {
		logger = zap.NewNop().Sugar()
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Api{
		cfg:     cfg,
		logger:  logger,
		baseCtx: ctx,
		cancel:  cancel,
		jobs:    make(map[string]*job),
		latest:  make(map[string]*job),
		thumbs:  newThumbCache(maxThumbnails, max(2, runtime.NumCPU())),
	}, nil
}

func randomID() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand does not fail on supported platforms; fall back to the clock.
		return fmt.Sprintf("%08x", time.Now().UnixNano()&0xffffffff)
	}
	return hex.EncodeToString(b)
}

// Shutdown rejects new jobs, cancels the running job (hard stop) and waits for
// it to finish or for ctx to end.
func (a *Api) Shutdown(ctx context.Context) error {
	a.mu.Lock()
	a.closing = true
	j := a.running
	a.mu.Unlock()
	a.cancel()
	if j == nil {
		return nil
	}
	select {
	case <-j.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("waiting for the running job: %w", ctx.Err())
	}
}

// Handler returns the HTTP handler: /api/ routes plus the static app.
func (a *Api) Handler() http.Handler {
	spa := newSPAHandler(a.cfg.FrontendDir, a.logger)

	r := chi.NewRouter()
	r.Get("/api/defaults", a.handleDefaults)
	r.Post("/api/jobs", a.handleCreateJob)
	r.Get("/api/projects", a.handleListProjects)
	r.Post("/api/projects/{name}/open", a.handleOpenProject)
	r.Get("/api/jobs/{id}", a.handleGetJob)
	r.Get("/api/jobs/{id}/events", a.handleEvents)
	r.Post("/api/jobs/{id}/stop", a.handleStop)
	r.Get("/api/jobs/{id}/cards/{index}/image", a.handleCardImage)
	r.Get("/api/jobs/{id}/cards/{index}/thumbnail", a.handleCardThumbnail)
	r.Get("/api/jobs/{id}/cards/{index}/back/image", a.handleCardBackImage)
	r.Get("/api/jobs/{id}/cards/{index}/back/thumbnail", a.handleCardBackThumbnail)
	r.Get("/api/jobs/{id}/order.xml", a.handleOrderXML)
	r.Get("/api/jobs/{id}/cards/{index}/artwork", a.handleGetArtwork)
	r.Put("/api/jobs/{id}/cards/{index}/artwork/{face}", a.handlePutArtwork)
	r.Delete("/api/jobs/{id}/cards/{index}/artwork/{face}", a.handleDeleteArtwork)
	r.Get("/api/jobs/{id}/cards/{index}/printings", a.handleGetPrintings)
	r.Put("/api/jobs/{id}/cards/{index}/printing", a.handlePutPrinting)
	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		if isAPIPath(req.URL.Path) {
			writeError(w, http.StatusNotFound, codeNotFound, "unknown API route", nil)
			return
		}
		spa.ServeHTTP(w, req)
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, req *http.Request) {
		if isAPIPath(req.URL.Path) {
			// The contract has no code for this; invalid_request is the closest.
			writeError(w, http.StatusMethodNotAllowed, codeInvalidRequest, "method not allowed", nil)
			return
		}
		http.NotFound(w, req)
	})
	return r
}

func isAPIPath(p string) bool { return p == "/api" || strings.HasPrefix(p, "/api/") }

// Error codes of the contract.
const (
	codeInvalidRequest  = "invalid_request"
	codeInvalidProject  = "invalid_project"
	codeInvalidDecklist = "invalid_decklist"
	codeInvalidOption   = "invalid_option"
	codeInvalidCardback = "invalid_cardback"
	codeInvalidArtwork  = "invalid_artwork"
	codeInvalidPrinting = "invalid_printing"
	codePayloadTooLarge = "payload_too_large"
	codeNotFound        = "not_found"
	codeJobRunning      = "job_running"
	codeJobNotRunning   = "job_not_running"
	codeBusy            = "busy"
	codeJobOutdated     = "job_outdated"
	codeRenderFailed    = "render_failed"
	codeScryfallDown    = "scryfall_unavailable"
	codeInternal        = "internal"
)

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string  `json:"code"`
	Message string  `json:"message"`
	JobID   *string `json:"jobId"`
}

// apiError is an error with its HTTP representation.
type apiError struct {
	status  int
	code    string
	message string
	jobID   *string
}

func (e *apiError) Error() string { return e.code + ": " + e.message }

func newError(status int, code, format string, args ...any) *apiError {
	return &apiError{status: status, code: code, message: fmt.Sprintf(format, args...)}
}

func writeError(w http.ResponseWriter, status int, code, message string, jobID *string) {
	writeJSON(w, status, errorBody{Error: errorDetail{Code: code, Message: message, JobID: jobID}})
}

func writeAPIError(w http.ResponseWriter, e *apiError) {
	writeError(w, e.status, e.code, e.message, e.jobID)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	// The client may be gone; there is nobody left to tell.
	_, _ = w.Write(data)
}

type defaultsBody struct {
	Workers    int    `json:"workers"`
	MaxWorkers int    `json:"maxWorkers"`
	BottomText string `json:"bottomText"`
}

func (a *Api) handleDefaults(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, defaultsBody{
		Workers:    a.cfg.DefaultWorkers,
		MaxWorkers: MaxWorkers,
		BottomText: render.DefaultBottomLine,
	})
}

func (a *Api) jobByID(id string) *job {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.jobs[id]
}

func (a *Api) handleGetJob(w http.ResponseWriter, r *http.Request) {
	j := a.jobByID(chi.URLParam(r, "id"))
	if j == nil {
		writeError(w, http.StatusNotFound, codeNotFound, "job not found", nil)
		return
	}
	writeJSON(w, http.StatusOK, j.view())
}

func (a *Api) handleStop(w http.ResponseWriter, r *http.Request) {
	j := a.jobByID(chi.URLParam(r, "id"))
	if j == nil {
		writeError(w, http.StatusNotFound, codeNotFound, "job not found", nil)
		return
	}
	v, ok := j.requestStop()
	if !ok {
		writeError(w, http.StatusConflict, codeJobNotRunning, "job is already done", nil)
		return
	}
	a.logger.Infow("Stop requested", "job", j.id)
	writeJSON(w, http.StatusAccepted, v)
}

// fileExists reports whether path is a regular file.
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

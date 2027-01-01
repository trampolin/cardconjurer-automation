package scryfall

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"
	"golang.org/x/time/rate"
)

const (
	// DefaultBaseURL is the Scryfall API root.
	DefaultBaseURL = "https://api.scryfall.com"
	// DefaultUserAgent is sent with every request; Scryfall requires an explicit one.
	// The CLI should set Config.UserAgent to "cardconjurer-automation/<build version>".
	DefaultUserAgent = "cardconjurer-automation/0.1"
	// DefaultCardTTL is how long cached card JSON stays fresh.
	DefaultCardTTL = 7 * 24 * time.Hour
	// DefaultImageConcurrency bounds parallel image downloads.
	DefaultImageConcurrency = 4
	// DefaultRateLimitPause is the minimum client-wide pause after an HTTP 429.
	DefaultRateLimitPause = 30 * time.Second
	// DefaultMaxBlockWait is the longest client-wide 429 block a request waits out. If
	// Scryfall asks for more (Retry-After), requests fail immediately with ErrRateLimited
	// instead of sleeping; no request is sent before the block ends either way.
	DefaultMaxBlockWait = 5 * time.Minute
	// CollectionInterval is the spacing for /cards/search, named, random and collection.
	CollectionInterval = 500 * time.Millisecond
	// GeneralInterval is the spacing for all other API endpoints.
	GeneralInterval = 100 * time.Millisecond
	// MaxCollectionChunk is the maximum identifiers per /cards/collection request.
	MaxCollectionChunk = 75

	maxRetries   = 2
	maxJSONBytes = 64 << 20
)

// Config configures a Client. Zero values select the defaults.
type Config struct {
	BaseURL    string       // default DefaultBaseURL
	HTTPClient *http.Client // default: client with a 60 s timeout
	// UserAgent defaults to DefaultUserAgent; the CLI should set it to
	// "cardconjurer-automation/<build version>".
	UserAgent string
	CacheDir  string // default DefaultCacheDir()
	CardTTL   time.Duration
	// ImageConcurrency bounds parallel image downloads (default DefaultImageConcurrency).
	ImageConcurrency int
}

// DefaultCacheDir returns os.UserCacheDir()/cardconjurer-automation/scryfall.
func DefaultCacheDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("find user cache dir: %w", err)
	}
	return filepath.Join(base, "cardconjurer-automation", "scryfall"), nil
}

// ErrRateLimited is wrapped (together with an *APIError with status 429) by requests that
// fail immediately because the client-wide 429 block is longer than DefaultMaxBlockWait.
var ErrRateLimited = errors.New("scryfall: rate limited")

// APIError is a Scryfall error object returned with a non-2xx status.
type APIError struct {
	Status  int
	Code    string
	Details string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("scryfall: HTTP %d (%s): %s", e.Status, e.Code, e.Details)
}

// Client talks to Scryfall. It is safe for concurrent use.
type Client struct {
	baseURL   string
	http      *http.Client
	userAgent string
	cacheDir  string
	cardTTL   time.Duration
	logger    *zap.SugaredLogger

	collLim *rate.Limiter // collection class
	apiLim  *rate.Limiter // all other API endpoints

	mu           sync.Mutex
	blockedUntil time.Time

	imgSem   chan struct{}
	imgHTTP  *http.Client // c.http with redirect targets re-validated
	imgLocks keyLocks     // per cache path, entries released when unused

	// Test hooks.
	now           func() time.Time // card cache clock
	pause         time.Duration    // minimum pause after 429
	maxBlockWait  time.Duration    // longest 429 block a request sleeps through
	backoff       func(attempt int) time.Duration
	allowAnyImage bool   // allow non-scryfall.io and http image URLs
	testImageHost string // if set, http URLs on exactly this host:port are allowed
}

// New creates a Client.
func New(cfg Config, logger *zap.SugaredLogger) (*Client, error) {
	if logger == nil {
		logger = zap.NewNop().Sugar()
	}
	base := cfg.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("invalid scryfall base URL %q", base)
	}
	c := &Client{
		baseURL:      strings.TrimRight(base, "/"),
		http:         cfg.HTTPClient,
		userAgent:    cfg.UserAgent,
		cacheDir:     cfg.CacheDir,
		cardTTL:      cfg.CardTTL,
		logger:       logger,
		collLim:      rate.NewLimiter(rate.Every(CollectionInterval), 1),
		apiLim:       rate.NewLimiter(rate.Every(GeneralInterval), 1),
		now:          time.Now,
		pause:        DefaultRateLimitPause,
		maxBlockWait: DefaultMaxBlockWait,
		backoff:      func(attempt int) time.Duration { return time.Second << attempt },
	}
	if c.http == nil {
		c.http = &http.Client{Timeout: 60 * time.Second}
	}
	hc := *c.http
	prev := hc.CheckRedirect
	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if _, err := c.checkImageURL(req.URL.String()); err != nil {
			return fmt.Errorf("image redirect: %w", err)
		}
		if prev != nil {
			// A caller-supplied CheckRedirect replaces the 10-redirect cap below, but the
			// host check above always runs first.
			return prev(req, via)
		}
		if len(via) >= 10 {
			return errors.New("image redirect: stopped after 10 redirects")
		}
		return nil
	}
	c.imgHTTP = &hc
	if c.userAgent == "" {
		c.userAgent = DefaultUserAgent
	}
	if c.cacheDir == "" {
		if c.cacheDir, err = DefaultCacheDir(); err != nil {
			return nil, err
		}
	}
	if c.cardTTL <= 0 {
		c.cardTTL = DefaultCardTTL
	}
	n := cfg.ImageConcurrency
	if n <= 0 {
		n = DefaultImageConcurrency
	}
	c.imgSem = make(chan struct{}, n)
	return c, nil
}

type endpointClass int

const (
	// classSearch is the 2/s class: /cards/collection, /cards/search, named, random.
	classSearch  endpointClass = iota
	classGeneral               // 10/s
)

func (c *Client) limiter(class endpointClass) *rate.Limiter {
	if class == classSearch {
		return c.collLim
	}
	return c.apiLim
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// waitUnblocked waits until the client-wide 429 block is over. If the remaining block
// exceeds maxBlockWait it fails immediately instead of sleeping (see ErrRateLimited).
func (c *Client) waitUnblocked(ctx context.Context) error {
	for {
		c.mu.Lock()
		d := time.Until(c.blockedUntil)
		c.mu.Unlock()
		if d <= 0 {
			return ctx.Err()
		}
		if d > c.maxBlockWait {
			c.logger.Warnw("scryfall is rate limiting us for longer than the maximum wait, failing request",
				"remaining", d.Round(time.Second), "maxWait", c.maxBlockWait)
			return fmt.Errorf("blocked for another %s (max wait %s): %w: %w", d.Round(time.Second), c.maxBlockWait,
				ErrRateLimited, &APIError{Status: http.StatusTooManyRequests, Code: "rate_limited", Details: "client-wide pause after HTTP 429"})
		}
		if err := sleepCtx(ctx, d); err != nil {
			return err
		}
	}
}

// setBlocked extends the client-wide block to until.
func (c *Client) setBlocked(until time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if until.After(c.blockedUntil) {
		c.blockedUntil = until
	}
}

// maxRetryAfterSeconds clamps absurd Retry-After values so the conversion to
// time.Duration cannot overflow (one year).
const maxRetryAfterSeconds = 365 * 24 * 3600

// blockDuration is max(pause, Retry-After); Retry-After is delta-seconds (clamped) or an
// HTTP-date, anything else is ignored.
func blockDuration(pause time.Duration, retryAfter string) time.Duration {
	d := pause
	retryAfter = strings.TrimSpace(retryAfter)
	var ra time.Duration
	if secs, err := strconv.ParseInt(retryAfter, 10, 64); err == nil {
		ra = time.Duration(min(secs, maxRetryAfterSeconds)) * time.Second
	} else if ne := (*strconv.NumError)(nil); errors.As(err, &ne) && ne.Err == strconv.ErrRange && !strings.HasPrefix(retryAfter, "-") {
		ra = maxRetryAfterSeconds * time.Second
	} else if t, err := http.ParseTime(retryAfter); err == nil {
		ra = min(time.Until(t), maxRetryAfterSeconds*time.Second)
	}
	if ra > d {
		d = ra
	}
	return d
}

func parseAPIError(status int, body []byte) *APIError {
	e := &APIError{Status: status}
	var parsed struct {
		Status  int    `json:"status"`
		Code    string `json:"code"`
		Details string `json:"details"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil && parsed.Code != "" {
		e.Code, e.Details = parsed.Code, parsed.Details
		return e
	}
	snippet := strings.TrimSpace(string(body))
	if len(snippet) > 200 {
		snippet = snippet[:200]
	}
	e.Details = snippet
	return e
}

// doAPI sends one API request with rate limiting, the 429 pause and bounded retries.
func (c *Client) doAPI(ctx context.Context, class endpointClass, method, path string, body []byte) ([]byte, error) {
	lim := c.limiter(class)
	for attempt := 0; ; attempt++ {
		if err := c.waitUnblocked(ctx); err != nil {
			return nil, fmt.Errorf("scryfall: waiting for rate-limit pause: %w", err)
		}
		if err := lim.Wait(ctx); err != nil {
			return nil, fmt.Errorf("scryfall: waiting for rate limiter: %w", err)
		}
		// Accepted (backlog #48): a goroutine that passed this check can still send one
		// request right after another goroutine got a 429. The limiters bound this to one
		// or two extra requests; closing it fully would need serialized requests.
		if err := c.waitUnblocked(ctx); err != nil {
			return nil, fmt.Errorf("scryfall: waiting for rate-limit pause: %w", err)
		}

		var rd io.Reader
		if body != nil {
			rd = bytes.NewReader(body)
		}
		req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rd)
		if err != nil {
			return nil, fmt.Errorf("scryfall: build request: %w", err)
		}
		req.Header.Set("User-Agent", c.userAgent)
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := c.http.Do(req)
		var data []byte
		var status int
		var hdr http.Header
		if err == nil {
			status, hdr = resp.StatusCode, resp.Header
			data, err = io.ReadAll(io.LimitReader(resp.Body, maxJSONBytes+1))
			_ = resp.Body.Close() // read side only; nothing to recover
			if err == nil && len(data) > maxJSONBytes {
				return nil, fmt.Errorf("scryfall: response to %s exceeds %d bytes", path, maxJSONBytes)
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("scryfall: %s %s: %w", method, path, ctx.Err())
			}
			if attempt >= maxRetries {
				return nil, fmt.Errorf("scryfall: %s %s: %w", method, path, err)
			}
			c.logger.Warnw("scryfall request failed, retrying", "path", path, "attempt", attempt+1, "error", err)
			if err := sleepCtx(ctx, c.backoff(attempt)); err != nil {
				return nil, fmt.Errorf("scryfall: backoff before retrying %s: %w", path, err)
			}
			continue
		}

		switch {
		case status >= 200 && status < 300:
			return data, nil
		case status == http.StatusTooManyRequests:
			d := blockDuration(c.pause, hdr.Get("Retry-After"))
			// time.Now, not c.now: the block is real wall-clock time, while c.now is only
			// the card-cache clock that tests move around.
			c.setBlocked(time.Now().Add(d))
			c.logger.Warnw("scryfall rate limited (429), pausing all requests", "path", path, "pause", d)
			if attempt >= maxRetries {
				return nil, fmt.Errorf("scryfall: %s %s: %w", method, path, parseAPIError(status, data))
			}
		case status >= 500:
			if attempt >= maxRetries {
				return nil, fmt.Errorf("scryfall: %s %s: %w", method, path, parseAPIError(status, data))
			}
			c.logger.Warnw("scryfall server error, retrying", "path", path, "status", status, "attempt", attempt+1)
			if err := sleepCtx(ctx, c.backoff(attempt)); err != nil {
				return nil, fmt.Errorf("scryfall: backoff before retrying %s: %w", path, err)
			}
		default:
			return nil, fmt.Errorf("scryfall: %s %s: %w", method, path, parseAPIError(status, data))
		}
	}
}

// isAPIStatus reports whether err wraps an *APIError with the given status (used by
// tests; callers use errors.As with *APIError).
func isAPIStatus(err error, status int) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == status
}

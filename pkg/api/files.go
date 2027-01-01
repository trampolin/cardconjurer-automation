package api

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/go-chi/chi/v5"
	"golang.org/x/image/draw"

	"cardconjurer-automation/pkg/render"
)

// Thumbnail size: the card without bleed at 150 dpi.
const (
	thumbWidth  = 375
	thumbHeight = 525
	thumbJPEGQ  = 85
)

// cardFile resolves {id} and {index} to a rendered card file of that job. It
// writes the 404 itself and returns ok false. The path is built from the job's
// own data; nothing from the request becomes part of it.
func (a *Api) cardFile(w http.ResponseWriter, r *http.Request, back bool) (path string, info os.FileInfo, ok bool) {
	j := a.jobByID(chi.URLParam(r, "id"))
	if j == nil {
		writeError(w, http.StatusNotFound, codeNotFound, "job not found", nil)
		return "", nil, false
	}
	i, err := strconv.Atoi(chi.URLParam(r, "index"))
	if err != nil {
		writeError(w, http.StatusNotFound, codeNotFound, "card not found", nil)
		return "", nil, false
	}
	path, avail := j.cardPath(i, back)
	if avail {
		info, err = os.Stat(path)
		avail = err == nil && info.Mode().IsRegular()
	}
	if !avail {
		writeError(w, http.StatusNotFound, codeNotFound, "card image not available", nil)
		return "", nil, false
	}
	return path, info, true
}

func (a *Api) handleCardImage(w http.ResponseWriter, r *http.Request) {
	a.serveImage(w, r, false)
}

func (a *Api) handleCardBackImage(w http.ResponseWriter, r *http.Request) {
	a.serveImage(w, r, true)
}

func (a *Api) handleCardThumbnail(w http.ResponseWriter, r *http.Request) {
	a.serveThumbnail(w, r, false)
}

func (a *Api) handleCardBackThumbnail(w http.ResponseWriter, r *http.Request) {
	a.serveThumbnail(w, r, true)
}

func (a *Api) serveImage(w http.ResponseWriter, r *http.Request, back bool) {
	path, info, ok := a.cardFile(w, r, back)
	if !ok {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeError(w, http.StatusNotFound, codeNotFound, "card image not available", nil)
		return
	}
	defer f.Close() // read only
	w.Header().Set("Content-Type", "image/png")
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// serveThumbnail serves the front or back thumbnail. The cache key contains the
// file path, which differs between front and back, so the two never mix.
func (a *Api) serveThumbnail(w http.ResponseWriter, r *http.Request, back bool) {
	path, info, ok := a.cardFile(w, r, back)
	if !ok {
		return
	}
	key := fmt.Sprintf("%s|%d|%d", path, info.ModTime().UnixNano(), info.Size())
	data, hit := a.thumbs.get(key)
	if !hit {
		var err error
		data, err = a.thumbs.build(key, func() ([]byte, error) {
			f, err := os.Open(path)
			if err != nil {
				return nil, err
			}
			defer f.Close() // read only
			return makeThumbnail(f)
		})
		if err != nil {
			a.logger.Errorw("Could not create thumbnail", "file", path, "error", err)
			writeError(w, http.StatusInternalServerError, codeInternal, "could not create the thumbnail", nil)
			return
		}
	}
	w.Header().Set("Content-Type", "image/jpeg")
	http.ServeContent(w, r, "", info.ModTime(), bytes.NewReader(data))
}

func (a *Api) handleOrderXML(w http.ResponseWriter, r *http.Request) {
	j := a.jobByID(chi.URLParam(r, "id"))
	if j == nil {
		writeError(w, http.StatusNotFound, codeNotFound, "job not found", nil)
		return
	}
	path, ok := j.orderPath()
	if !ok {
		writeError(w, http.StatusNotFound, codeNotFound, "no XML order for this job", nil)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeError(w, http.StatusNotFound, codeNotFound, "XML order file is missing", nil)
		return
	}
	defer f.Close() // read only
	info, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusNotFound, codeNotFound, "XML order file is missing", nil)
		return
	}
	w.Header().Set("Content-Type", "application/xml")
	// The project name is sanitized to [a-z0-9_], so it is safe in the header.
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", j.project+".xml"))
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// bleedPixels returns the bleed per side of a card image of w x h pixels that
// includes the MPC bleed.
func bleedPixels(w, h int) (bx, by int) {
	bx = int(math.Round(float64(w) * render.BleedInches / (render.CardWidthInches + 2*render.BleedInches)))
	by = int(math.Round(float64(h) * render.BleedInches / (render.CardHeightInches + 2*render.BleedInches)))
	return bx, by
}

// makeThumbnail decodes a rendered card PNG, crops the bleed and returns a
// 375 x 525 JPEG.
func makeThumbnail(r io.Reader) ([]byte, error) {
	src, err := png.Decode(r)
	if err != nil {
		return nil, fmt.Errorf("decode png: %w", err)
	}
	b := src.Bounds()
	bx, by := bleedPixels(b.Dx(), b.Dy())
	crop := image.Rect(b.Min.X+bx, b.Min.Y+by, b.Max.X-bx, b.Max.Y-by)
	if crop.Empty() {
		return nil, fmt.Errorf("image %dx%d is too small", b.Dx(), b.Dy())
	}
	dst := image.NewRGBA(image.Rect(0, 0, thumbWidth, thumbHeight))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Src, nil)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: thumbJPEGQ}); err != nil {
		return nil, fmt.Errorf("encode jpeg: %w", err)
	}
	return buf.Bytes(), nil
}

// thumbCache keeps encoded thumbnails in memory, at most max entries (oldest
// evicted first), and limits how many are built at once.
type thumbCache struct {
	mu    sync.Mutex
	max   int
	m     map[string][]byte
	order []string
	sem   chan struct{}
}

func newThumbCache(limit, parallel int) *thumbCache {
	return &thumbCache{max: limit, m: make(map[string][]byte), sem: make(chan struct{}, parallel)}
}

func (c *thumbCache) get(key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[key]
	return v, ok
}

func (c *thumbCache) put(key string, v []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.m[key]; !ok {
		c.order = append(c.order, key)
		for len(c.order) > c.max {
			delete(c.m, c.order[0])
			c.order = c.order[1:]
		}
	}
	c.m[key] = v
}

// dropPath removes every cached thumbnail of the image file at path (keys are
// "<path>|<mtime>|<size>").
func (c *thumbCache) dropPath(path string) {
	prefix := path + "|"
	c.mu.Lock()
	defer c.mu.Unlock()
	kept := c.order[:0]
	for _, k := range c.order {
		if strings.HasPrefix(k, prefix) {
			delete(c.m, k)
			continue
		}
		kept = append(kept, k)
	}
	c.order = kept
}

// build runs fn under the concurrency limit and caches its result.
func (c *thumbCache) build(key string, fn func() ([]byte, error)) ([]byte, error) {
	c.sem <- struct{}{}
	defer func() { <-c.sem }()
	if v, ok := c.get(key); ok { // built by a concurrent request meanwhile
		return v, nil
	}
	v, err := fn()
	if err != nil {
		return nil, err
	}
	c.put(key, v)
	return v, nil
}

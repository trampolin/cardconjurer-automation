package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"cardconjurer-automation/pkg/artwork"
	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/mpc"
	"cardconjurer-automation/pkg/pipeline"
	"cardconjurer-automation/pkg/report"
	"cardconjurer-automation/pkg/scryfall"
)

// maxArtworkPixels bounds the decoded size of an uploaded artwork (a small PNG can
// describe a huge image).
const maxArtworkPixels = 100_000_000

type artworkFaceJSON struct {
	Face          int     `json:"face"`
	Name          string  `json:"name"`
	CustomArtwork *string `json:"customArtwork"`
}

type artworkJSON struct {
	Faces []artworkFaceJSON `json:"faces"`
}

type printingJSON struct {
	Set             string  `json:"set"`
	SetName         string  `json:"setName"`
	CollectorNumber string  `json:"collectorNumber"`
	ReleasedAt      string  `json:"releasedAt"`
	Artist          string  `json:"artist"`
	ImageURL        string  `json:"imageUrl"`
	BackImageURL    *string `json:"backImageUrl"`
	Current         bool    `json:"current"`
}

type printingsJSON struct {
	Printings []printingJSON `json:"printings"`
}

// mapPrintings maps the Scryfall search result to the contract's Printing list. A
// printing is current when its front illustration equals the one of cur. Printings
// without a front image are left out (the modal could not show them).
func mapPrintings(cur scryfall.Card, list []scryfall.Card) []printingJSON {
	curIllustration := cur.FrontIllustrationID()
	out := make([]printingJSON, 0, len(list))
	for _, c := range list {
		front := c.FrontImageNormal()
		if front == "" {
			continue
		}
		p := printingJSON{
			Set: c.Set, SetName: c.SetName, CollectorNumber: c.CollectorNumber, ReleasedAt: c.ReleasedAt,
			Artist: c.FrontArtist(), ImageURL: front,
			Current: curIllustration != "" && c.FrontIllustrationID() == curIllustration,
		}
		if b := c.BackImageNormal(); b != "" {
			p.BackImageURL = &b
		}
		out = append(out, p)
	}
	return out
}

// editContext is the request context that is also cancelled by Shutdown.
func (a *Api) editContext(r *http.Request) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(r.Context())
	stop := context.AfterFunc(a.baseCtx, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

// cardTarget resolves {id} and {index}: precondition 1 of the card edits (without
// the face). The returned entry is a snapshot.
func (a *Api) cardTarget(r *http.Request) (*job, int, cardEntry, *apiError) {
	j := a.jobByID(chi.URLParam(r, "id"))
	if j == nil {
		return nil, 0, cardEntry{}, newError(http.StatusNotFound, codeNotFound, "job not found")
	}
	i, err := strconv.Atoi(chi.URLParam(r, "index"))
	if err != nil {
		return nil, 0, cardEntry{}, newError(http.StatusNotFound, codeNotFound, "card not found")
	}
	e, ok := j.entry(i)
	if !ok {
		return nil, 0, cardEntry{}, newError(http.StatusNotFound, codeNotFound, "card not found")
	}
	if !isAvailable(e.status) {
		return nil, 0, cardEntry{}, newError(http.StatusNotFound, codeNotFound, "card has no rendered image")
	}
	return j, i, e, nil
}

func isAvailable(status string) bool {
	return status == string(report.StatusRendered) || status == string(report.StatusSkipped)
}

// entry returns a copy of card i.
func (j *job) entry(i int) (cardEntry, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if i < 0 || i >= len(j.cards) {
		return cardEntry{}, false
	}
	return j.cards[i], true
}

func scryfallError(err error) *apiError {
	return newError(http.StatusBadGateway, codeScryfallDown, "Scryfall request failed: %s", oneLine(err))
}

// lookupPrinting resolves one printing through the shared (cached) lookup.
func (a *Api) lookupPrinting(ctx context.Context, set, collector string) (scryfall.Card, error) {
	id := scryfall.Identifier{Set: set, CollectorNumber: collector}
	res, err := a.cfg.Scryfall.Lookup(ctx, []scryfall.Identifier{id})
	if err != nil {
		return scryfall.Card{}, err
	}
	return res.For(id)
}

// currentData returns the Scryfall data of the card's current printing.
func (a *Api) currentData(ctx context.Context, info common.CardInfo) (scryfall.Card, *apiError) {
	data, err := a.lookupPrinting(ctx, info.GetSet(), info.GetCollectorNumber())
	if err != nil {
		return scryfall.Card{}, scryfallError(err)
	}
	return data, nil
}

// beginEdit checks preconditions 2 to 4 of the card edits and takes the edit slot.
// On success the caller must call endEdit.
func (a *Api) beginEdit(j *job) *apiError {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closing {
		return newError(http.StatusInternalServerError, codeInternal, "the server is shutting down")
	}
	if a.running != nil && a.running.isActive() {
		id := a.running.id
		e := newError(http.StatusConflict, codeJobRunning, "a job is running")
		e.jobID = &id
		return e
	}
	if j.isActive() { // cannot happen: the running job is a.running
		id := j.id
		e := newError(http.StatusConflict, codeJobRunning, "the job is running")
		e.jobID = &id
		return e
	}
	if a.latest[j.project] != j {
		return newError(http.StatusConflict, codeJobOutdated, "a later job of project %q replaced this one", j.project)
	}
	if a.editing {
		return newError(http.StatusConflict, codeBusy, "another card edit is in progress")
	}
	a.editing = true
	return nil
}

func (a *Api) endEdit() {
	a.mu.Lock()
	a.editing = false
	a.mu.Unlock()
}

// artworkFaces returns the artwork faces of a card: the face names the pipeline
// looks up, with the Scryfall data they came from.
func (a *Api) artworkFaces(ctx context.Context, e cardEntry) ([]string, scryfall.Card, *apiError) {
	data, aerr := a.currentData(ctx, e.info)
	if aerr != nil {
		return nil, scryfall.Card{}, aerr
	}
	return pipeline.ArtworkFaceNames(data, e.info), data, nil
}

func (a *Api) handleGetArtwork(w http.ResponseWriter, r *http.Request) {
	j, _, e, aerr := a.cardTarget(r)
	if aerr != nil {
		writeAPIError(w, aerr)
		return
	}
	ctx, cancel := a.editContext(r)
	defer cancel()
	names, _, aerr := a.artworkFaces(ctx, e)
	if aerr != nil {
		writeAPIError(w, aerr)
		return
	}
	artDir := filepath.Join(j.dir, "artworks")
	out := artworkJSON{Faces: make([]artworkFaceJSON, len(names))}
	for i, name := range names {
		out.Faces[i] = artworkFaceJSON{Face: i, Name: name}
		path, _, err := artwork.Find(artDir, name)
		if err != nil {
			writeAPIError(w, internalError(a, fmt.Sprintf("could not look up the custom artwork of %q: %s", name, oneLine(err)), err))
			return
		}
		if path != "" {
			base := filepath.Base(path)
			out.Faces[i].CustomArtwork = &base
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *Api) handleGetPrintings(w http.ResponseWriter, r *http.Request) {
	_, _, e, aerr := a.cardTarget(r)
	if aerr != nil {
		writeAPIError(w, aerr)
		return
	}
	ctx, cancel := a.editContext(r)
	defer cancel()
	cur, aerr := a.currentData(ctx, e.info)
	if aerr != nil {
		writeAPIError(w, aerr)
		return
	}
	oracle := cur.EffectiveOracleID()
	if oracle == "" {
		writeAPIError(w, newError(http.StatusBadGateway, codeScryfallDown, "the card data has no oracle id (outdated cache)"))
		return
	}
	list, err := a.cfg.Scryfall.Printings(ctx, oracle)
	if err != nil {
		a.logger.Warnw("Printings search failed", "card", e.info.GetFullName(), "error", err)
		writeAPIError(w, scryfallError(err))
		return
	}
	writeJSON(w, http.StatusOK, printingsJSON{Printings: mapPrintings(cur, list)})
}

// artworkRequest is a resolved artwork endpoint call.
type artworkRequest struct {
	j    *job
	i    int
	e    cardEntry
	data scryfall.Card
	name string // face name
}

// resolveArtwork is precondition 1 of the artwork edits: job, card, face.
func (a *Api) resolveArtwork(ctx context.Context, r *http.Request) (artworkRequest, *apiError) {
	j, i, e, aerr := a.cardTarget(r)
	if aerr != nil {
		return artworkRequest{}, aerr
	}
	return a.resolveFace(ctx, r, j, i, e)
}

func (a *Api) resolveFace(ctx context.Context, r *http.Request, j *job, i int, e cardEntry) (artworkRequest, *apiError) {
	face, err := strconv.Atoi(chi.URLParam(r, "face"))
	if err != nil {
		return artworkRequest{}, newError(http.StatusNotFound, codeNotFound, "face not found")
	}
	names, data, aerr := a.artworkFaces(ctx, e)
	if aerr != nil {
		return artworkRequest{}, aerr
	}
	if face < 0 || face >= len(names) {
		return artworkRequest{}, newError(http.StatusNotFound, codeNotFound, "face not found")
	}
	return artworkRequest{j: j, i: i, e: e, data: data, name: names[face]}, nil
}

// lockArtwork takes the edit slot and re-resolves the card, because another edit may
// have changed it since precondition 1 was checked.
func (a *Api) lockArtwork(ctx context.Context, r *http.Request, req artworkRequest) (artworkRequest, *apiError) {
	if aerr := a.beginEdit(req.j); aerr != nil {
		return artworkRequest{}, aerr
	}
	e, ok := req.j.entry(req.i)
	if !ok || !isAvailable(e.status) {
		a.endEdit()
		return artworkRequest{}, newError(http.StatusNotFound, codeNotFound, "card has no rendered image")
	}
	again, aerr := a.resolveFace(ctx, r, req.j, req.i, e)
	if aerr != nil {
		a.endEdit()
		return artworkRequest{}, aerr
	}
	return again, nil
}

func (a *Api) handlePutArtwork(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := a.editContext(r)
	defer cancel()
	req, aerr := a.resolveArtwork(ctx, r)
	if aerr != nil {
		writeAPIError(w, aerr)
		return
	}
	// Order of the responses: 404 (job, card, face), then the upload checks (400 /
	// 413), then the 409s. The body is read before the edit slot is taken, so a slow
	// upload never blocks job creation; a discarded upload costs nothing.
	data, aerr := readArtworkUpload(w, r)
	if aerr != nil {
		writeAPIError(w, aerr)
		return
	}
	req, aerr = a.lockArtwork(ctx, r, req)
	if aerr != nil {
		writeAPIError(w, aerr)
		return
	}
	defer a.endEdit()

	if !usableFileName(req.name) {
		writeAPIError(w, newError(http.StatusBadRequest, codeInvalidArtwork, "the face name %q cannot be used as a file name", req.name))
		return
	}
	artDir := filepath.Join(req.j.dir, "artworks")
	if err := os.MkdirAll(artDir, 0o755); err != nil {
		writeAPIError(w, internalError(a, "could not create the artworks folder", err))
		return
	}
	if err := writeFileAtomic(filepath.Join(artDir, req.name+".png"), data); err != nil {
		writeAPIError(w, internalError(a, "could not save the artwork", err))
		return
	}
	a.logger.Infow("Custom artwork saved", "job", req.j.id, "card", req.e.info.GetFullName(), "face", req.name)

	v, aerr := a.applyEdit(ctx, editPlan{j: req.j, index: req.i, old: req.e, newInfo: req.e.info, data: req.data})
	if aerr != nil {
		writeAPIError(w, aerr)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *Api) handleDeleteArtwork(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := a.editContext(r)
	defer cancel()
	req, aerr := a.resolveArtwork(ctx, r)
	if aerr != nil {
		writeAPIError(w, aerr)
		return
	}
	artDir := filepath.Join(req.j.dir, "artworks")
	existing, err := artwork.FindAll(artDir, req.name)
	if err != nil {
		writeAPIError(w, internalError(a, "could not look up the custom artwork", err))
		return
	}
	if len(existing) == 0 {
		writeAPIError(w, newError(http.StatusNotFound, codeNotFound, "face %q has no custom artwork", req.name))
		return
	}
	req, aerr = a.lockArtwork(ctx, r, req)
	if aerr != nil {
		writeAPIError(w, aerr)
		return
	}
	defer a.endEdit()

	// Look again: the files are the truth once nobody else edits.
	if existing, err = artwork.FindAll(artDir, req.name); err != nil {
		writeAPIError(w, internalError(a, "could not look up the custom artwork", err))
		return
	}
	if len(existing) == 0 {
		writeAPIError(w, newError(http.StatusNotFound, codeNotFound, "face %q has no custom artwork", req.name))
		return
	}
	for _, p := range existing {
		// On a case-insensitive file system two names can be one file.
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			writeAPIError(w, internalError(a, "could not remove the custom artwork", err))
			return
		}
		a.logger.Infow("Custom artwork file removed", "project", req.j.project, "face", req.name, "file", filepath.Base(p))
	}
	a.logger.Infow("Custom artwork cleared", "job", req.j.id, "card", req.e.info.GetFullName(), "face", req.name, "files", len(existing))

	v, aerr := a.applyEdit(ctx, editPlan{j: req.j, index: req.i, old: req.e, newInfo: req.e.info, data: req.data})
	if aerr != nil {
		writeAPIError(w, aerr)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

type printingRequest struct {
	Set             string `json:"set"`
	CollectorNumber string `json:"collectorNumber"`
}

func (a *Api) handlePutPrinting(w http.ResponseWriter, r *http.Request) {
	j, i, e, aerr := a.cardTarget(r)
	if aerr != nil {
		writeAPIError(w, aerr)
		return
	}
	if aerr := a.beginEdit(j); aerr != nil {
		writeAPIError(w, aerr)
		return
	}
	defer a.endEdit()
	ctx, cancel := a.editContext(r)
	defer cancel()
	// Another edit may have changed the card since the snapshot.
	var ok bool
	if e, ok = j.entry(i); !ok || !isAvailable(e.status) {
		writeError(w, http.StatusNotFound, codeNotFound, "card has no rendered image", nil)
		return
	}

	var body printingRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxFieldBytes))
	if err := dec.Decode(&body); err != nil {
		writeAPIError(w, newError(http.StatusBadRequest, codeInvalidPrinting, "body must be JSON {\"set\": ..., \"collectorNumber\": ...}"))
		return
	}
	body.Set, body.CollectorNumber = strings.TrimSpace(body.Set), strings.TrimSpace(body.CollectorNumber)
	if body.Set == "" || body.CollectorNumber == "" {
		writeAPIError(w, newError(http.StatusBadRequest, codeInvalidPrinting, "set and collectorNumber are required"))
		return
	}

	cur, aerr := a.currentData(ctx, e.info)
	if aerr != nil {
		writeAPIError(w, aerr)
		return
	}
	oracle := cur.EffectiveOracleID()
	if oracle == "" {
		writeAPIError(w, newError(http.StatusBadGateway, codeScryfallDown, "the card data has no oracle id (outdated cache)"))
		return
	}
	next, err := a.lookupPrinting(ctx, body.Set, body.CollectorNumber)
	switch {
	case errors.Is(err, scryfall.ErrNotFound):
		writeAPIError(w, newError(http.StatusBadRequest, codeInvalidPrinting, "Scryfall has no printing %s %s", body.Set, body.CollectorNumber))
		return
	case err != nil:
		writeAPIError(w, scryfallError(err))
		return
	}
	if next.EffectiveOracleID() != oracle {
		writeAPIError(w, newError(http.StatusBadRequest, codeInvalidPrinting, "printing %s %s is a different card", body.Set, body.CollectorNumber))
		return
	}
	if next.IsStamped() {
		repl, found, err := a.cfg.Scryfall.UnstampedPrinting(ctx, next)
		switch {
		case err != nil:
			a.logger.Warnw("stamp check failed, using the chosen stamped printing", "set", next.Set, "collector", next.CollectorNumber, "error", err)
		case found:
			a.logger.Infow("using an unstamped printing instead of the stamped one", "from", next.Set+" "+next.CollectorNumber, "to", repl.Set+" "+repl.CollectorNumber)
			next = repl
		}
	}

	v, aerr := a.applyEdit(ctx, editPlan{j: j, index: i, old: e, newInfo: withPrinting(e.info, next.Set, next.CollectorNumber), data: next})
	if aerr != nil {
		writeAPIError(w, aerr)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// withPrinting returns a copy of info with another set and collector number.
func withPrinting(info common.CardInfo, set, collector string) common.CardInfo {
	name := info.GetNameFront()
	if b := info.GetNameBack(); b != "" {
		name += " // " + b
	}
	return &decklist_parser.Card{
		Count: info.GetCount(), Name: name, NameFront: info.GetNameFront(), NameBack: info.GetNameBack(),
		Set: set, CollectorNumber: collector,
	}
}

// usableFileName reports whether a face name can be the stem of a file in the
// artworks folder.
func usableFileName(name string) bool {
	return name != "" && name != "." && name != ".." && len(name)+len(".png") <= 255 &&
		!strings.ContainsAny(name, "/\\\x00")
}

// readArtworkUpload reads the "artwork" file of a multipart body and returns PNG
// bytes (a JPEG is converted).
func readArtworkUpload(w http.ResponseWriter, r *http.Request) ([]byte, *apiError) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		if errors.Is(err, http.ErrNotMultipart) || errors.Is(err, http.ErrMissingBoundary) {
			return nil, newError(http.StatusBadRequest, codeInvalidRequest, "Content-Type must be multipart/form-data")
		}
		return nil, classifyReadError(err)
	}
	var data []byte
	for {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, classifyReadError(err)
		}
		if p.FormName() != "artwork" {
			_, copyErr := io.Copy(io.Discard, p)
			_ = p.Close() // read only
			if copyErr != nil {
				return nil, classifyReadError(copyErr)
			}
			continue
		}
		b, aerr := readLimited(p, maxArtworkBytes, "artwork")
		named := p.FileName() != ""
		_ = p.Close() // read only
		if aerr != nil {
			return nil, aerr
		}
		if named || len(b) > 0 {
			data = b
		}
	}
	if len(data) == 0 {
		return nil, newError(http.StatusBadRequest, codeInvalidArtwork, "file field \"artwork\" is missing or empty")
	}
	return normalizeArtwork(data)
}

// normalizeArtwork sniffs PNG or JPEG, checks that the image decodes and is not
// absurdly large, and returns PNG bytes.
func normalizeArtwork(data []byte) ([]byte, *apiError) {
	head := data
	if len(head) > 512 {
		head = head[:512]
	}
	kind := http.DetectContentType(head)
	if kind != "image/png" && kind != "image/jpeg" {
		return nil, newError(http.StatusBadRequest, codeInvalidArtwork, "artwork must be a PNG or JPEG image")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, newError(http.StatusBadRequest, codeInvalidArtwork, "artwork cannot be decoded: %v", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxArtworkPixels {
		return nil, newError(http.StatusBadRequest, codeInvalidArtwork, "artwork is %d x %d pixels, at most %d megapixels are allowed",
			cfg.Width, cfg.Height, maxArtworkPixels/1_000_000)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, newError(http.StatusBadRequest, codeInvalidArtwork, "artwork cannot be decoded: %v", err)
	}
	if kind == "image/png" {
		return data, nil
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, newError(http.StatusBadRequest, codeInvalidArtwork, "artwork cannot be converted to PNG: %v", err)
	}
	return buf.Bytes(), nil
}

// editPlan describes one card edit: re-render card index of j as newInfo from data.
type editPlan struct {
	j       *job
	index   int
	old     cardEntry
	newInfo common.CardInfo // old.info for artwork edits
	data    scryfall.Card   // Scryfall data of newInfo's printing
}

// entryPaths are the PNG files of a card entry.
func (j *job) entryPaths(e cardEntry) []string {
	paths := []string{filepath.Join(j.cardsDir, common.CardFileName(j.project, e.info))}
	if e.hasBack {
		paths = append(paths, filepath.Join(j.cardsDir, common.CardFileNameBackFace(j.project, e.info, e.backName)))
	}
	return paths
}

// pathsOfOthers returns the PNG files that the available cards other than skip use.
// A new file name that equals another card's file (identical decklist rows) is
// overwritten with identical content by WriteCard, which is harmless; removeUnused
// keeps such files.
func (j *job) pathsOfOthers(skip int) map[string]bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	m := make(map[string]bool)
	for k, e := range j.cards {
		if k == skip || !isAvailable(e.status) {
			continue
		}
		for _, p := range j.entryPaths(e) {
			m[p] = true
		}
	}
	return m
}

// applyEdit renders the card, stores the result and updates job, CSV and XML (see
// "Card edits" in docs/api.md). The caller holds the edit slot.
func (a *Api) applyEdit(ctx context.Context, p editPlan) (jobJSON, *apiError) {
	j := p.j
	logger := a.logger.With("job", j.id, "card", p.old.info.GetFullName())

	pl, err := pipeline.New(j.plCfg, logger, nil)
	if err != nil {
		return jobJSON{}, internalError(a, "could not create the render pipeline", err)
	}
	// 1. Render into memory; a failure changes nothing.
	rendered, err := pl.RenderCard(ctx, p.newInfo, p.data)
	if err != nil {
		logger.Warnw("Card edit: render failed", "error", err)
		return jobJSON{}, newError(http.StatusInternalServerError, codeRenderFailed, "%s", oneLine(err))
	}

	oldSet, oldCN := p.old.info.GetSet(), p.old.info.GetCollectorNumber()
	newSet, newCN := p.newInfo.GetSet(), p.newInfo.GetCollectorNumber()
	printingChanged := oldSet != newSet || oldCN != newCN

	// Compute the new CSV before anything is written, so a CSV problem fails cleanly.
	var newCSV []byte
	if printingChanged {
		raw, err := os.ReadFile(j.csvPath)
		if err != nil {
			return jobJSON{}, internalError(a, "could not read the decklist", err)
		}
		if p.index >= len(j.csvRows) || j.csvRows[p.index] < 0 {
			return jobJSON{}, internalError(a, "the card has no decklist row", errors.New("no csv row"))
		}
		newCSV, err = decklist_parser.UpdateRow(raw, j.csvRows[p.index], oldSet, oldCN, newSet, newCN)
		if err != nil {
			return jobJSON{}, internalError(a, "could not update the decklist: "+oneLine(err), err)
		}
	}

	// 2. New PNG(s). A name equal to another card's file is overwritten with identical
	// content (see pathsOfOthers).
	if err := pl.WriteCard(p.newInfo, rendered); err != nil {
		return jobJSON{}, internalError(a, "could not write the card image: "+oneLine(err), err)
	}
	newEntry := cardEntry{info: p.newInfo, hasBack: rendered.Back != nil, backName: rendered.BackName}
	if !newEntry.hasBack {
		newEntry.backName = ""
	}
	newPaths := j.entryPaths(newEntry)
	oldPaths := j.entryPaths(p.old)
	others := j.pathsOfOthers(p.index)

	// removeUnused deletes files of paths that neither the new card nor another card uses.
	removeUnused := func(paths []string, keep []string) {
		for _, path := range paths {
			if others[path] || containsString(keep, path) {
				continue
			}
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				logger.Warnw("Card edit: could not remove a card image", "file", path, "error", err)
			}
		}
	}

	// 3. The CSV row.
	if printingChanged {
		if err := writeFileAtomic(j.csvPath, newCSV); err != nil {
			removeUnused(newPaths, oldPaths) // the new files would be orphans
			return jobJSON{}, internalError(a, "could not write the decklist: "+oneLine(err), err)
		}
	}
	// 4. The old PNG(s).
	if printingChanged {
		removeUnused(oldPaths, newPaths)
	}

	// State, thumbnails, XML.
	for _, path := range append(oldPaths, newPaths...) {
		a.thumbs.dropPath(path)
	}
	infos, results := j.commitEdit(p.index, newEntry)
	xmlPath, written, xmlErr := a.writeOrder(j, infos, results)
	j.setXML(xmlPath, written, xmlErr)
	logger.Infow("Card edited", "index", p.index, "set", newSet, "collector", newCN, "xmlWritten", written && xmlErr == nil)
	return j.view(), nil
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// commitEdit stores the new state of card index and returns the inputs of the XML
// order: all cards and the results of the available ones.
func (j *job) commitEdit(index int, n cardEntry) ([]common.CardInfo, []report.Result) {
	j.mu.Lock()
	defer j.mu.Unlock()
	e := &j.cards[index]
	if j.index[e.info] == index {
		delete(j.index, e.info)
	}
	if _, taken := j.index[n.info]; !taken {
		j.index[n.info] = index
	}
	j.editSeq++
	e.info = n.info
	e.status = string(report.StatusRendered)
	e.err = ""
	e.hasBack = n.hasBack
	e.backName = n.backName
	e.ver = j.editSeq

	infos := make([]common.CardInfo, len(j.cards))
	var results []report.Result
	for k, c := range j.cards {
		infos[k] = c.info
		if isAvailable(c.status) {
			results = append(results, report.Result{Card: c.info, Status: report.Status(c.status), HasBack: c.hasBack, BackName: c.backName})
		}
	}
	return infos, results
}

// writeOrder rewrites the XML order from the available cards of the job.
func (a *Api) writeOrder(j *job, infos []common.CardInfo, results []report.Result) (string, bool, error) {
	w := mpc.New(&mpc.Config{
		ProjectPath: j.dir,
		ProjectName: j.project,
		CardsFolder: j.cardsDir,
		CardBack:    j.cardbackPath,
		Cards:       infos,
	}, a.logger.With("job", j.id))
	ch := make(chan report.Result, len(results))
	for _, r := range results {
		ch <- r
	}
	close(ch)
	written, err := w.Run(ch)
	return w.XMLPath(), written, err
}

// setXML records the result of an XML rewrite.
func (j *job) setXML(path string, written bool, err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.xmlPath = path
	j.xmlWritten = written && err == nil
	j.xmlErr = ""
	if err != nil {
		j.xmlErr = oneLine(err)
	}
}

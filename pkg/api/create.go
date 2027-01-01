package api

import (
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/pipeline"
	"cardconjurer-automation/pkg/render"
	"cardconjurer-automation/pkg/resolver"
	"cardconjurer-automation/pkg/runner"
)

// form is the raw content of the multipart body.
type form struct {
	fields   map[string]string
	decklist []byte // the "decklist" file
	hasList  bool
	cardback []byte
}

// jobRequest is a fully validated POST /api/jobs request.
type jobRequest struct {
	project      string // sanitized
	decklistData []byte
	cards        []common.CardInfo // after the filter
	rows         []int             // data row in the CSV of each card of cards (CSV only)
	format       decklist_parser.Format
	all          []common.CardInfo // name list only: every row, before the filter
	allIdx       []int             // name list only: index in all of each card of cards
	opts         optionsJSON
	cardback     []byte // nil: none uploaded
	cardbackExt  string // ".png" or ".jpg" when uploaded
	renderOpts   []render.Option
	bottomLine   string
	noBottomLine bool
}

func classifyReadError(err error) *apiError {
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return newError(http.StatusRequestEntityTooLarge, codePayloadTooLarge, "request body is larger than %d MiB", maxBodyBytes>>20)
	}
	return newError(http.StatusBadRequest, codeInvalidRequest, "malformed multipart body: %v", err)
}

// readLimited reads at most limit bytes of p; more is a 413 naming what.
func readLimited(p io.Reader, limit int64, what string) ([]byte, *apiError) {
	data, err := io.ReadAll(io.LimitReader(p, limit+1))
	if err != nil {
		return nil, classifyReadError(err)
	}
	if int64(len(data)) > limit {
		return nil, newError(http.StatusRequestEntityTooLarge, codePayloadTooLarge, "%s is larger than %d bytes", what, limit)
	}
	return data, nil
}

func readForm(w http.ResponseWriter, r *http.Request) (*form, *apiError) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		if errors.Is(err, http.ErrNotMultipart) || errors.Is(err, http.ErrMissingBoundary) {
			return nil, newError(http.StatusBadRequest, codeInvalidRequest, "Content-Type must be multipart/form-data")
		}
		return nil, classifyReadError(err)
	}
	f := &form{fields: map[string]string{}}
	for {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return f, nil
		}
		if err != nil {
			return nil, classifyReadError(err)
		}
		if apiErr := f.readPart(p); apiErr != nil {
			return nil, apiErr
		}
	}
}

func (f *form) readPart(p *multipart.Part) *apiError {
	defer p.Close()
	switch name := p.FormName(); name {
	case "decklist":
		data, e := readLimited(p, maxDecklistBytes, "decklist")
		if e != nil {
			return e
		}
		// An empty file input is sent as an unnamed empty part: treat it as absent.
		f.hasList = p.FileName() != "" || len(data) > 0
		f.decklist = data
	case "cardback":
		data, e := readLimited(p, maxCardbackBytes, "cardback")
		if e != nil {
			return e
		}
		if p.FileName() != "" || len(data) > 0 {
			f.cardback = data
		}
	case "decklistText":
		data, e := readLimited(p, maxDecklistBytes, "decklistText")
		if e != nil {
			return e
		}
		f.fields[name] = string(data)
	case "project", "skipExisting", "darkTextOnWhite", "modernTap", "bottomText", "cardsFilter", "workers":
		data, e := readLimited(p, maxFieldBytes, name)
		if e != nil {
			return e
		}
		f.fields[name] = string(data)
	default:
		// Unknown field: ignore, but drain it so the body limit still applies.
		if _, err := io.Copy(io.Discard, p); err != nil {
			return classifyReadError(err)
		}
	}
	return nil
}

func (f *form) parseBool(name string) (bool, *apiError) {
	v, ok := f.fields[name]
	if !ok || strings.TrimSpace(v) == "" {
		return false, nil
	}
	switch v {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, newError(http.StatusBadRequest, codeInvalidOption, "%s must be true or false, got %q", name, v)
}

// sniffCardback returns the file extension for a PNG or JPEG, else an error.
func sniffCardback(data []byte) (string, *apiError) {
	head := data
	if len(head) > 512 {
		head = head[:512]
	}
	switch http.DetectContentType(head) {
	case "image/png":
		return ".png", nil
	case "image/jpeg":
		return ".jpg", nil
	}
	return "", newError(http.StatusBadRequest, codeInvalidCardback, "cardback must be a PNG or JPEG image")
}

// parseRequest reads and validates everything; it touches no file.
func (a *Api) parseRequest(w http.ResponseWriter, r *http.Request) (*jobRequest, *apiError) {
	f, e := readForm(w, r)
	if e != nil {
		return nil, e
	}
	req := &jobRequest{}

	rawProject := f.fields["project"]
	if common.IsFallbackProjectName(rawProject) {
		return nil, newError(http.StatusBadRequest, codeInvalidProject, "project is missing or has no letters or digits")
	}
	req.project = common.SanitizeProjectName(rawProject)

	text, hasText := f.fields["decklistText"]
	if hasText && f.hasList && strings.TrimSpace(text) == "" {
		// A browser form may send an empty text field next to the file.
		hasText = false
	}
	switch {
	case f.hasList && hasText:
		return nil, newError(http.StatusBadRequest, codeInvalidRequest, "send either decklist or decklistText, not both")
	case f.hasList:
		req.decklistData = f.decklist
	case hasText:
		req.decklistData = []byte(text)
	default:
		return nil, newError(http.StatusBadRequest, codeInvalidRequest, "decklist or decklistText is required")
	}
	all, format, err := decklist_parser.ParseAuto("", req.decklistData)
	if err != nil {
		return nil, newError(http.StatusBadRequest, codeInvalidDecklist, "%s", oneLine(err))
	}
	if len(all) == 0 {
		return nil, newError(http.StatusBadRequest, codeInvalidDecklist, "decklist has no card rows")
	}
	req.format = format

	o := &req.opts
	if o.SkipExisting, e = f.parseBool("skipExisting"); e != nil {
		return nil, e
	}
	if o.DarkTextOnWhite, e = f.parseBool("darkTextOnWhite"); e != nil {
		return nil, e
	}
	if o.ModernTap, e = f.parseBool("modernTap"); e != nil {
		return nil, e
	}
	o.Workers = a.cfg.DefaultWorkers
	if v := strings.TrimSpace(f.fields["workers"]); v != "" {
		n, convErr := strconv.Atoi(v)
		if convErr != nil || n < 1 || n > MaxWorkers {
			return nil, newError(http.StatusBadRequest, codeInvalidOption, "workers must be an integer from 1 to %d, got %q", MaxWorkers, v)
		}
		o.Workers = n
	}

	var bottom *string
	if bt, ok := f.fields["bottomText"]; !ok {
		def := render.DefaultBottomLine
		bottom = &def
	} else if strings.TrimSpace(bt) != "" {
		bottom = &bt
	}
	req.setRenderOptions(o.DarkTextOnWhite, o.ModernTap, bottom)

	o.CardsFilter = f.fields["cardsFilter"]
	req.cards = all
	if strings.TrimSpace(o.CardsFilter) != "" {
		req.cards = runner.FilterCards(all, o.CardsFilter)
		if len(req.cards) == 0 {
			return nil, newError(http.StatusBadRequest, codeInvalidOption, "cards filter matches no card of the decklist")
		}
	}
	req.rows = decklist_parser.RowIndexes(all, req.cards)
	if format == decklist_parser.FormatNames {
		// The rows of the resolved CSV are known after the lookup.
		req.all = all
		req.allIdx = req.rows
		req.rows = nil
	}

	if f.cardback != nil {
		if req.cardbackExt, e = sniffCardback(f.cardback); e != nil {
			return nil, e
		}
		req.cardback = f.cardback
	}

	return req, nil
}

// setRenderOptions is the one mapping from the saved or requested options to
// the render options and the bottom line of a job. bottom nil or whitespace
// only means no bottom line.
func (req *jobRequest) setRenderOptions(dark, modernTap bool, bottom *string) {
	o := &req.opts
	o.DarkTextOnWhite, o.ModernTap = dark, modernTap
	req.renderOpts = nil
	if dark {
		req.renderOpts = append(req.renderOpts, render.WithDarkTextOnWhite())
	}
	if modernTap {
		req.renderOpts = append(req.renderOpts, render.WithModernTapSymbol())
	}
	o.BottomText, req.bottomLine, req.noBottomLine = nil, "", false
	if bottom == nil || strings.TrimSpace(*bottom) == "" {
		req.noBottomLine = true
		return
	}
	bt := *bottom
	if bt != render.DefaultBottomLine { // the pipeline draws the default for ""
		req.bottomLine = bt
	}
	o.BottomText = &bt
}

func (a *Api) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	// Cheap early reject; checked again under the lock before starting.
	if e := a.busyError(); e != nil {
		writeAPIError(w, e)
		return
	}
	req, e := a.parseRequest(w, r)
	if e != nil {
		writeAPIError(w, e)
		return
	}
	j, e := a.startJob(req)
	if e != nil {
		writeAPIError(w, e)
		return
	}
	w.Header().Set("Location", "/api/jobs/"+j.id)
	writeJSON(w, http.StatusAccepted, j.view())
}

// busyError is the 409 for a running job, or the 500 during shutdown.
func (a *Api) busyError() *apiError {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.busyErrorLocked()
}

func (a *Api) busyErrorLocked() *apiError {
	if a.closing {
		return newError(http.StatusInternalServerError, codeInternal, "the server is shutting down")
	}
	if a.editing {
		return newError(http.StatusConflict, codeBusy, "a card edit is in progress")
	}
	if a.running != nil && a.running.isActive() {
		id := a.running.id
		e := newError(http.StatusConflict, codeJobRunning, "another job is running")
		e.jobID = &id
		return e
	}
	return nil
}

func internalError(a *Api, what string, err error) *apiError {
	a.logger.Errorw(what, "error", err)
	return newError(http.StatusInternalServerError, codeInternal, "%s", what)
}

// startJob writes the project files and starts the job. Disk writes happen
// under a.mu, so two requests never touch a project folder at the same time.
func (a *Api) startJob(req *jobRequest) (*job, *apiError) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if e := a.busyErrorLocked(); e != nil {
		return nil, e
	}

	dir := filepath.Join(a.cfg.ProjectsDir, req.project)
	artDir := filepath.Join(dir, "artworks")
	cardsDir := filepath.Join(dir, "cards")
	for _, d := range []string{artDir, cardsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, internalError(a, "could not create the project folder", err)
		}
	}
	decklistFile := req.project + ".csv"
	if req.format == decklist_parser.FormatNames {
		decklistFile = req.project + ".txt"
	}
	if err := writeFileAtomic(filepath.Join(dir, decklistFile), req.decklistData); err != nil {
		return nil, internalError(a, "could not write the decklist", err)
	}
	if err := writeSettings(dir, settingsFromOptions(req.opts)); err != nil {
		return nil, internalError(a, "could not write the project settings", err)
	}
	cardbackName, err := saveCardback(dir, req)
	if err != nil {
		return nil, internalError(a, "could not save the cardback", err)
	}
	return a.launchLocked(req, dir, cardbackName)
}

// launchLocked registers and starts the job of req. The project files are
// already in place; a.mu must be held and the busy check done.
func (a *Api) launchLocked(req *jobRequest, dir, cardbackName string) (*job, *apiError) {
	artDir := filepath.Join(dir, "artworks")
	cardsDir := filepath.Join(dir, "cards")
	opts := req.opts
	var cardbackPath string
	if cardbackName != "" {
		opts.Cardback = &cardbackName
		cardbackPath = filepath.Join(dir, cardbackName)
	}

	id := a.cfg.NewID()
	j := newJob(id, req.project, a.cfg.Now(), a.cfg.Now, opts, dir, cardsDir, req.cards)
	plCfg := pipeline.Config{
		Workers:       opts.Workers,
		ArtworkFolder: artDir,
		OutputFolder:  cardsDir,
		ProjectName:   req.project,
		SkipExisting:  opts.SkipExisting,
		RenderOptions: req.renderOpts,
		BottomLine:    req.bottomLine,
		NoBottomLine:  req.noBottomLine,
		Scryfall:      a.cfg.Scryfall,
		Render:        a.cfg.Render,
	}
	rcfg := runner.Config{
		Pipeline:    plCfg,
		ProjectPath: dir,
		CardBack:    cardbackPath,
		OnResult:    j.onResult,
	}
	j.plCfg = plCfg
	j.csvPath = filepath.Join(dir, req.project+".csv")
	j.cardbackPath = cardbackPath

	if req.format == decklist_parser.FormatNames {
		j.format = string(decklist_parser.FormatNames)
		j.resolving = true
		j.lookupStop = make(chan struct{})
		a.jobs[id] = j
		a.latest[req.project] = j
		a.running = j
		a.logger.Infow("Job started", "job", id, "project", req.project, "cards", len(req.cards), "workers", opts.Workers, "format", "names")
		go a.runNameList(j, req, rcfg)
		return j, nil
	}

	rn, err := runner.New(rcfg, a.logger.With("job", id), req.cards)
	if err != nil {
		return nil, internalError(a, "could not create the render pipeline", err)
	}
	j.rn = rn
	j.csvRows = req.rows
	a.jobs[id] = j
	a.latest[req.project] = j
	a.running = j
	a.logger.Infow("Job started", "job", id, "project", req.project, "cards", len(req.cards), "workers", opts.Workers)

	go func() {
		out := rn.Run(a.baseCtx)
		j.finish(out, a.baseCtx.Err() != nil && len(out.Summary.NotProcessed) > 0)
		a.logger.Infow("Job finished", "job", id, "rendered", out.Summary.Rendered, "skipped", out.Summary.Skipped,
			"failed", len(out.Summary.Failed), "notProcessed", len(out.Summary.NotProcessed), "xmlWritten", out.XMLWritten)
	}()
	return j, nil
}

// runNameList is the body of a name-list job: look up the printings, write the
// resolved CSV, then render like a CSV job.
func (a *Api) runNameList(j *job, req *jobRequest, rcfg runner.Config) {
	logger := a.logger.With("job", j.id)
	res, err := resolver.Resolve(a.baseCtx, a.cfg.Scryfall, logger, req.all, j.lookupStop)
	if err != nil {
		logger.Infow("Job stopped during the printing lookup", "error", err)
		j.abortLookup("stopped before the printings were looked up", true)
		return
	}
	data, rowsAll, err := decklist_parser.WriteResolvedCSV(res.Cards)
	if err == nil {
		err = writeFileAtomic(j.csvPath, data)
	}
	if err != nil {
		logger.Errorw("Could not write the resolved decklist", "error", err)
		j.abortLookup("could not write the resolved decklist", false)
		return
	}

	// Job cards are the filtered rows of the list; map them to the lookup result.
	resolved := make([]common.CardInfo, len(req.allIdx))
	errs := make([]error, len(req.allIdx))
	rows := make([]int, len(req.allIdx))
	var renderable []common.CardInfo
	for i, p := range req.allIdx {
		resolved[i], errs[i], rows[i] = res.Cards[p], res.Errs[p], rowsAll[p]
		if resolved[i] != nil {
			renderable = append(renderable, resolved[i])
		}
	}
	rn, err := runner.New(rcfg, logger, renderable)
	if err != nil {
		logger.Errorw("Could not create the render pipeline", "error", err)
		j.abortLookup("could not create the render pipeline", false)
		return
	}
	j.applyResolution(resolved, errs, rows, rn)

	out := rn.Run(a.baseCtx)
	j.finish(out, a.baseCtx.Err() != nil && len(out.Summary.NotProcessed) > 0)
	logger.Infow("Job finished", "rendered", out.Summary.Rendered, "skipped", out.Summary.Skipped,
		"failed", len(out.Summary.Failed), "notProcessed", len(out.Summary.NotProcessed), "xmlWritten", out.XMLWritten)
}

// saveCardback stores an uploaded cardback or finds the one of an earlier run.
// It returns the file name in the project folder, or "" for none.
func saveCardback(dir string, req *jobRequest) (string, error) {
	if req.cardback != nil {
		name := "cardback" + req.cardbackExt
		if err := writeFileAtomic(filepath.Join(dir, name), req.cardback); err != nil {
			return "", err
		}
		other := "cardback.png"
		if req.cardbackExt == ".png" {
			other = "cardback.jpg"
		}
		if err := os.Remove(filepath.Join(dir, other)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("remove old cardback: %w", err)
		}
		return name, nil
	}
	for _, name := range []string{"cardback.png", "cardback.jpg"} {
		if fileExists(filepath.Join(dir, name)) {
			return name, nil
		}
	}
	return "", nil
}

// writeFileAtomic writes data to a temp file in the same folder and renames it.
func writeFileAtomic(path string, data []byte) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	name := tmp.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(name) // best-effort cleanup; err is returned
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close() // the write error is the one to report
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", path, err)
	}
	if err = os.Chmod(name, 0o644); err != nil {
		return fmt.Errorf("chmod %s: %w", path, err)
	}
	if err = os.Rename(name, path); err != nil {
		return fmt.Errorf("rename to %s: %w", path, err)
	}
	return nil
}

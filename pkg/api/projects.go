package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/go-chi/chi/v5"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/render"
)

const settingsFileName = "settings.json"

// projectJSON is the Project type of docs/api.md.
type projectJSON struct {
	Name       string `json:"name"`
	ModifiedAt string `json:"modifiedAt"`
}

// settingsFile is <project>/settings.json: the render options of a web run.
type settingsFile struct {
	DarkTextOnWhite bool    `json:"darkTextOnWhite"`
	ModernTap       bool    `json:"modernTap"`
	ArtistLine      bool    `json:"artistLine"`
	BottomText      *string `json:"bottomText"` // nil: no bottom line
	Workers         int     `json:"workers"`
}

func settingsFromOptions(o optionsJSON) settingsFile {
	return settingsFile{
		DarkTextOnWhite: o.DarkTextOnWhite,
		ModernTap:       o.ModernTap,
		ArtistLine:      o.ArtistLine,
		BottomText:      o.BottomText,
		Workers:         o.Workers,
	}
}

func writeSettings(dir string, s settingsFile) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	if err := writeFileAtomic(filepath.Join(dir, settingsFileName), append(data, '\n')); err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	return nil
}

// parseSettings reads settings.json leniently: a key that is missing (or
// invalid) keeps its default. bad reports content that is not a JSON object.
func parseSettings(data []byte, defaultWorkers int) (s settingsFile, bad bool) {
	def := render.DefaultBottomLine
	s = settingsFile{BottomText: &def, Workers: defaultWorkers}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil || raw == nil {
		return s, true
	}
	if v, ok := raw["darkTextOnWhite"]; ok {
		var b bool
		if json.Unmarshal(v, &b) == nil {
			s.DarkTextOnWhite = b
		}
	}
	if v, ok := raw["modernTap"]; ok {
		var b bool
		if json.Unmarshal(v, &b) == nil {
			s.ModernTap = b
		}
	}
	if v, ok := raw["artistLine"]; ok {
		var b bool
		if json.Unmarshal(v, &b) == nil {
			s.ArtistLine = b
		}
	}
	if v, ok := raw["bottomText"]; ok {
		var t *string
		if json.Unmarshal(v, &t) == nil {
			s.BottomText = t
		}
	}
	if v, ok := raw["workers"]; ok {
		var n int
		if json.Unmarshal(v, &n) == nil && n >= 1 && n <= MaxWorkers {
			s.Workers = n
		}
	}
	return s, false
}

func (a *Api) readSettings(dir string) settingsFile {
	data, err := os.ReadFile(filepath.Join(dir, settingsFileName))
	if errors.Is(err, os.ErrNotExist) {
		s, _ := parseSettings([]byte("{}"), a.cfg.DefaultWorkers)
		return s
	}
	if err != nil {
		a.logger.Warnw("Could not read the project settings, using defaults", "dir", dir, "error", err)
		s, _ := parseSettings([]byte("{}"), a.cfg.DefaultWorkers)
		return s
	}
	s, bad := parseSettings(data, a.cfg.DefaultWorkers)
	if bad {
		a.logger.Warnw("Project settings are not valid JSON, using defaults", "dir", dir)
		s, _ = parseSettings([]byte("{}"), a.cfg.DefaultWorkers)
	}
	return s
}

// isListableName reports whether name is what GET /api/projects could list,
// judged by the name alone.
func isListableName(name string) bool {
	return !common.IsFallbackProjectName(name) && common.SanitizeProjectName(name) == name
}

// projectModTime returns the modification time of <dir>/<name>.csv (and the
// XML, if newer). ok is false when the project is not openable.
func projectModTime(projectsDir, name string) (t time.Time, ok bool) {
	dir := filepath.Join(projectsDir, name)
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return time.Time{}, false
	}
	csv, err := os.Stat(filepath.Join(dir, name+".csv"))
	if err != nil || !csv.Mode().IsRegular() {
		return time.Time{}, false
	}
	t = csv.ModTime()
	if x, err := os.Stat(filepath.Join(dir, name+".xml")); err == nil && x.ModTime().After(t) {
		t = x.ModTime()
	}
	return t.UTC(), true
}

func (a *Api) handleListProjects(w http.ResponseWriter, _ *http.Request) {
	entries, err := os.ReadDir(a.cfg.ProjectsDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		writeAPIError(w, internalError(a, "could not read the projects folder", err))
		return
	}
	type item struct {
		name string
		mod  time.Time
	}
	var items []item
	for _, en := range entries {
		// Type() comes from the directory entry: a symlink is not a directory here.
		if !en.Type().IsDir() || !isListableName(en.Name()) {
			continue
		}
		if mod, ok := projectModTime(a.cfg.ProjectsDir, en.Name()); ok {
			items = append(items, item{en.Name(), mod})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if !items[i].mod.Equal(items[j].mod) {
			return items[i].mod.After(items[j].mod)
		}
		return items[i].name < items[j].name
	})
	out := make([]projectJSON, 0, len(items))
	for _, it := range items {
		out = append(out, projectJSON{Name: it.name, ModifiedAt: it.mod.Format(time.RFC3339)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": out})
}

func (a *Api) handleOpenProject(w http.ResponseWriter, r *http.Request) {
	if e := a.busyError(); e != nil {
		writeAPIError(w, e)
		return
	}
	name := chi.URLParam(r, "name")
	notFound := newError(http.StatusNotFound, codeNotFound, "project not found")
	if !isListableName(name) {
		writeAPIError(w, notFound)
		return
	}
	if a.beforeOpenLock != nil {
		a.beforeOpenLock() // test hook: another request may run here
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if e := a.busyErrorLocked(); e != nil {
		writeAPIError(w, e)
		return
	}
	// Everything below, reads included, runs under a.mu: job starts hold it
	// while they write the project, and card edits hold a.editing (busy above).
	if _, ok := projectModTime(a.cfg.ProjectsDir, name); !ok {
		writeAPIError(w, notFound)
		return
	}
	dir := filepath.Join(a.cfg.ProjectsDir, name)

	f, err := os.Open(filepath.Join(dir, name+".csv"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeAPIError(w, notFound)
			return
		}
		writeAPIError(w, internalError(a, "could not read the decklist", err))
		return
	}
	data, apiErr := readLimited(f, maxDecklistBytes, "decklist")
	if closeErr := f.Close(); closeErr != nil && apiErr == nil {
		a.logger.Warnw("Could not close the decklist", "project", name, "error", closeErr)
	}
	if apiErr != nil {
		if apiErr.status == http.StatusBadRequest { // a read error, not a size problem
			apiErr = internalError(a, "could not read the decklist", errors.New(apiErr.message))
		}
		writeAPIError(w, apiErr)
		return
	}
	cards, format, err := decklist_parser.ParseAuto("", data)
	switch {
	case err != nil:
		writeAPIError(w, newError(http.StatusBadRequest, codeInvalidDecklist, "%s", oneLine(err)))
		return
	case format != decklist_parser.FormatCSV:
		writeAPIError(w, newError(http.StatusBadRequest, codeInvalidDecklist, "%s.csv is not a 4-column CSV", name))
		return
	case len(cards) == 0:
		writeAPIError(w, newError(http.StatusBadRequest, codeInvalidDecklist, "decklist has no card rows"))
		return
	}

	s := a.readSettings(dir)
	req := &jobRequest{
		project: name,
		cards:   cards,
		all:     cards,
		rows:    decklist_parser.RowIndexes(cards, cards),
		format:  format,
	}
	o := &req.opts
	o.SkipExisting = true
	o.Workers = s.Workers
	req.setRenderOptions(s.DarkTextOnWhite, s.ModernTap, s.ArtistLine, s.BottomText)

	// Only the two output folders may be created; nothing else is written.
	for _, d := range []string{"artworks", "cards"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			writeAPIError(w, internalError(a, "could not create the project folder", err))
			return
		}
	}
	cardbackName, err := saveCardback(dir, req) // nothing uploaded: finds the existing file
	if err != nil {
		writeAPIError(w, internalError(a, "could not find the cardback", err))
		return
	}
	j, apiErr := a.launchLocked(req, dir, cardbackName)
	if apiErr != nil {
		writeAPIError(w, apiErr)
		return
	}
	w.Header().Set("Location", "/api/jobs/"+j.id)
	writeJSON(w, http.StatusAccepted, j.view())
}

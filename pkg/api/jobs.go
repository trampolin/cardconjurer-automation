package api

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/pipeline"
	"cardconjurer-automation/pkg/report"
	"cardconjurer-automation/pkg/runner"
)

// Job states.
const (
	stateRunning  = "running"
	stateStopping = "stopping"
	stateDone     = "done"
)

const statusPending = "pending"

// JSON types of docs/api.md. Optional values are pointers without omitempty,
// so they are always present (null).

type optionsJSON struct {
	SkipExisting    bool    `json:"skipExisting"`
	DarkTextOnWhite bool    `json:"darkTextOnWhite"`
	ModernTap       bool    `json:"modernTap"`
	ArtistLine      bool    `json:"artistLine"`
	BottomText      *string `json:"bottomText"`
	CardsFilter     string  `json:"cardsFilter"`
	Workers         int     `json:"workers"`
	Cardback        *string `json:"cardback"`
}

type summaryJSON struct {
	Rendered     int `json:"rendered"`
	Skipped      int `json:"skipped"`
	Failed       int `json:"failed"`
	NotProcessed int `json:"notProcessed"`
	Pending      int `json:"pending"`
}

type xmlJSON struct {
	Written bool    `json:"written"`
	URL     *string `json:"url"`
	Error   *string `json:"error"`
}

type cardJSON struct {
	Index            int     `json:"index"`
	Name             string  `json:"name"`
	Set              *string `json:"set"`
	CollectorNumber  *string `json:"collectorNumber"`
	Count            int     `json:"count"`
	Status           string  `json:"status"`
	Error            *string `json:"error"`
	ImageURL         *string `json:"imageUrl"`
	ThumbnailURL     *string `json:"thumbnailUrl"`
	BackName         *string `json:"backName"`
	BackImageURL     *string `json:"backImageUrl"`
	BackThumbnailURL *string `json:"backThumbnailUrl"`
}

// strOrNil is the JSON form of an optional string: null when empty.
func strOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

type jobJSON struct {
	ID             string      `json:"id"`
	Project        string      `json:"project"`
	State          string      `json:"state"`
	CreatedAt      string      `json:"createdAt"`
	FinishedAt     *string     `json:"finishedAt"`
	Options        optionsJSON `json:"options"`
	Total          int         `json:"total"`
	Summary        summaryJSON `json:"summary"`
	Interrupted    bool        `json:"interrupted"`
	DecklistFormat string      `json:"decklistFormat"`
	Resolving      bool        `json:"resolving"`
	XML            xmlJSON     `json:"xml"`
	Cards          []cardJSON  `json:"cards"`
}

type cardEventJSON struct {
	Card    cardJSON    `json:"card"`
	Summary summaryJSON `json:"summary"`
	State   string      `json:"state"`
}

type cardEntry struct {
	info     common.CardInfo
	status   string
	err      string // empty = null
	hasBack  bool   // available card with a back face image
	backName string // Scryfall back face name, source of the back file name
	ver      int    // > 0 after a card edit: the ?v=<n> of the image URLs
}

// event is one queued SSE message.
type event struct {
	payload []byte // complete wire format of the event
	final   bool   // the done event: the stream ends after it
}

// subscriber is the queue of one SSE connection. push never blocks, so a slow
// client cannot hold up the pipeline or other subscribers; the queue is bounded
// by the number of events of a job (one per card plus done).
type subscriber struct {
	mu     sync.Mutex
	queue  []event
	notify chan struct{}
}

func newSubscriber() *subscriber { return &subscriber{notify: make(chan struct{}, 1)} }

func (s *subscriber) push(e event) {
	s.mu.Lock()
	s.queue = append(s.queue, e)
	s.mu.Unlock()
	select {
	case s.notify <- struct{}{}:
	default: // a wake-up is already pending
	}
}

func (s *subscriber) drain() []event {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := s.queue
	s.queue = nil
	return q
}

// job is one run. Immutable fields are set before it is shared; the rest is
// guarded by mu.
type job struct {
	id        string
	project   string
	createdAt time.Time
	opts      optionsJSON
	dir       string // project folder
	cardsDir  string
	total     int
	rn        *runner.Runner
	now       func() time.Time
	done      chan struct{} // closed when the job is finished

	// Set by startJob before the job is shared; used by card edits.
	plCfg        pipeline.Config // configuration of the run (options, folders, source)
	csvPath      string          // <project>/<project>.csv
	csvRows      []int           // data row of each card in the CSV
	cardbackPath string          // common cardback of the XML order, "" for none

	mu          sync.Mutex
	editSeq     int // last ?v= handed out
	state       string
	format      string // decklist_parser.Format: "csv" or "names"
	resolving   bool   // name list: the printings are being looked up
	lookupStop  chan struct{}
	stopOnce    sync.Once
	finishedAt  *time.Time
	cards       []cardEntry
	index       map[common.CardInfo]int
	interrupted bool
	xmlWritten  bool
	xmlPath     string
	xmlErr      string
	subs        map[*subscriber]struct{}
}

func newJob(id, project string, created time.Time, now func() time.Time, opts optionsJSON, dir, cardsDir string, cards []common.CardInfo) *job {
	j := &job{
		id: id, project: project, createdAt: created, now: now, opts: opts,
		dir: dir, cardsDir: cardsDir, total: len(cards),
		done:   make(chan struct{}),
		state:  stateRunning,
		format: string(decklist_parser.FormatCSV),
		cards:  make([]cardEntry, len(cards)),
		index:  make(map[common.CardInfo]int, len(cards)),
		subs:   make(map[*subscriber]struct{}),
	}
	for i, c := range cards {
		j.cards[i] = cardEntry{info: c, status: statusPending}
		if _, dup := j.index[c]; !dup {
			j.index[c] = i
		}
	}
	return j
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// oneLine collapses an error message to one line.
func oneLine(err error) string {
	parts := strings.FieldsFunc(err.Error(), func(r rune) bool { return r == '\n' || r == '\r' })
	var kept []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			kept = append(kept, p)
		}
	}
	if len(kept) == 0 {
		return "unknown error"
	}
	return strings.Join(kept, "; ")
}

func (j *job) cardLocked(i int) cardJSON {
	e := j.cards[i]
	// Name is the decklist name ("Front // Back"), not GetFullName, which adds the printing.
	name := e.info.GetNameFront()
	if b := e.info.GetNameBack(); b != "" {
		name += " // " + b
	}
	c := cardJSON{
		Index: i, Name: name, Set: strOrNil(e.info.GetSet()),
		CollectorNumber: strOrNil(e.info.GetCollectorNumber()), Count: e.info.GetCount(), Status: e.status,
	}
	if e.err != "" {
		msg := e.err
		c.Error = &msg
	}
	if e.status == string(report.StatusRendered) || e.status == string(report.StatusSkipped) {
		q := ""
		if e.ver > 0 {
			q = fmt.Sprintf("?v=%d", e.ver)
		}
		img := fmt.Sprintf("/api/jobs/%s/cards/%d/image%s", j.id, i, q)
		thumb := fmt.Sprintf("/api/jobs/%s/cards/%d/thumbnail%s", j.id, i, q)
		c.ImageURL, c.ThumbnailURL = &img, &thumb
		if e.hasBack {
			name := e.backName
			if name == "" {
				name = e.info.GetNameBack()
			}
			bimg := fmt.Sprintf("/api/jobs/%s/cards/%d/back/image%s", j.id, i, q)
			bthumb := fmt.Sprintf("/api/jobs/%s/cards/%d/back/thumbnail%s", j.id, i, q)
			c.BackName, c.BackImageURL, c.BackThumbnailURL = &name, &bimg, &bthumb
		}
	}
	return c
}

func (j *job) summaryLocked() summaryJSON {
	var s summaryJSON
	for _, c := range j.cards {
		switch report.Status(c.status) {
		case report.StatusRendered:
			s.Rendered++
		case report.StatusSkipped:
			s.Skipped++
		case report.StatusFailed:
			s.Failed++
		case report.StatusNotProcessed:
			s.NotProcessed++
		default:
			s.Pending++
		}
	}
	return s
}

func (j *job) viewLocked() jobJSON {
	v := jobJSON{
		ID: j.id, Project: j.project, State: j.state, CreatedAt: formatTime(j.createdAt),
		Options: j.opts, Total: j.total, Summary: j.summaryLocked(), Interrupted: j.interrupted,
		DecklistFormat: j.format, Resolving: j.resolving,
		Cards: make([]cardJSON, len(j.cards)),
	}
	if j.finishedAt != nil {
		s := formatTime(*j.finishedAt)
		v.FinishedAt = &s
	}
	for i := range j.cards {
		v.Cards[i] = j.cardLocked(i)
	}
	v.XML.Written = j.state == stateDone && j.xmlWritten
	if v.XML.Written {
		u := fmt.Sprintf("/api/jobs/%s/order.xml", j.id)
		v.XML.URL = &u
	}
	if j.xmlErr != "" {
		msg := j.xmlErr
		v.XML.Error = &msg
	}
	return v
}

func (j *job) view() jobJSON {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.viewLocked()
}

func (j *job) isActive() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.state != stateDone
}

// sseEvent builds the wire format of one event. data must be single-line JSON.
func sseEvent(name string, data []byte) []byte {
	out := make([]byte, 0, len(data)+len(name)+16)
	out = append(out, "event: "...)
	out = append(out, name...)
	out = append(out, "\ndata: "...)
	out = append(out, data...)
	out = append(out, "\n\n"...)
	return out
}

func (j *job) publishLocked(e event) {
	for s := range j.subs {
		s.push(e)
	}
}

// onResult records the final status of a card and tells the subscribers. It is
// called from the runner's single result goroutine.
func (j *job) onResult(r report.Result) {
	j.mu.Lock()
	defer j.mu.Unlock()
	i, ok := j.index[r.Card]
	if !ok {
		return
	}
	e := &j.cards[i]
	e.status = string(r.Status)
	e.hasBack = r.Available() && r.HasBack
	e.backName = ""
	if e.hasBack {
		e.backName = r.BackName
	}
	e.err = ""
	if r.Err != nil && (r.Status == report.StatusFailed || r.Status == report.StatusNotProcessed) {
		e.err = oneLine(r.Err)
	}
	data, err := json.Marshal(cardEventJSON{Card: j.cardLocked(i), Summary: j.summaryLocked(), State: j.state})
	if err != nil {
		return // plain structs; cannot happen
	}
	j.publishLocked(event{payload: sseEvent("card", data)})
}

// finish marks the job done after the XML step and sends the done event.
func (j *job) finish(out runner.Outcome, hardStopped bool) {
	j.mu.Lock()
	now := j.now()
	j.state = stateDone
	j.resolving = false
	j.finishedAt = &now
	if hardStopped {
		j.interrupted = true
	}
	j.xmlWritten = out.XMLWritten && out.XMLErr == nil
	j.xmlPath = out.XMLPath
	if out.XMLErr != nil {
		j.xmlErr = oneLine(out.XMLErr)
	}
	if data, err := json.Marshal(j.viewLocked()); err == nil {
		j.publishLocked(event{payload: sseEvent("done", data), final: true})
	}
	j.subs = make(map[*subscriber]struct{})
	j.mu.Unlock()
	close(j.done)
}

// requestStop starts a graceful stop. It returns false if the job is done.
func (j *job) requestStop() (jobJSON, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.state == stateDone {
		return jobJSON{}, false
	}
	j.state = stateStopping
	j.interrupted = true
	if j.rn != nil {
		j.rn.Stop()
	}
	if j.lookupStop != nil {
		j.stopOnce.Do(func() { close(j.lookupStop) })
	}
	return j.viewLocked(), true
}

// abortLookup ends a name-list job whose lookup did not finish (stop, shutdown
// or an error): every card without a final status becomes not_processed with
// the reason, then the job is finished without an XML order.
func (j *job) abortLookup(reason string, interrupted bool) {
	j.mu.Lock()
	for i := range j.cards {
		e := &j.cards[i]
		if report.Status(e.status) == report.StatusRendered || report.Status(e.status) == report.StatusSkipped ||
			report.Status(e.status) == report.StatusFailed || report.Status(e.status) == report.StatusNotProcessed {
			continue
		}
		e.status = string(report.StatusNotProcessed)
		e.err = reason
	}
	j.mu.Unlock()
	j.finish(runner.Outcome{}, interrupted)
}

// applyResolution stores the outcome of the lookup: looked-up cards get their
// printing and Scryfall's name, cards that were not found fail. resolved and
// errs are parallel to the job's cards. Then the job stops resolving and the
// subscribers get the resolved event. rn is the runner for the cards that can
// be rendered; it is stopped at once if a stop arrived in the meantime.
func (j *job) applyResolution(resolved []common.CardInfo, errs []error, rows []int, rn *runner.Runner) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.index = make(map[common.CardInfo]int, len(resolved))
	for i := range j.cards {
		e := &j.cards[i]
		if resolved[i] == nil {
			e.status = string(report.StatusFailed)
			e.err = oneLine(errs[i])
		} else {
			e.info = resolved[i]
		}
		if _, dup := j.index[e.info]; !dup {
			j.index[e.info] = i
		}
	}
	j.csvRows = rows
	j.rn = rn
	j.resolving = false
	if j.state == stateStopping {
		rn.Stop()
	}
	if data, err := json.Marshal(j.viewLocked()); err == nil {
		j.publishLocked(event{payload: sseEvent("resolved", data)})
	}
}

// subscribe returns the snapshot event and, for a running job, a subscriber
// that receives every later event. For a finished job sub is nil and done is
// the done event. Snapshot and registration are atomic, so no event is lost
// or duplicated.
func (j *job) subscribe() (snapshot []byte, sub *subscriber, done []byte) {
	j.mu.Lock()
	defer j.mu.Unlock()
	data, err := json.Marshal(j.viewLocked())
	if err != nil {
		data = []byte("{}")
	}
	snapshot = sseEvent("snapshot", data)
	if j.state == stateDone {
		return snapshot, nil, sseEvent("done", data)
	}
	sub = newSubscriber()
	j.subs[sub] = struct{}{}
	return snapshot, sub, nil
}

func (j *job) unsubscribe(s *subscriber) {
	j.mu.Lock()
	delete(j.subs, s)
	j.mu.Unlock()
}

// cardPath returns the rendered PNG path of card i if the card is available:
// the front, or with back the back face (only for cards with a back). The index
// is the only input; no path comes from the request.
func (j *job) cardPath(i int, back bool) (string, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if i < 0 || i >= len(j.cards) {
		return "", false
	}
	e := j.cards[i]
	if e.status != string(report.StatusRendered) && e.status != string(report.StatusSkipped) {
		return "", false
	}
	if back {
		if !e.hasBack {
			return "", false
		}
		return filepath.Join(j.cardsDir, common.CardFileNameBackFace(j.project, e.info, e.backName)), true
	}
	return filepath.Join(j.cardsDir, common.CardFileName(j.project, e.info)), true
}

// orderPath returns the XML order path if this job wrote one.
func (j *job) orderPath() (string, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.state != stateDone || !j.xmlWritten {
		return "", false
	}
	return j.xmlPath, true
}

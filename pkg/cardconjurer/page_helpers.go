package cardconjurer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
	"go.uber.org/zap"
)

// ErrPrintingNotFound is returned when the requested set/collector number is not in
// CardConjurer's import dropdown.
var ErrPrintingNotFound = errors.New("requested printing not found in import dropdown")

// importOption is one entry of the #import-index dropdown.
type importOption struct {
	Text  string
	Value string
}

// optionTextRe matches the printing suffix CardConjurer appends when "Import all
// prints" is checked: "<name> (<SET> #<collector>)".
var optionTextRe = regexp.MustCompile(`\(\s*([^()#\s]+)\s*#\s*([^()\s]+)\s*\)\s*$`)

// parsePrinting extracts the set code and collector number from an option text.
func parsePrinting(text string) (set, collector string, ok bool) {
	m := optionTextRe.FindStringSubmatch(strings.TrimSpace(text))
	if m == nil {
		return "", "", false
	}
	return strings.ToLower(m[1]), strings.ToLower(m[2]), true
}

// normalizeCollector lowercases a collector number and removes leading zeros
// from its leading digit run ("07" -> "7", "007a" -> "7a", "00" -> "0").
// Values that start with a letter ("snc-051") are unchanged.
func normalizeCollector(c string) string {
	c = strings.ToLower(strings.TrimSpace(c))
	i := 0
	for i < len(c) && c[i] >= '0' && c[i] <= '9' {
		i++
	}
	if i == 0 {
		return c
	}
	digits := strings.TrimLeft(c[:i], "0")
	if digits == "" {
		digits = "0"
	}
	return digits + c[i:]
}

// resolvedPrinting is the outcome of matching a CSV set/collector number
// against the dropdown options.
type resolvedPrinting struct {
	Options   []importOption // all options of the printing (several for a DFC)
	Collector string         // effective (lowercased) collector string as shown by the page
	Fallback  bool           // true if matched only after removing leading zeros
}

// resolvePrinting finds the options of the requested printing. An exact
// case-insensitive set+collector match wins. Otherwise collectors are compared
// with leading zeros removed, which is accepted only if exactly one distinct
// collector string of that set matches; several are ambiguous. Failures wrap
// ErrPrintingNotFound.
func resolvePrinting(options []importOption, set, collector string) (resolvedPrinting, error) {
	set = strings.ToLower(strings.TrimSpace(set))
	collector = strings.ToLower(strings.TrimSpace(collector))
	var exact, loose []importOption
	distinct := map[string]bool{}
	var distinctOrder []string
	want := normalizeCollector(collector)
	for _, o := range options {
		s, c, ok := parsePrinting(o.Text)
		if !ok || s != set || collector == "" {
			continue
		}
		if c == collector {
			exact = append(exact, o)
		}
		if normalizeCollector(c) == want {
			loose = append(loose, o)
			if !distinct[c] {
				distinct[c] = true
				distinctOrder = append(distinctOrder, c)
			}
		}
	}
	if len(exact) > 0 {
		return resolvedPrinting{Options: exact, Collector: collector}, nil
	}
	switch len(distinctOrder) {
	case 0:
		return resolvedPrinting{}, fmt.Errorf("%w: %s #%s (available: %s)", ErrPrintingNotFound,
			strings.ToUpper(set), collector, describePrintings(options, 5))
	case 1:
		return resolvedPrinting{Options: loose, Collector: distinctOrder[0], Fallback: true}, nil
	}
	return resolvedPrinting{}, fmt.Errorf("%w: %s #%s is ambiguous without leading zeros, candidates: %s",
		ErrPrintingNotFound, strings.ToUpper(set), collector, strings.Join(distinctOrder, ", "))
}

// ErrNoSearchResults is returned when an import search completed without any
// result.
var ErrNoSearchResults = errors.New("no search results")

// findPrinting finds the options of the requested printing. It runs the
// narrowed search (set + collector) first and the plain search if the narrowed
// one has no results or none of its options resolves to the printing. Narrowing
// is skipped when it would not differ from the plain text. source is "narrowed"
// or "plain". A search error (e.g. context cancellation) is returned at once,
// without fallback. If every attempt fails the error wraps each attempt's
// reason (ErrNoSearchResults and/or ErrPrintingNotFound).
func findPrinting(log *zap.SugaredLogger, search func(text string) ([]importOption, error),
	front, back, set, collector string) (options []importOption, resolved resolvedPrinting, source string, err error) {
	plain := importSearchText(front, back, set, collector, false)
	type attempt struct{ source, text string }
	attempts := []attempt{{"plain", plain}}
	if narrowed := importSearchText(front, back, set, collector, true); narrowed != plain {
		attempts = []attempt{{"narrowed", narrowed}, {"plain", plain}}
	}
	var failures []error
	for _, a := range attempts {
		opts, serr := search(a.text)
		if serr != nil {
			return nil, resolvedPrinting{}, "", fmt.Errorf("%s search %q: %w", a.source, a.text, serr)
		}
		var rerr error
		if len(opts) == 0 {
			rerr = fmt.Errorf("%w for %q", ErrNoSearchResults, a.text)
		} else {
			var r resolvedPrinting
			if r, rerr = resolvePrinting(opts, set, collector); rerr == nil {
				return opts, r, a.source, nil
			}
		}
		log.Infow("Printing not found by search", "search", a.source, "reason", rerr)
		failures = append(failures, fmt.Errorf("%s search: %w", a.source, rerr))
	}
	if len(failures) == 1 {
		return nil, resolvedPrinting{}, "", failures[0]
	}
	return nil, resolvedPrinting{}, "", fmt.Errorf("%w; %w", failures[0], failures[1])
}

// firstPrintingOption returns the first option of the requested printing,
// resolved like resolvePrinting (exact, then unique leading-zero match).
func firstPrintingOption(options []importOption, set, collector string) (importOption, bool) {
	r, err := resolvePrinting(options, set, collector)
	if err != nil || len(r.Options) == 0 {
		return importOption{}, false
	}
	return r.Options[0], true
}

// escapeSearchPart percent-encodes the characters that would break or alter
// CardConjurer's unencoded Scryfall URL (%, &, #, +). Spaces stay as they are;
// the page turns them into "_".
func escapeSearchPart(s string) string {
	return strings.NewReplacer("%", "%25", "&", "%26", "#", "%23", "+", "%2B").Replace(s)
}

// importSearchText is the text typed into #import-name. With narrow it appends
// Scryfall terms "set:<set> cn:<collector>" (joined with a literal %20, which the
// page passes on as a space), so only the requested printing is returned.
// Without narrow (or if set or collector is empty) it is the plain escaped name.
func importSearchText(front, back, set, collector string, narrow bool) string {
	text := escapeSearchPart(importSearchName(front, back))
	set = strings.ToLower(strings.TrimSpace(set))
	collector = strings.TrimSpace(collector)
	if !narrow || set == "" || collector == "" {
		return text
	}
	return text + "%20set:" + escapeSearchPart(set) + "%20cn:" + escapeSearchPart(collector)
}

// importSearchName is the card name searched for. CardConjurer searches
// Scryfall by name substring and only uses the first page of results, so a
// common name ("Island") can push the printing off the page; importSearchText
// therefore narrows the search to the printing. For cards with
// a back face name the full "<front> // <back>" name is searched; its options
// still list one entry per face.
func importSearchName(front, back string) string {
	if strings.TrimSpace(back) == "" {
		return front
	}
	return front + " // " + back
}

// optionName returns the card name part of an option text, i.e. the text before
// the trailing "(<SET> #<collector>)". If the text has no printing suffix the
// whole trimmed text is returned.
func optionName(text string) string {
	t := strings.TrimSpace(text)
	if loc := optionTextRe.FindStringIndex(t); loc != nil {
		return strings.TrimSpace(t[:loc[0]])
	}
	return t
}

// optionNameMatchesFace reports whether an option name denotes the face: the
// name equals the face name, or CardConjurer decorated it as
// "<face> (<other>)" or "<other> (<face>)" (printed_name / flavor_name).
func optionNameMatchesFace(name, face string) bool {
	n := strings.ToLower(strings.Join(strings.Fields(name), " "))
	f := strings.ToLower(strings.Join(strings.Fields(face), " "))
	if f == "" {
		return false
	}
	return n == f || strings.HasPrefix(n, f+" (") || strings.HasSuffix(n, "("+f+")")
}

// selectFaceOption picks the #import-index option for one face of a printing.
// CardConjurer creates one option per card face, so a double-faced card has two
// options with the same "(SET #num)". Among the options of the requested
// printing it prefers the one whose name matches the face. Without a name match
// the front falls back to the first option of the printing (single-faced cards)
// and the back to the second one, but only if exactly two options match the
// printing; otherwise an error lists what is available. ErrPrintingNotFound is
// returned when no option has the printing.
func selectFaceOption(options []importOption, set, collector, faceName string, back bool) (string, error) {
	res, err := resolvePrinting(options, set, collector)
	if err != nil {
		return "", err
	}
	matches := res.Options
	set = strings.ToLower(strings.TrimSpace(set))
	collector = res.Collector
	var named []importOption
	for _, o := range matches {
		if optionNameMatchesFace(optionName(o.Text), faceName) {
			named = append(named, o)
		}
	}
	switch {
	case len(named) > 0 && !back:
		return named[0].Value, nil
	case len(named) == 1:
		return named[0].Value, nil
	case len(named) > 1:
		// Several options carry the wanted name (identical face names): the
		// back is the later one.
		return named[1].Value, nil
	}
	if !back {
		return matches[0].Value, nil
	}
	if len(matches) == 2 {
		return matches[1].Value, nil
	}
	return "", fmt.Errorf("back face %q of %s #%s: cannot choose among %d options: %s",
		faceName, strings.ToUpper(set), collector, len(matches), describePrintings(matches, 5))
}

// importLayoutJS evaluates to the Scryfall layout of the scryfallCard entry the
// option with the given value points to, or "" if it cannot be read.
// scryfallCard may be a top-level `let`, so it is read defensively.
func importLayoutJS(value string) string {
	return fmt.Sprintf(`(() => {
	const cards = typeof scryfallCard !== 'undefined' ? scryfallCard : undefined;
	if (!Array.isArray(cards)) { return ''; }
	const c = cards[Number(%s)];
	return (c && typeof c.layout === 'string') ? c.layout : '';
})()`, jsString(value))
}

// describePrintings lists up to limit available printings for error messages.
// limit <= 0 lists no names, only the count.
func describePrintings(options []importOption, limit int) string {
	if len(options) == 0 {
		return "none"
	}
	if limit <= 0 {
		return fmt.Sprintf("%d available", len(options))
	}
	var out []string
	for _, o := range options {
		if len(out) == limit {
			break
		}
		out = append(out, strings.Join(strings.Fields(o.Text), " "))
	}
	s := strings.Join(out, "; ")
	if len(options) > limit {
		s += fmt.Sprintf("; ... (%d more)", len(options)-limit)
	}
	return s
}

// jsString returns s as a JavaScript string literal (JSON is a valid JS subset,
// unlike Go's %q escapes such as \a, \v or \U0001xxxx).
func jsString(s string) string {
	b, err := json.Marshal(s)
	if err != nil { // cannot happen for a string
		return `""`
	}
	return string(b)
}

// selectImportOptionJS selects the option with the given value and dispatches a
// bubbling "change" event, which runs the select's inline onchange="changeCardIndex();"
// handler. Setting .value alone does not fire that handler.
func selectImportOptionJS(value string) string {
	lit := jsString(value)
	return fmt.Sprintf(`(() => {
	const s = document.querySelector('#import-index');
	if (!s) { return false; }
	s.value = %s;
	if (s.value !== %s) { return false; }
	s.dispatchEvent(new Event('change', { bubbles: true }));
	return true;
})()`, lit, lit)
}

// requireImportChange decides whether the canvas must change after selecting the
// option with value `want` while `current` was selected. Re-selecting the shown
// printing may legitimately leave the canvas unchanged.
func requireImportChange(current, want string) bool {
	return current != want
}

// Canvas fingerprinting. #previewCanvas (about 5.6 MP) is drawn scaled into a 64x90
// offscreen canvas and the pixels are hashed with FNV-1a, all inside the page. Only
// the hash string is ever returned to Go; no image data crosses the wire.
// Accepted risk: a change smaller than the downscale can hash identically. Margin,
// artwork and printing changes are large, so a miss is unlikely.
const canvasFingerprintExpr = `(() => {
		const c = document.getElementById('previewCanvas');
		if (!c || !c.width || !c.height) { return ''; }
		const o = document.createElement('canvas');
		o.width = 64; o.height = 90;
		const x = o.getContext('2d');
		x.imageSmoothingEnabled = true;
		x.imageSmoothingQuality = 'high';
		x.drawImage(c, 0, 0, 64, 90);
		const d = x.getImageData(0, 0, 64, 90).data;
		let h = 2166136261;
		for (let i = 0; i < d.length; i++) { h ^= d[i]; h = Math.imul(h, 16777619) >>> 0; }
		return String(h);
	})()`

const (
	canvasQuietPeriod = 750 * time.Millisecond
	canvasPollEvery   = 250 * time.Millisecond
	// canvasStableTimeout bounds waiting for the canvas to stop changing.
	canvasStableTimeout = 20 * time.Second
	// canvasSoftChangeTimeout is how long to look for a redraw when a change is
	// not required (same printing re-selected) before falling back to stability.
	canvasSoftChangeTimeout = 3 * time.Second

	canvasSnapshotJS = `(() => { const f = ` + canvasFingerprintExpr + `; if (f === '') { return false; } window.__ccBefore = f; return true; })()`
	canvasChangedJS  = `(() => { const f = ` + canvasFingerprintExpr + `; return f !== '' && typeof window.__ccBefore === 'string' && f !== window.__ccBefore; })()`
	canvasResetJS    = `(() => { window.__ccLast = null; window.__ccSince = 0; return true; })()`
	canvasCleanupJS  = `(() => { delete window.__ccBefore; delete window.__ccLast; delete window.__ccSince; return true; })()`
)

// canvasStableScript builds the poll script that is true once the canvas
// fingerprint has been unchanged for quiet AND CardConjurer's art image has
// finished loading. creator-23.js keeps the artwork in the global `art` Image;
// uploadArt() sets art.src synchronously (called from changeCardIndex, line ~3849
// `uploadArt(cardToImport.image_uris.art_crop, 'autoFit')`), so art.complete is
// false until the Scryfall art arrives, however late. `art` is read through
// typeof, not window.art, so it also works if the page declares it with a
// top-level let/const (which does not create a window property). If `art` does
// not exist the check is skipped (canvas-only stability) instead of hanging.
func canvasStableScript(quiet time.Duration) string {
	return fmt.Sprintf(`(() => {
	const a = (typeof art !== 'undefined') ? art : undefined;
	if (a instanceof HTMLImageElement && !a.complete) { window.__ccLast = null; return false; }
	const f = %s;
	if (f === '') { return false; }
	const now = Date.now();
	if (window.__ccLast !== f) { window.__ccLast = f; window.__ccSince = now; return false; }
	return now - window.__ccSince >= %d;
})()`, canvasFingerprintExpr, quiet.Milliseconds())
}

// waitCanvasStable polls until the canvas fingerprint has been unchanged for
// canvasQuietPeriod, or timeout elapses (an error).
func waitCanvasStable(ctx context.Context, timeout time.Duration) error {
	if err := chromedp.Run(ctx, chromedp.Evaluate(canvasResetJS, nil)); err != nil {
		return fmt.Errorf("reset stability state: %w", err)
	}
	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := chromedp.Run(pollCtx, chromedp.Poll(canvasStableScript(canvasQuietPeriod), nil, chromedp.WithPollingInterval(canvasPollEvery))); err != nil {
		return fmt.Errorf("wait for canvas to settle (timeout %s): %w", timeout, err)
	}
	return nil
}

// waitForCanvasChange fingerprints #previewCanvas in the page, runs action, then
// (1) waits until the fingerprint differs, if requireChange (a timeout is an error;
// if not required it waits at most canvasSoftChangeTimeout and carries on), and
// (2) waits until the canvas is stable for canvasQuietPeriod, so later steps never
// race an in-flight redraw. In-page state is cleaned up best-effort, also on failure.
func waitForCanvasChange(ctx context.Context, action chromedp.Action, requireChange bool, changeTimeout time.Duration) error {
	var ok bool
	if err := chromedp.Run(ctx, chromedp.Evaluate(canvasSnapshotJS, &ok)); err != nil {
		return fmt.Errorf("snapshot canvas: %w", err)
	}
	defer func() {
		// Use the parent ctx (not a timed-out child) so this runs after timeouts.
		_ = chromedp.Run(ctx, chromedp.Evaluate(canvasCleanupJS, nil))
	}()
	if !ok {
		return errors.New("snapshot canvas: #previewCanvas not found or empty")
	}
	if err := chromedp.Run(ctx, action); err != nil {
		return fmt.Errorf("run action: %w", err)
	}

	timeout := changeTimeout
	if !requireChange {
		timeout = canvasSoftChangeTimeout
	}
	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	err := chromedp.Run(pollCtx, chromedp.Poll(canvasChangedJS, nil, chromedp.WithPollingInterval(canvasPollEvery)))
	cancel()
	if err != nil && requireChange {
		return fmt.Errorf("wait for canvas change (timeout %s): %w", timeout, err)
	}
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return waitCanvasStable(ctx, canvasStableTimeout)
}

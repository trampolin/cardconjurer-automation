package decklist_parser

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"cardconjurer-automation/pkg/common"
)

// Format is the detected kind of a decklist.
type Format string

const (
	// FormatCSV is the 4-column CSV (count,name,set,collector).
	FormatCSV Format = "csv"
	// FormatNames is a plain list of card names, see ParseNames.
	FormatNames Format = "names"
)

// sectionHeaders are the lines (lowercase, without a trailing colon) that
// structure a name list and carry no card.
var sectionHeaders = map[string]bool{
	"deck": true, "main": true, "mainboard": true, "sideboard": true,
	"commander": true, "companion": true, "maybeboard": true,
}

var (
	// countPrefix: "4 Forest", "4x Forest", "4X Forest", "-1 Forest".
	countPrefix = regexp.MustCompile(`^(-?[0-9]+)[xX]?\s+(.*)$`)
	// countOnly: a count without a name.
	countOnly = regexp.MustCompile(`^-?[0-9]+[xX]?$`)
	// pinned: "Name (SET) 123" at the end of a line.
	pinned = regexp.MustCompile(`^(.*\S)\s+\(([A-Za-z0-9]+)\)\s+(\S+)$`)
)

func stripBOM(data []byte) []byte { return bytes.TrimPrefix(data, utf8BOM) }

// csvRecord reads one line as a CSV record (any field count, lazy quotes).
func csvRecord(line string) ([]string, bool) {
	r := csv.NewReader(strings.NewReader(line))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	rec, err := r.Read()
	return rec, err == nil
}

// DetectFormat returns the format of a decklist: after a UTF-8 BOM, the first
// line that is not blank decides. The input is CSV if that line reads as a CSV
// record and
//   - has at least two fields and its first field (trimmed) is an integer or
//     the word "count" (any case); a wrong field count is then the CSV parser's
//     error; or
//   - has exactly four fields (a header of any wording) and the next non-blank
//     line reads as a CSV record with at least two fields whose first field
//     (trimmed) is an integer.
//
// Otherwise it is a name list. An input without any non-blank line counts as
// CSV.
func DetectFormat(data []byte) Format {
	lines := strings.Split(string(stripBOM(data)), "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		rec, ok := csvRecord(line)
		if !ok || len(rec) < 2 {
			return FormatNames
		}
		first := strings.TrimSpace(rec[0])
		if _, err := strconv.Atoi(first); err == nil || strings.EqualFold(first, "count") {
			return FormatCSV
		}
		if len(rec) != 4 {
			return FormatNames
		}
		for _, next := range lines[i+1:] {
			next = strings.TrimSpace(next)
			if next == "" {
				continue
			}
			nrec, ok := csvRecord(next)
			if ok && len(nrec) >= 2 {
				if _, err := strconv.Atoi(strings.TrimSpace(nrec[0])); err == nil {
					return FormatCSV
				}
			}
			return FormatNames
		}
		return FormatNames
	}
	return FormatCSV
}

// ParseAuto detects the format of data (see DetectFormat) and parses it: CSV
// with ParseReader, a name list with ParseNames. source names the input in
// error messages like for ParseReader. An input without card rows returns an
// empty list and no error.
func ParseAuto(source string, data []byte) ([]common.CardInfo, Format, error) {
	format := DetectFormat(data)
	if format == FormatCSV {
		cards, err := ParseReader(source, bytes.NewReader(data))
		return cards, format, err
	}
	cards, err := ParseNames(source, bytes.NewReader(data))
	return cards, format, err
}

// ParseNames parses a name list: one card per line, in the grammar of
// docs/api.md ("Decklist formats"): blank lines, `#` and `//` comments and
// section headers are ignored; a card row is
// `[<count>[x]] <name> [(<SET>) <collector>] [*F*|*E*]`.
//
// Rows without a pinned printing have an empty set and collector number (they
// are looked up on Scryfall later). Every returned card is a *Card with Line set
// to its 1-based input line. Errors carry that line.
func ParseNames(source string, r io.Reader) ([]common.CardInfo, error) {
	where := "decklist"
	if source != "" {
		where = fmt.Sprintf("decklist %q", source)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", where, err)
	}

	var cards []common.CardInfo
	for i, raw := range strings.Split(string(stripBOM(data)), "\n") {
		lineNo := i + 1
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		if sectionHeaders[strings.ToLower(strings.TrimSpace(strings.TrimSuffix(line, ":")))] {
			continue
		}
		card, err := parseNameLine(line)
		if err != nil {
			return nil, fmt.Errorf("%s line %d: %w", where, lineNo, err)
		}
		card.Line = lineNo
		cards = append(cards, card)
	}
	return cards, nil
}

// parseNameLine parses one trimmed card row of a name list.
func parseNameLine(line string) (*Card, error) {
	// Foil / etched markers.
	for {
		trimmed := line
		for _, marker := range []string{"*F*", "*E*"} {
			trimmed = strings.TrimSpace(strings.TrimSuffix(trimmed, marker))
		}
		if trimmed == line {
			break
		}
		line = trimmed
	}

	count := 1
	rest := line
	if countOnly.MatchString(line) {
		return nil, fmt.Errorf("empty card name")
	}
	if m := countPrefix.FindStringSubmatch(line); m != nil {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			return nil, fmt.Errorf("invalid count %q: %w", m[1], err)
		}
		if n < 1 {
			return nil, fmt.Errorf("count must be at least 1, got %d", n)
		}
		count, rest = n, strings.TrimSpace(m[2])
	}

	var set, collector string
	if m := pinned.FindStringSubmatch(rest); m != nil {
		rest, set, collector = strings.TrimSpace(m[1]), m[2], m[3]
		if common.SanitizeToken(set) == "" {
			return nil, fmt.Errorf("set %q has no letters or digits", set)
		}
		if common.SanitizeToken(collector) == "" {
			return nil, fmt.Errorf("collector number %q has no letters or digits", collector)
		}
	}
	if rest == "" {
		return nil, fmt.Errorf("empty card name")
	}
	faces := strings.Split(rest, " // ")
	for i, f := range faces {
		if strings.TrimSpace(f) == "" {
			return nil, fmt.Errorf("empty face %d in name %q", i+1, rest)
		}
	}
	return NewCard(count, rest, set, collector), nil
}

// NewCard builds a Card from a raw name ("Front" or "Front // Back"), splitting
// the faces like ParseReader does. Set and collector may be empty (a name-list
// row that is not looked up yet).
func NewCard(count int, name, set, collector string) *Card {
	faces := strings.Split(name, " // ")
	for i := range faces {
		faces[i] = strings.TrimSpace(faces[i])
	}
	return &Card{
		Count:           count,
		Name:            name,
		NameFront:       faces[0],
		NameBack:        strings.Join(faces[1:], " // "),
		Set:             set,
		CollectorNumber: collector,
	}
}

// ResolvedCSVHeader is the header row of the resolved CSV.
var ResolvedCSVHeader = []string{"count", "name", "set", "collector"}

// WriteResolvedCSV renders cards as a 4-column CSV with the header
// `count,name,set,collector`, one row per card in order. Cards that are nil or
// have no set or collector number (not found) are left out. rows gives, for every input
// card, its data-row index in the CSV, or -1 when it was left out.
func WriteResolvedCSV(cards []common.CardInfo) (data []byte, rows []int, err error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err = w.Write(ResolvedCSVHeader); err != nil {
		return nil, nil, fmt.Errorf("write resolved csv: %w", err)
	}
	rows = make([]int, len(cards))
	n := 0
	for i, c := range cards {
		if c == nil || c.GetSet() == "" || c.GetCollectorNumber() == "" {
			rows[i] = -1
			continue
		}
		name := c.GetNameFront()
		if b := c.GetNameBack(); b != "" {
			name += " // " + b
		}
		rec := []string{strconv.Itoa(c.GetCount()), name, c.GetSet(), c.GetCollectorNumber()}
		if err = w.Write(rec); err != nil {
			return nil, nil, fmt.Errorf("write resolved csv: %w", err)
		}
		rows[i] = n
		n++
	}
	w.Flush()
	if err = w.Error(); err != nil {
		return nil, nil, fmt.Errorf("write resolved csv: %w", err)
	}
	return buf.Bytes(), rows, nil
}

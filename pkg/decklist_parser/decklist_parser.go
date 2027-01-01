// Package decklist_parser reads decklists from CSV files.
//
// Every record has exactly four columns: count, name, set, collector number.
// The first record may be a header row; it is skipped if and only if its count
// column is not an integer. Names containing commas must be quoted, and
// multi-face cards are written as "Front // Back". With more than two faces
// ("Who // What // When"), the front is the first face and the back holds all
// remaining faces joined with " // ", so the full name can be searched.
//
// Each face, the set and the collector number are trimmed. A row is rejected
// (error with file name and line number) if a face name is empty, or if the
// set or collector number is empty or has no letters or digits (see
// common.SanitizeToken), because such rows would produce colliding file names.
package decklist_parser

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"cardconjurer-automation/pkg/common"
)

type DecklistParser struct {
	filename string
}

func New(filename string) (*DecklistParser, error) {
	if _, err := os.Stat(filename); err != nil {
		return nil, fmt.Errorf("stat decklist %q: %w", filename, err)
	}

	return &DecklistParser{filename: filename}, nil
}

// Parse reads the decklist as a 4-column CSV (see ParseReader). It returns a
// fresh slice on every call. ParseWithFormat also accepts name lists.
func (c *DecklistParser) Parse() ([]common.CardInfo, error) {
	file, err := os.Open(c.filename)
	if err != nil {
		return nil, fmt.Errorf("open decklist %q: %w", c.filename, err)
	}
	defer file.Close()

	return ParseReader(c.filename, file)
}

// ParseWithFormat reads the decklist, detecting CSV or name list (DetectFormat),
// and returns the format too.
func (c *DecklistParser) ParseWithFormat() ([]common.CardInfo, Format, error) {
	data, err := os.ReadFile(c.filename)
	if err != nil {
		return nil, "", fmt.Errorf("read decklist %q: %w", c.filename, err)
	}
	return ParseAuto(c.filename, data)
}

// IsHeaderRow is the single rule for the optional header row: the first record
// is a header if and only if its count column is not an integer.
func IsHeaderRow(first bool, countColumn string) bool {
	if !first {
		return false
	}
	_, err := strconv.Atoi(strings.TrimSpace(countColumn))
	return err != nil
}

// ParseReader parses a decklist from r with the same rules as Parse. source
// names the input in error messages (a file name); with an empty source the
// messages read "decklist line 3: ...". An input without any card row returns
// an empty list and no error.
func ParseReader(source string, r io.Reader) ([]common.CardInfo, error) {
	where := "decklist"
	if source != "" {
		where = fmt.Sprintf("decklist %q", source)
	}

	buffered := bufio.NewReader(r)
	if head, err := buffered.Peek(3); err == nil && bytes.Equal(head, []byte{0xEF, 0xBB, 0xBF}) {
		// Strip the UTF-8 BOM so it does not end up in the first field.
		_, _ = buffered.Discard(3)
	}

	reader := csv.NewReader(buffered)
	reader.FieldsPerRecord = 4

	var decklist []common.CardInfo
	first := true
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", where, err)
		}
		line, _ := reader.FieldPos(0)

		rawCount := strings.TrimSpace(record[0])
		count, err := strconv.Atoi(rawCount)
		if err != nil {
			if IsHeaderRow(first, rawCount) {
				// header row
				first = false
				continue
			}
			return nil, fmt.Errorf("%s line %d: invalid count %q: %w", where, line, rawCount, err)
		}
		first = false
		if count < 1 {
			return nil, fmt.Errorf("%s line %d: count must be at least 1, got %d", where, line, count)
		}

		name := record[1]
		faces := strings.Split(name, " // ")
		for i := range faces {
			faces[i] = strings.TrimSpace(faces[i])
			if faces[i] == "" {
				if len(faces) == 1 {
					return nil, fmt.Errorf("%s line %d: empty card name", where, line)
				}
				return nil, fmt.Errorf("%s line %d: empty face %d in name %q", where, line, i+1, name)
			}
		}
		nameFront := faces[0]
		nameBack := strings.Join(faces[1:], " // ")

		set := strings.TrimSpace(record[2])
		collector := strings.TrimSpace(record[3])
		if set == "" {
			return nil, fmt.Errorf("%s line %d: empty set", where, line)
		}
		if collector == "" {
			return nil, fmt.Errorf("%s line %d: empty collector number", where, line)
		}
		if common.SanitizeToken(set) == "" {
			return nil, fmt.Errorf("%s line %d: set %q has no letters or digits", where, line, set)
		}
		if common.SanitizeToken(collector) == "" {
			return nil, fmt.Errorf("%s line %d: collector number %q has no letters or digits", where, line, collector)
		}

		decklist = append(decklist, &Card{
			Count:           count,
			Name:            name,
			NameFront:       nameFront,
			NameBack:        nameBack,
			Set:             set,
			CollectorNumber: collector,
		})
	}

	return decklist, nil
}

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

// Parse reads the decklist. It returns a fresh slice on every call.
func (c *DecklistParser) Parse() ([]common.CardInfo, error) {
	file, err := os.Open(c.filename)
	if err != nil {
		return nil, fmt.Errorf("open decklist %q: %w", c.filename, err)
	}
	defer file.Close()

	buffered := bufio.NewReader(file)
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
			return nil, fmt.Errorf("read decklist %q: %w", c.filename, err)
		}
		line, _ := reader.FieldPos(0)

		rawCount := strings.TrimSpace(record[0])
		count, err := strconv.Atoi(rawCount)
		if err != nil {
			if first {
				// header row
				first = false
				continue
			}
			return nil, fmt.Errorf("decklist %q line %d: invalid count %q: %w", c.filename, line, rawCount, err)
		}
		first = false
		if count < 1 {
			return nil, fmt.Errorf("decklist %q line %d: count must be at least 1, got %d", c.filename, line, count)
		}

		name := record[1]
		faces := strings.Split(name, " // ")
		for i := range faces {
			faces[i] = strings.TrimSpace(faces[i])
			if faces[i] == "" {
				if len(faces) == 1 {
					return nil, fmt.Errorf("decklist %q line %d: empty card name", c.filename, line)
				}
				return nil, fmt.Errorf("decklist %q line %d: empty face %d in name %q", c.filename, line, i+1, name)
			}
		}
		nameFront := faces[0]
		nameBack := strings.Join(faces[1:], " // ")

		set := strings.TrimSpace(record[2])
		collector := strings.TrimSpace(record[3])
		if set == "" {
			return nil, fmt.Errorf("decklist %q line %d: empty set", c.filename, line)
		}
		if collector == "" {
			return nil, fmt.Errorf("decklist %q line %d: empty collector number", c.filename, line)
		}
		if common.SanitizeToken(set) == "" {
			return nil, fmt.Errorf("decklist %q line %d: set %q has no letters or digits", c.filename, line, set)
		}
		if common.SanitizeToken(collector) == "" {
			return nil, fmt.Errorf("decklist %q line %d: collector number %q has no letters or digits", c.filename, line, collector)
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

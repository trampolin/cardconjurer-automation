// Package decklist_parser reads decklists from CSV files.
//
// Every record has exactly four columns: count, name, set, collector number.
// The first record may be a header row; it is skipped if and only if its count
// column is not an integer. Names containing commas must be quoted, and
// double-faced cards are written as "Front // Back".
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
		names := strings.Split(name, " // ")
		nameFront := strings.TrimSpace(names[0])
		nameBack := ""
		if len(names) > 1 {
			nameBack = strings.TrimSpace(names[1])
		}

		decklist = append(decklist, &Card{
			Count:           count,
			Name:            name,
			NameFront:       nameFront,
			NameBack:        nameBack,
			Set:             record[2],
			CollectorNumber: record[3],
		})
	}

	return decklist, nil
}

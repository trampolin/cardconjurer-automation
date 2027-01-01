package decklist_parser

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
)

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// RowIndexes returns, for every card of filtered, the index of its data row in
// all (the cards of one ParseReader call, in file order). The cards are matched by
// identity, so a filtered list made from all (runner.FilterCards) maps correctly
// even when rows are identical. A card that is not in all gets -1.
func RowIndexes[T comparable](all, filtered []T) []int {
	pos := make(map[T]int, len(all))
	for i, c := range all {
		if _, ok := pos[c]; !ok {
			pos[c] = i
		}
	}
	out := make([]int, len(filtered))
	for i, c := range filtered {
		if p, ok := pos[c]; ok {
			out[i] = p
		} else {
			out[i] = -1
		}
	}
	return out
}

// UpdateRow returns data (a decklist CSV as ParseReader reads it) with the set and
// collector number of the dataRow-th data row (0-based, the header row does not
// count) replaced. The row must currently hold oldSet and oldCollector (trimmed,
// case-insensitive), so a file that changed under the caller is refused. The file
// is parsed and written back with encoding/csv: all other rows keep their values,
// quoting and line endings are normalized, a UTF-8 BOM is kept.
func UpdateRow(data []byte, dataRow int, oldSet, oldCollector, newSet, newCollector string) ([]byte, error) {
	if dataRow < 0 {
		return nil, fmt.Errorf("decklist row %d: invalid row index", dataRow)
	}
	buffered := bufio.NewReader(bytes.NewReader(data))
	bom := false
	if head, err := buffered.Peek(3); err == nil && bytes.Equal(head, utf8BOM) {
		bom = true
		_, _ = buffered.Discard(3)
	}
	reader := csv.NewReader(buffered)
	reader.FieldsPerRecord = 4

	var records [][]string
	target := -1 // index in records
	first := true
	row := 0
	for {
		rec, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read decklist: %w", err)
		}
		records = append(records, rec)
		isHeader := IsHeaderRow(first, rec[0])
		first = false
		if isHeader {
			continue
		}
		if row == dataRow {
			target = len(records) - 1
		}
		row++
	}
	if target < 0 {
		return nil, fmt.Errorf("decklist has no data row %d (%d rows)", dataRow, row)
	}
	rec := records[target]
	if !strings.EqualFold(strings.TrimSpace(rec[2]), strings.TrimSpace(oldSet)) ||
		!strings.EqualFold(strings.TrimSpace(rec[3]), strings.TrimSpace(oldCollector)) {
		return nil, fmt.Errorf("decklist row %d is %s %s, not %s %s: the file changed", dataRow,
			strings.TrimSpace(rec[2]), strings.TrimSpace(rec[3]), oldSet, oldCollector)
	}
	rec[2], rec[3] = newSet, newCollector

	var out bytes.Buffer
	if bom {
		out.Write(utf8BOM)
	}
	w := csv.NewWriter(&out)
	if err := w.WriteAll(records); err != nil {
		return nil, fmt.Errorf("write decklist: %w", err)
	}
	return out.Bytes(), nil
}

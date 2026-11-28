// Package csvio moves blocks of cells in and out of CSV.
package csvio

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"

	"example.com/sheetd/src/cell"
)

// MaxCells bounds one import.
const MaxCells = 1 << 18

var ErrTooBig = errors.New("csvio: too many cells")

// Read parses CSV into rows of fields. Rows may have different lengths.
func Read(r io.Reader) ([][]string, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.ReuseRecord = false
	var rows [][]string
	total := 0
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			return rows, nil
		}
		if err != nil {
			return nil, fmt.Errorf("csvio: %w", err)
		}
		if total += len(rec); total > MaxCells {
			return nil, ErrTooBig
		}
		rows = append(rows, rec)
	}
}

// Place calls set for every field of rows, with the first field at origin.
// Empty fields are passed too, so an import clears what it covers.
func Place(rows [][]string, origin cell.Addr, set func(cell.Addr, string) error) error {
	for i, row := range rows {
		for j, field := range row {
			a := cell.Addr{Col: origin.Col + j, Row: origin.Row + i}
			if !a.Valid() {
				return fmt.Errorf("csvio: row %d field %d falls off the sheet", i+1, j+1)
			}
			if err := set(a, field); err != nil {
				return fmt.Errorf("csvio: %s: %w", a.Key(), err)
			}
		}
	}
	return nil
}

// Write prints the rectangle r as CSV, one record per row, using get for
// the text of each cell. Trailing empty fields are kept so every record has
// the same length.
func Write(w io.Writer, r cell.Range, get func(cell.Addr) string) error {
	cw := csv.NewWriter(w)
	record := make([]string, r.Cols())
	for row := r.From.Row; row <= r.To.Row; row++ {
		for col := r.From.Col; col <= r.To.Col; col++ {
			record[col-r.From.Col] = get(cell.Addr{Col: col, Row: row})
		}
		if err := cw.Write(record); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

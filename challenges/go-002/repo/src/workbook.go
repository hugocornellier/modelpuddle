// Package sheetd is a small spreadsheet server: one sheet of cells holding
// numbers, text and formulas, kept in memory and served over HTTP.
//
// Addresses are written A1 style. Formulas start with = and may use
// references ($ markers allowed), ranges such as A1:C3 inside functions,
// the operators + - * / ^ & % = <> < <= > >= and the functions listed by
// formula.Functions.
package sheetd

import (
	"io"
	"sync"

	"example.com/sheetd/src/cell"
	"example.com/sheetd/src/csvio"
	"example.com/sheetd/src/sheet"
)

// Workbook is safe for concurrent use.
type Workbook struct {
	mu sync.Mutex
	s  *sheet.Sheet
}

// Cell is one non-empty cell as the API shows it.
type Cell struct {
	Addr  string `json:"addr"`
	Input string `json:"input"`
	Value string `json:"value"`
}

// Stats counts cells and formulas, and Evaluations counts every time a
// formula was computed rather than served from the cache.
type Stats struct {
	Cells       int `json:"cells"`
	Formulas    int `json:"formulas"`
	Evaluations int `json:"evaluations"`
}

func New() *Workbook {
	return &Workbook{s: sheet.New()}
}

// Set stores what the user typed. Input starting with = is a formula and
// "" clears the cell. Invalid addresses and formulas are rejected.
func (w *Workbook) Set(addr, input string) error {
	a, err := cell.Parse(addr)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.s.Set(a, input)
}

// Value returns what the cell shows: a number, text, TRUE or FALSE, an
// error code such as #DIV/0!, or "" for an empty cell.
func (w *Workbook) Value(addr string) (string, error) {
	a, err := cell.Parse(addr)
	if err != nil {
		return "", err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.s.Value(a).Display(), nil
}

// Input returns what was typed into the cell.
func (w *Workbook) Input(addr string) (string, error) {
	a, err := cell.Parse(addr)
	if err != nil {
		return "", err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.s.Input(a), nil
}

// Copy pastes one cell's content into another. Relative references in a
// formula move by the distance between the cells; $ parts stay fixed.
func (w *Workbook) Copy(from, to string) error {
	a, err := cell.Parse(from)
	if err != nil {
		return err
	}
	b, err := cell.Parse(to)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.s.Copy(a, b)
}

// Fill copies the first cell of a range into the rest of it, like dragging
// a fill handle.
func (w *Workbook) Fill(rng string) error {
	r, err := cell.ParseRange(rng)
	if err != nil {
		return err
	}
	if r.Size() > cell.MaxRangeCells {
		return csvio.ErrTooBig
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var fillErr error
	r.Each(func(a cell.Addr) bool {
		if !a.Same(r.From) {
			fillErr = w.s.Copy(r.From, a)
		}
		return fillErr == nil
	})
	return fillErr
}

// Cells lists every non-empty cell, row by row.
func (w *Workbook) Cells() []Cell {
	w.mu.Lock()
	defer w.mu.Unlock()
	addrs := w.s.Cells()
	out := make([]Cell, 0, len(addrs))
	for _, a := range addrs {
		out = append(out, Cell{Addr: a.Key(), Input: w.s.Input(a), Value: w.s.Value(a).Display()})
	}
	return out
}

func (w *Workbook) Stats() Stats {
	w.mu.Lock()
	defer w.mu.Unlock()
	st := w.s.Stats()
	return Stats{Cells: st.Cells, Formulas: st.Formulas, Evaluations: st.Evaluations}
}

// ImportCSV writes a CSV block into the sheet with its first field at the
// origin cell. Fields are taken as typed input, so "=A1*2" is a formula.
// The import stops at the first rejected field.
func (w *Workbook) ImportCSV(r io.Reader, origin string) error {
	o, err := cell.Parse(origin)
	if err != nil {
		return err
	}
	rows, err := csvio.Read(r)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return csvio.Place(rows, o, w.s.Set)
}

// ExportCSV writes the used part of the sheet, from A1, as CSV. With values
// set it writes what cells show, otherwise what was typed.
func (w *Workbook) ExportCSV(out io.Writer, values bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	bounds, ok := w.s.Bounds()
	if !ok {
		return nil
	}
	bounds.From = cell.Addr{Col: 1, Row: 1}
	return csvio.Write(out, bounds, func(a cell.Addr) string {
		if values {
			return w.s.Value(a).Display()
		}
		return w.s.Input(a)
	})
}

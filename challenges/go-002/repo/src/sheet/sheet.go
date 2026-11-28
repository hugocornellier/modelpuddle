// Package sheet stores cell inputs and computes formula results on demand.
//
// Results are cached. When a cell changes, the formulas that depend on it
// lose their cached result and are recomputed the next time they are read;
// every other cached result stays valid.
package sheet

import (
	"errors"
	"sort"
	"strings"

	"example.com/sheetd/src/cell"
	"example.com/sheetd/src/formula"
	"example.com/sheetd/src/graph"
	"example.com/sheetd/src/value"
)

// MaxInput bounds what one cell may hold.
const MaxInput = 8192

var ErrTooLong = errors.New("sheet: input too long")

type entry struct {
	addr    cell.Addr // no $ markers
	input   string
	formula formula.Node // nil for a plain value
	literal value.Value
	cached  bool
	result  value.Value
}

type Sheet struct {
	cells    map[string]*entry // by cell key
	deps     *graph.Graph
	visiting map[string]bool // formulas being evaluated, to spot cycles
	evals    int
}

func New() *Sheet {
	return &Sheet{cells: map[string]*entry{}, deps: graph.New(), visiting: map[string]bool{}}
}

// Set stores what the user typed into a cell. Input starting with = is a
// formula; an empty input clears the cell. A formula that does not parse
// is rejected and the cell keeps its old content.
func (s *Sheet) Set(a cell.Addr, input string) error {
	if len(input) > MaxInput {
		return ErrTooLong
	}
	key := a.Key()
	e := &entry{addr: cell.Addr{Col: a.Col, Row: a.Row}, input: input}
	if strings.HasPrefix(input, "=") {
		n, err := formula.Parse(input[1:])
		if err != nil {
			return err
		}
		e.formula = n
	} else {
		e.literal = value.Literal(input)
	}
	if input == "" {
		delete(s.cells, key)
	} else {
		s.cells[key] = e
	}
	s.deps.SetReads(key, s.reads(e.formula))
	s.changed(key)
	return nil
}

// reads names the cells a formula reads, as graph keys.
func (s *Sheet) reads(n formula.Node) []string {
	if n == nil {
		return nil
	}
	refs := formula.Refs(n)
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		out = append(out, r.String())
	}
	return out
}

// changed drops the cached results that a change to key can affect.
func (s *Sheet) changed(key string) {
	for _, f := range s.deps.Affected(key) {
		if e := s.cells[f]; e != nil {
			e.cached = false
		}
	}
}

// Input returns what was typed into the cell, or "".
func (s *Sheet) Input(a cell.Addr) string {
	if e := s.cells[a.Key()]; e != nil {
		return e.input
	}
	return ""
}

// IsFormula reports whether the cell holds a formula.
func (s *Sheet) IsFormula(a cell.Addr) bool {
	e := s.cells[a.Key()]
	return e != nil && e.formula != nil
}

// Value returns the cell's current result.
func (s *Sheet) Value(a cell.Addr) value.Value {
	return s.value(a.Key())
}

func (s *Sheet) value(key string) value.Value {
	e := s.cells[key]
	if e == nil {
		return value.Value{}
	}
	if e.formula == nil {
		return e.literal
	}
	if e.cached {
		return e.result
	}
	if s.visiting[key] {
		// Every formula on the cycle ends up showing #CYCLE!.
		return value.Err(value.ErrCycle)
	}
	s.visiting[key] = true
	v := formula.Eval(e.formula, resolver{s})
	delete(s.visiting, key)
	s.evals++
	e.result, e.cached = v, true
	return v
}

type resolver struct{ s *Sheet }

func (r resolver) Value(a cell.Addr) value.Value { return r.s.value(a.Key()) }

// Copy puts the content of one cell into another, as a spreadsheet's copy
// and paste does: relative references in a formula move with it.
func (s *Sheet) Copy(from, to cell.Addr) error {
	e := s.cells[from.Key()]
	if e == nil {
		return s.Set(to, "")
	}
	if e.formula == nil {
		return s.Set(to, e.input)
	}
	shifted := formula.Shift(e.formula, to.Col-from.Col, to.Row-from.Row)
	return s.Set(to, "="+formula.Text(shifted))
}

// Cells lists the non-empty cells, row by row.
func (s *Sheet) Cells() []cell.Addr {
	out := make([]cell.Addr, 0, len(s.cells))
	for _, e := range s.cells {
		out = append(out, e.addr)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Less(out[j]) })
	return out
}

// Bounds is the smallest range holding every non-empty cell. It is false
// for an empty sheet.
func (s *Sheet) Bounds() (cell.Range, bool) {
	if len(s.cells) == 0 {
		return cell.Range{}, false
	}
	r := cell.Range{From: cell.Addr{Col: cell.MaxCol, Row: cell.MaxRow}, To: cell.Addr{Col: 1, Row: 1}}
	for _, e := range s.cells {
		r.From.Col = min(r.From.Col, e.addr.Col)
		r.From.Row = min(r.From.Row, e.addr.Row)
		r.To.Col = max(r.To.Col, e.addr.Col)
		r.To.Row = max(r.To.Row, e.addr.Row)
	}
	return r, true
}

// Stats describes the sheet. Evaluations counts every time a formula was
// computed rather than served from the cache, since the sheet was made.
type Stats struct {
	Cells       int
	Formulas    int
	Evaluations int
}

func (s *Sheet) Stats() Stats {
	st := Stats{Cells: len(s.cells), Evaluations: s.evals}
	for _, e := range s.cells {
		if e.formula != nil {
			st.Formulas++
		}
	}
	return st
}

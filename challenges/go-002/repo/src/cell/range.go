package cell

import "strings"

// Range is a rectangle of cells. NewRange orders the corners, so From is
// always the top-left cell and To the bottom-right one.
type Range struct {
	From, To Addr
}

// MaxRangeCells bounds the size of a range a formula may use.
const MaxRangeCells = 1 << 16

// NewRange builds the rectangle spanned by two corners given in any order.
// The corners of the result carry no $ markers.
func NewRange(a, b Addr) Range {
	r := Range{From: Addr{Col: a.Col, Row: a.Row}, To: Addr{Col: b.Col, Row: b.Row}}
	if r.From.Col > r.To.Col {
		r.From.Col, r.To.Col = r.To.Col, r.From.Col
	}
	if r.From.Row > r.To.Row {
		r.From.Row, r.To.Row = r.To.Row, r.From.Row
	}
	return r
}

// ParseRange reads "A1:C3", or a single address as a one-cell range.
func ParseRange(s string) (Range, error) {
	left, right, found := strings.Cut(s, ":")
	a, err := Parse(left)
	if err != nil {
		return Range{}, err
	}
	b := a
	if found {
		if b, err = Parse(right); err != nil {
			return Range{}, err
		}
	}
	return NewRange(a, b), nil
}

// Cols and Rows give the width and height of the range.
func (r Range) Cols() int { return r.To.Col - r.From.Col + 1 }
func (r Range) Rows() int { return r.To.Row - r.From.Row + 1 }

// Size is the number of cells in the range.
func (r Range) Size() int { return r.Cols() * r.Rows() }

// Contains reports whether the cell lies inside the range.
func (r Range) Contains(a Addr) bool {
	return a.Col >= r.From.Col && a.Col <= r.To.Col && a.Row >= r.From.Row && a.Row <= r.To.Row
}

// Each calls fn for every cell, row by row, until fn returns false.
func (r Range) Each(fn func(Addr) bool) {
	for row := r.From.Row; row <= r.To.Row; row++ {
		for col := r.From.Col; col <= r.To.Col; col++ {
			if !fn(Addr{Col: col, Row: row}) {
				return
			}
		}
	}
}

// String formats the range as "A1:C3".
func (r Range) String() string {
	return r.From.Key() + ":" + r.To.Key()
}

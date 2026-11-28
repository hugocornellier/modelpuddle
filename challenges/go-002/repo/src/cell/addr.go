// Package cell parses and formats A1-style cell addresses and ranges.
package cell

import (
	"errors"
	"strconv"
	"strings"
)

// The largest sheet supported: columns A to ZZZ, rows 1 to 1048576.
const (
	MaxCol = 18278
	MaxRow = 1 << 20
)

// ErrBadAddr reports an address that cannot be parsed or is off the sheet.
var ErrBadAddr = errors.New("cell: invalid address")

// Addr is one cell. Col and Row are 1-based. AbsCol and AbsRow record a $
// marker in front of the column or row, which only matters when a formula
// is copied to another cell: absolute parts stay put, relative parts move.
type Addr struct {
	Col, Row       int
	AbsCol, AbsRow bool
}

// Parse reads an address such as B7, $B7, B$7 or $B$7. Letters may be lower case.
func Parse(s string) (Addr, error) {
	var a Addr
	i := 0
	if i < len(s) && s[i] == '$' {
		a.AbsCol = true
		i++
	}
	start := i
	for i < len(s) && isLetter(s[i]) {
		i++
	}
	col, ok := ColNumber(s[start:i])
	if !ok {
		return Addr{}, ErrBadAddr
	}
	if i < len(s) && s[i] == '$' {
		a.AbsRow = true
		i++
	}
	digits := s[i:]
	if digits == "" || digits[0] == '0' || len(digits) > 7 {
		return Addr{}, ErrBadAddr
	}
	for j := 0; j < len(digits); j++ {
		if digits[j] < '0' || digits[j] > '9' {
			return Addr{}, ErrBadAddr
		}
	}
	row, _ := strconv.Atoi(digits)
	a.Col, a.Row = col, row
	if !a.Valid() {
		return Addr{}, ErrBadAddr
	}
	return a, nil
}

// MustParse is Parse for addresses known to be valid, such as test fixtures.
func MustParse(s string) Addr {
	a, err := Parse(s)
	if err != nil {
		panic(err.Error() + ": " + s)
	}
	return a
}

// Valid reports whether the address lies on the sheet.
func (a Addr) Valid() bool {
	return a.Col >= 1 && a.Col <= MaxCol && a.Row >= 1 && a.Row <= MaxRow
}

// Key is the canonical name of the cell, without $ markers: two addresses
// name the same cell exactly when their keys are equal.
func (a Addr) Key() string {
	return ColName(a.Col) + strconv.Itoa(a.Row)
}

// String formats the address as written in a formula, $ markers included.
func (a Addr) String() string {
	var b strings.Builder
	if a.AbsCol {
		b.WriteByte('$')
	}
	b.WriteString(ColName(a.Col))
	if a.AbsRow {
		b.WriteByte('$')
	}
	b.WriteString(strconv.Itoa(a.Row))
	return b.String()
}

// Same reports whether a and b name the same cell, ignoring $ markers.
func (a Addr) Same(b Addr) bool {
	return a.Col == b.Col && a.Row == b.Row
}

// Less orders cells row by row, then column by column.
func (a Addr) Less(b Addr) bool {
	if a.Row != b.Row {
		return a.Row < b.Row
	}
	return a.Col < b.Col
}

// Shift moves the relative parts of the address by dc columns and dr rows.
// It returns false when the result would fall off the sheet.
func (a Addr) Shift(dc, dr int) (Addr, bool) {
	if !a.AbsCol {
		a.Col += dc
	}
	if !a.AbsRow {
		a.Row += dr
	}
	return a, a.Valid()
}

// ColName converts a 1-based column number to letters: 1 is A, 27 is AA.
func ColName(n int) string {
	var buf [4]byte
	i := len(buf)
	for n > 0 {
		n--
		i--
		buf[i] = byte('A' + n%26)
		n /= 26
	}
	return string(buf[i:])
}

// ColNumber converts column letters to a 1-based number.
func ColNumber(s string) (int, bool) {
	if s == "" || len(s) > 3 {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		if c < 'A' || c > 'Z' {
			return 0, false
		}
		n = n*26 + int(c-'A') + 1
	}
	return n, n <= MaxCol
}

func isLetter(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

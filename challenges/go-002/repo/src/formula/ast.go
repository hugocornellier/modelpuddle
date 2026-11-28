// Package formula parses and evaluates cell formulas such as
// =SUM(A1:A3)*$B$1. The leading = is not part of the formula text.
package formula

import (
	"strconv"
	"strings"

	"example.com/sheetd/src/cell"
	"example.com/sheetd/src/value"
)

// Node is one element of a parsed formula.
type Node interface {
	// Format writes the node back as formula text, so a parsed formula
	// can be shown or copied to another cell.
	Format(b *strings.Builder)
}

type NumberLit struct{ Value float64 }

type StringLit struct{ Value string }

type BoolLit struct{ Value bool }

// ErrorLit is an error code typed into a formula, such as =#N/A.
type ErrorLit struct{ Code string }

// Ref reads one cell. Addr keeps the $ markers as written.
type Ref struct{ Addr cell.Addr }

// RangeRef is a rectangle of cells, only allowed as a function argument.
// From and To keep the corners as written; use cell.NewRange to order them.
type RangeRef struct{ From, To cell.Addr }

type Unary struct {
	Op string // "-" or "+"
	X  Node
}

// Percent is a postfix %, dividing by 100.
type Percent struct{ X Node }

type Binary struct {
	Op   string
	L, R Node
}

type Call struct {
	Name string // upper case
	Args []Node
}

func (n *NumberLit) Format(b *strings.Builder) { b.WriteString(value.FormatNumber(n.Value)) }
func (n *StringLit) Format(b *strings.Builder) {
	b.WriteByte('"')
	b.WriteString(strings.ReplaceAll(n.Value, `"`, `""`))
	b.WriteByte('"')
}
func (n *BoolLit) Format(b *strings.Builder) {
	b.WriteString(strings.ToUpper(strconv.FormatBool(n.Value)))
}
func (n *ErrorLit) Format(b *strings.Builder) { b.WriteString(n.Code) }
func (n *Ref) Format(b *strings.Builder)      { b.WriteString(n.Addr.String()) }
func (n *RangeRef) Format(b *strings.Builder) {
	b.WriteString(n.From.String())
	b.WriteByte(':')
	b.WriteString(n.To.String())
}
func (n *Unary) Format(b *strings.Builder) {
	b.WriteString(n.Op)
	writeSide(b, n.X, unaryPrec, false)
}
func (n *Percent) Format(b *strings.Builder) {
	writeSide(b, n.X, unaryPrec, false)
	b.WriteByte('%')
}
func (n *Binary) Format(b *strings.Builder) {
	// Parentheses are kept wherever a child binds less tightly than its
	// parent, so formatting never changes the meaning.
	writeSide(b, n.L, precedence[n.Op], n.Op == "^")
	b.WriteString(n.Op)
	writeSide(b, n.R, precedence[n.Op], n.Op != "^")
}
func (n *Call) Format(b *strings.Builder) {
	b.WriteString(n.Name)
	b.WriteByte('(')
	for i, a := range n.Args {
		if i > 0 {
			b.WriteByte(',')
		}
		a.Format(b)
	}
	b.WriteByte(')')
}

func writeSide(b *strings.Builder, n Node, parent int, strict bool) {
	child, ok := n.(*Binary)
	if ok && (precedence[child.Op] < parent || strict && precedence[child.Op] == parent) {
		b.WriteByte('(')
		n.Format(b)
		b.WriteByte(')')
		return
	}
	n.Format(b)
}

// Text formats a whole formula, without the leading =.
func Text(n Node) string {
	var b strings.Builder
	n.Format(&b)
	return b.String()
}

// Walk calls fn for n and every node below it, parents first.
func Walk(n Node, fn func(Node)) {
	fn(n)
	switch n := n.(type) {
	case *Unary:
		Walk(n.X, fn)
	case *Percent:
		Walk(n.X, fn)
	case *Binary:
		Walk(n.L, fn)
		Walk(n.R, fn)
	case *Call:
		for _, a := range n.Args {
			Walk(a, fn)
		}
	}
}

// Shift returns a copy of the formula as it reads after being copied dc
// columns and dr rows away. Relative references move; absolute parts stay.
// A reference pushed off the sheet becomes #REF!.
func Shift(n Node, dc, dr int) Node {
	switch n := n.(type) {
	case *Ref:
		a, ok := n.Addr.Shift(dc, dr)
		if !ok {
			return &ErrorLit{Code: value.ErrRef}
		}
		return &Ref{Addr: a}
	case *RangeRef:
		from, ok1 := n.From.Shift(dc, dr)
		to, ok2 := n.To.Shift(dc, dr)
		if !ok1 || !ok2 {
			return &ErrorLit{Code: value.ErrRef}
		}
		return &RangeRef{From: from, To: to}
	case *Unary:
		return &Unary{Op: n.Op, X: Shift(n.X, dc, dr)}
	case *Percent:
		return &Percent{X: Shift(n.X, dc, dr)}
	case *Binary:
		return &Binary{Op: n.Op, L: Shift(n.L, dc, dr), R: Shift(n.R, dc, dr)}
	case *Call:
		args := make([]Node, len(n.Args))
		for i, a := range n.Args {
			args[i] = Shift(a, dc, dr)
		}
		return &Call{Name: n.Name, Args: args}
	}
	return n
}

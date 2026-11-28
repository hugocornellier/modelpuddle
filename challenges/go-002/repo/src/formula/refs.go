package formula

import "example.com/sheetd/src/cell"

// Refs lists the cells a formula reads, in the order they appear, so the
// sheet can work out which formulas a change affects.
func Refs(n Node) []cell.Addr {
	var out []cell.Addr
	Walk(n, func(n Node) {
		switch n := n.(type) {
		case *Ref:
			out = append(out, n.Addr)
		case *RangeRef:
			out = append(out, n.From, n.To)
		}
	})
	return out
}

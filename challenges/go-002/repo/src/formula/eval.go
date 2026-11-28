package formula

import (
	"math"

	"example.com/sheetd/src/cell"
	"example.com/sheetd/src/value"
)

// Resolver supplies cell values while a formula is evaluated.
type Resolver interface {
	Value(a cell.Addr) value.Value
}

// Eval computes a formula. Evaluation never fails: problems show up as
// error values such as #DIV/0! or #NAME?. A formula that ends on an empty
// cell shows 0.
func Eval(n Node, r Resolver) value.Value {
	ev := &evaluator{r: r}
	v := ev.eval(n)
	if v.IsEmpty() {
		return value.Num(0)
	}
	return v
}

type evaluator struct {
	r Resolver
}

func (ev *evaluator) eval(n Node) value.Value {
	switch n := n.(type) {
	case *NumberLit:
		return value.Num(n.Value)
	case *StringLit:
		return value.Str(n.Value)
	case *BoolLit:
		return value.Boolean(n.Value)
	case *ErrorLit:
		return value.Err(n.Code)
	case *Ref:
		return ev.r.Value(n.Addr)
	case *RangeRef:
		// A range only means something as a function argument.
		return value.Err(value.ErrValue)
	case *Unary:
		f, bad := ev.eval(n.X).Number()
		if bad != nil {
			return *bad
		}
		if n.Op == "-" {
			return value.Num(-f)
		}
		return value.Num(f)
	case *Percent:
		f, bad := ev.eval(n.X).Number()
		if bad != nil {
			return *bad
		}
		return value.Num(f / 100)
	case *Binary:
		return ev.binary(n)
	case *Call:
		fn, ok := functions[n.Name]
		if !ok {
			return value.Err(value.ErrName)
		}
		if len(n.Args) < fn.min || fn.max >= 0 && len(n.Args) > fn.max {
			return value.Err(value.ErrValue)
		}
		return fn.call(ev, n.Args)
	}
	return value.Err(value.ErrValue)
}

func (ev *evaluator) binary(n *Binary) value.Value {
	l := ev.eval(n.L)
	if l.IsError() {
		return l
	}
	r := ev.eval(n.R)
	if r.IsError() {
		return r
	}
	switch n.Op {
	case "&":
		return value.Str(l.Text() + r.Text())
	case "=":
		return value.Boolean(value.Compare(l, r) == 0)
	case "<>":
		return value.Boolean(value.Compare(l, r) != 0)
	case "<":
		return value.Boolean(value.Compare(l, r) < 0)
	case "<=":
		return value.Boolean(value.Compare(l, r) <= 0)
	case ">":
		return value.Boolean(value.Compare(l, r) > 0)
	case ">=":
		return value.Boolean(value.Compare(l, r) >= 0)
	}
	a, bad := l.Number()
	if bad != nil {
		return *bad
	}
	b, bad := r.Number()
	if bad != nil {
		return *bad
	}
	switch n.Op {
	case "+":
		return value.Num(a + b)
	case "-":
		return value.Num(a - b)
	case "*":
		return value.Num(a * b)
	case "/":
		if b == 0 {
			return value.Err(value.ErrDiv0)
		}
		return value.Num(a / b)
	case "^":
		if a == 0 && b < 0 {
			return value.Err(value.ErrDiv0)
		}
		return value.Num(math.Pow(a, b))
	}
	return value.Err(value.ErrValue)
}

// each visits argument values in order. Cells reached through a reference
// or a range come with fromRef set: aggregate functions skip text and
// booleans there, but coerce them when they are typed in directly.
func (ev *evaluator) each(args []Node, fn func(v value.Value, fromRef bool) bool) {
	for _, a := range args {
		switch a := a.(type) {
		case *RangeRef:
			stop := false
			cell.NewRange(a.From, a.To).Each(func(addr cell.Addr) bool {
				stop = !fn(ev.r.Value(addr), true)
				return !stop
			})
			if stop {
				return
			}
		case *Ref:
			if !fn(ev.r.Value(a.Addr), true) {
				return
			}
		default:
			if !fn(ev.eval(a), false) {
				return
			}
		}
	}
}

// numbers collects the numeric arguments, or returns the first error.
func (ev *evaluator) numbers(args []Node) ([]float64, *value.Value) {
	var out []float64
	var bad *value.Value
	ev.each(args, func(v value.Value, fromRef bool) bool {
		if v.IsError() {
			bad = &v
			return false
		}
		if fromRef {
			if v.Kind() == value.Number {
				out = append(out, v.Raw())
			}
			return true
		}
		f, e := v.Number()
		if e != nil {
			bad = e
			return false
		}
		out = append(out, f)
		return true
	})
	return out, bad
}

// cells returns the cells of a range argument, row by row, with the
// range's width. A single reference is a one-cell range.
func (ev *evaluator) cells(arg Node) ([]value.Value, int, bool) {
	var rng cell.Range
	switch a := arg.(type) {
	case *RangeRef:
		rng = cell.NewRange(a.From, a.To)
	case *Ref:
		rng = cell.NewRange(a.Addr, a.Addr)
	default:
		return nil, 0, false
	}
	out := make([]value.Value, 0, rng.Size())
	rng.Each(func(addr cell.Addr) bool {
		out = append(out, ev.r.Value(addr))
		return true
	})
	return out, rng.Cols(), true
}

// scalar evaluates an argument that must be a single value.
func (ev *evaluator) scalar(arg Node) value.Value {
	v := ev.eval(arg)
	if v.IsEmpty() {
		return value.Num(0)
	}
	return v
}

func (ev *evaluator) number(arg Node) (float64, *value.Value) {
	v := ev.eval(arg)
	if v.IsError() {
		return 0, &v
	}
	return v.Number()
}

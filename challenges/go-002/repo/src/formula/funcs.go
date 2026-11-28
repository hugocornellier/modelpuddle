package formula

import (
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"example.com/sheetd/src/value"
)

type function struct {
	min, max int // argument counts; max -1 means any number
	call     func(ev *evaluator, args []Node) value.Value
}

var functions map[string]function

func init() {
	functions = map[string]function{
		"SUM":     {1, -1, aggregate(func(xs []float64) value.Value { return value.Num(sum(xs)) })},
		"PRODUCT": {1, -1, aggregate(product)},
		"AVERAGE": {1, -1, aggregate(average)},
		"MIN":     {1, -1, aggregate(extreme(math.Min))},
		"MAX":     {1, -1, aggregate(extreme(math.Max))},
		"MEDIAN":  {1, -1, aggregate(median)},
		"COUNT":   {1, -1, count},
		"COUNTA":  {1, -1, countA},
		"IF":      {2, 3, ifFunc},
		"IFERROR": {2, 2, ifError},
		"AND":     {1, -1, logical(true)},
		"OR":      {1, -1, logical(false)},
		"NOT":     {1, 1, not},
		"ABS":     {1, 1, math1(math.Abs)},
		"INT":     {1, 1, math1(math.Floor)},
		"SQRT":    {1, 1, math1(math.Sqrt)},
		"ROUND":   {1, 2, round},
		"MOD":     {2, 2, mod},
		"POWER":   {2, 2, power},
		"CONCAT":  {1, -1, concat},
		"LEN":     {1, 1, text1(func(s string) value.Value { return value.Num(float64(utf8.RuneCountInString(s))) })},
		"UPPER":   {1, 1, text1(func(s string) value.Value { return value.Str(strings.ToUpper(s)) })},
		"LOWER":   {1, 1, text1(func(s string) value.Value { return value.Str(strings.ToLower(s)) })},
		"TRIM":    {1, 1, text1(func(s string) value.Value { return value.Str(strings.Join(strings.Fields(s), " ")) })},
		"SUMIF":   {2, 3, sumIf},
		"COUNTIF": {2, 2, countIf},
	}
}

// Functions lists the supported function names, sorted.
func Functions() []string {
	names := make([]string, 0, len(functions))
	for name := range functions {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func aggregate(fn func([]float64) value.Value) func(*evaluator, []Node) value.Value {
	return func(ev *evaluator, args []Node) value.Value {
		xs, bad := ev.numbers(args)
		if bad != nil {
			return *bad
		}
		return fn(xs)
	}
}

func sum(xs []float64) float64 {
	total := 0.0
	for _, x := range xs {
		total += x
	}
	return total
}

func product(xs []float64) value.Value {
	if len(xs) == 0 {
		return value.Num(0)
	}
	p := 1.0
	for _, x := range xs {
		p *= x
	}
	return value.Num(p)
}

func average(xs []float64) value.Value {
	if len(xs) == 0 {
		return value.Err(value.ErrDiv0)
	}
	return value.Num(sum(xs) / float64(len(xs)))
}

func extreme(pick func(a, b float64) float64) func([]float64) value.Value {
	return func(xs []float64) value.Value {
		if len(xs) == 0 {
			return value.Num(0)
		}
		best := xs[0]
		for _, x := range xs[1:] {
			best = pick(best, x)
		}
		return value.Num(best)
	}
}

func median(xs []float64) value.Value {
	if len(xs) == 0 {
		return value.Err(value.ErrNum)
	}
	sorted := append([]float64(nil), xs...)
	sort.Float64s(sorted)
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return value.Num(sorted[mid])
	}
	return value.Num((sorted[mid-1] + sorted[mid]) / 2)
}

// count counts numbers: in ranges only real numbers, typed arguments when
// they would coerce.
func count(ev *evaluator, args []Node) value.Value {
	n := 0
	ev.each(args, func(v value.Value, fromRef bool) bool {
		if v.Kind() == value.Number {
			n++
		} else if !fromRef && !v.IsError() {
			if _, bad := v.Number(); bad == nil {
				n++
			}
		}
		return true
	})
	return value.Num(float64(n))
}

func countA(ev *evaluator, args []Node) value.Value {
	n := 0
	ev.each(args, func(v value.Value, _ bool) bool {
		if !v.IsEmpty() {
			n++
		}
		return true
	})
	return value.Num(float64(n))
}

// IF evaluates only the branch it returns.
func ifFunc(ev *evaluator, args []Node) value.Value {
	c := ev.eval(args[0])
	if c.IsError() {
		return c
	}
	ok, bad := c.Truth()
	if bad != nil {
		return *bad
	}
	if ok {
		return ev.scalar(args[1])
	}
	if len(args) == 3 {
		return ev.scalar(args[2])
	}
	return value.Boolean(false)
}

func ifError(ev *evaluator, args []Node) value.Value {
	if v := ev.scalar(args[0]); !v.IsError() {
		return v
	}
	return ev.scalar(args[1])
}

func logical(all bool) func(*evaluator, []Node) value.Value {
	return func(ev *evaluator, args []Node) value.Value {
		result, seen := all, false
		var bad *value.Value
		ev.each(args, func(v value.Value, fromRef bool) bool {
			if v.IsError() {
				bad = &v
				return false
			}
			if fromRef && (v.IsEmpty() || v.Kind() == value.Text) {
				return true
			}
			b, e := v.Truth()
			if e != nil {
				bad = e
				return false
			}
			seen = true
			if all {
				result = result && b
			} else {
				result = result || b
			}
			return true
		})
		if bad != nil {
			return *bad
		}
		if !seen {
			return value.Err(value.ErrValue)
		}
		return value.Boolean(result)
	}
}

func not(ev *evaluator, args []Node) value.Value {
	v := ev.eval(args[0])
	if v.IsError() {
		return v
	}
	b, bad := v.Truth()
	if bad != nil {
		return *bad
	}
	return value.Boolean(!b)
}

func math1(fn func(float64) float64) func(*evaluator, []Node) value.Value {
	return func(ev *evaluator, args []Node) value.Value {
		x, bad := ev.number(args[0])
		if bad != nil {
			return *bad
		}
		return value.Num(fn(x))
	}
}

// round rounds half away from zero, to a number of digits that may be negative.
func round(ev *evaluator, args []Node) value.Value {
	x, bad := ev.number(args[0])
	if bad != nil {
		return *bad
	}
	digits := 0.0
	if len(args) == 2 {
		if digits, bad = ev.number(args[1]); bad != nil {
			return *bad
		}
	}
	scale := math.Pow(10, math.Trunc(digits))
	return value.Num(math.Round(x*scale) / scale)
}

func mod(ev *evaluator, args []Node) value.Value {
	a, bad := ev.number(args[0])
	if bad != nil {
		return *bad
	}
	b, bad := ev.number(args[1])
	if bad != nil {
		return *bad
	}
	if b == 0 {
		return value.Err(value.ErrDiv0)
	}
	// The result takes the sign of the divisor.
	return value.Num(a - b*math.Floor(a/b))
}

func power(ev *evaluator, args []Node) value.Value {
	return ev.binary(&Binary{Op: "^", L: args[0], R: args[1]})
}

func concat(ev *evaluator, args []Node) value.Value {
	var b strings.Builder
	var bad *value.Value
	ev.each(args, func(v value.Value, _ bool) bool {
		if v.IsError() {
			bad = &v
			return false
		}
		b.WriteString(v.Text())
		return true
	})
	if bad != nil {
		return *bad
	}
	return value.Str(b.String())
}

func text1(fn func(string) value.Value) func(*evaluator, []Node) value.Value {
	return func(ev *evaluator, args []Node) value.Value {
		v := ev.eval(args[0])
		if v.IsError() {
			return v
		}
		return fn(v.Text())
	}
}

func sumIf(ev *evaluator, args []Node) value.Value {
	cells, width, ok := ev.cells(args[0])
	if !ok {
		return value.Err(value.ErrValue)
	}
	match, bad := ev.criteria(args[1])
	if bad != nil {
		return *bad
	}
	addends := cells
	if len(args) == 3 {
		var w int
		if addends, w, ok = ev.cells(args[2]); !ok || w != width || len(addends) != len(cells) {
			return value.Err(value.ErrValue)
		}
	}
	total := 0.0
	for i, c := range cells {
		if !match(c) {
			continue
		}
		if a := addends[i]; a.IsError() {
			return a
		} else if a.Kind() == value.Number {
			total += a.Raw()
		}
	}
	return value.Num(total)
}

func countIf(ev *evaluator, args []Node) value.Value {
	cells, _, ok := ev.cells(args[0])
	if !ok {
		return value.Err(value.ErrValue)
	}
	match, bad := ev.criteria(args[1])
	if bad != nil {
		return *bad
	}
	n := 0
	for _, c := range cells {
		if match(c) {
			n++
		}
	}
	return value.Num(float64(n))
}

// criteria reads a condition such as 5, ">=10", "<>0" or "apple".
func (ev *evaluator) criteria(arg Node) (func(value.Value) bool, *value.Value) {
	v := ev.eval(arg)
	if v.IsError() {
		return nil, &v
	}
	if v.Kind() != value.Text {
		return func(c value.Value) bool { return c.Kind() != value.Text && !c.IsEmpty() && value.Compare(c, v) == 0 }, nil
	}
	text, op := v.Text(), "="
	for _, candidate := range []string{"<>", "<=", ">=", "<", ">", "="} {
		if strings.HasPrefix(text, candidate) {
			op, text = candidate, text[len(candidate):]
			break
		}
	}
	want := value.Literal(text)
	return func(c value.Value) bool {
		if c.IsError() {
			return false
		}
		if want.Kind() == value.Number && c.Kind() != value.Number {
			return op == "<>"
		}
		cmp := value.Compare(c, want)
		switch op {
		case "<>":
			return cmp != 0
		case "<=":
			return cmp <= 0
		case ">=":
			return cmp >= 0
		case "<":
			return cmp < 0
		case ">":
			return cmp > 0
		}
		return cmp == 0
	}, nil
}

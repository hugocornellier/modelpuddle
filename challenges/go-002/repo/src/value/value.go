// Package value holds the results a cell can show: numbers, text, booleans
// and error codes, plus the coercions formulas apply to them.
package value

import (
	"math"
	"strconv"
	"strings"
)

// Kind tells what a Value holds.
type Kind int

const (
	Empty Kind = iota
	Number
	Text
	Bool
	Error
)

// Error codes shown in a cell.
const (
	ErrDiv0  = "#DIV/0!"
	ErrValue = "#VALUE!"
	ErrRef   = "#REF!"
	ErrName  = "#NAME?"
	ErrNum   = "#NUM!"
	ErrNA    = "#N/A"
	ErrCycle = "#CYCLE!"
)

// Value is immutable; the zero Value is Empty.
type Value struct {
	kind Kind
	num  float64
	str  string
}

func Num(f float64) Value {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return Err(ErrNum)
	}
	return Value{kind: Number, num: f}
}

func Str(s string) Value { return Value{kind: Text, str: s} }

func Boolean(b bool) Value {
	if b {
		return Value{kind: Bool, num: 1}
	}
	return Value{kind: Bool}
}

func Err(code string) Value { return Value{kind: Error, str: code} }

func (v Value) Kind() Kind    { return v.kind }
func (v Value) IsError() bool { return v.kind == Error }
func (v Value) IsEmpty() bool { return v.kind == Empty }

// Raw is the number held by a Number or Bool value, without coercion.
func (v Value) Raw() float64 { return v.num }

// Code is the error code of an error value, and "" otherwise.
func (v Value) Code() string {
	if v.kind != Error {
		return ""
	}
	return v.str
}

// Number coerces the value for arithmetic. Empty is 0, booleans are 1 and 0,
// text must look like a number. On failure the second result is an error value.
func (v Value) Number() (float64, *Value) {
	switch v.kind {
	case Empty:
		return 0, nil
	case Number, Bool:
		return v.num, nil
	case Text:
		if f, ok := ParseNumber(v.str); ok {
			return f, nil
		}
		e := Err(ErrValue)
		return 0, &e
	}
	e := v
	return 0, &e
}

// Truth coerces the value for IF, AND, OR and NOT.
func (v Value) Truth() (bool, *Value) {
	switch v.kind {
	case Empty:
		return false, nil
	case Number, Bool:
		return v.num != 0, nil
	case Text:
		switch strings.ToUpper(v.str) {
		case "TRUE":
			return true, nil
		case "FALSE":
			return false, nil
		}
		e := Err(ErrValue)
		return false, &e
	}
	e := v
	return false, &e
}

// Text coerces the value for the & operator and text functions.
func (v Value) Text() string {
	switch v.kind {
	case Empty:
		return ""
	case Text, Error:
		return v.str
	}
	return v.Display()
}

// Display is what the cell shows.
func (v Value) Display() string {
	switch v.kind {
	case Number:
		return FormatNumber(v.num)
	case Bool:
		if v.num != 0 {
			return "TRUE"
		}
		return "FALSE"
	}
	return v.str
}

// FormatNumber prints up to 15 significant digits and no trailing zeros,
// so 0.1+0.2 shows as 0.3.
func FormatNumber(f float64) string {
	if f == 0 {
		return "0"
	}
	s := strconv.FormatFloat(f, 'g', 15, 64)
	if strings.ContainsAny(s, "e") {
		mant, exp, _ := strings.Cut(s, "e")
		if strings.Contains(mant, ".") {
			mant = strings.TrimRight(strings.TrimRight(mant, "0"), ".")
		}
		e, _ := strconv.Atoi(exp)
		if e > -5 && e < 15 {
			return strconv.FormatFloat(f, 'f', -1, 64)
		}
		if e < 0 {
			return mant + "E-" + pad2(-e)
		}
		return mant + "E+" + pad2(e)
	}
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

func pad2(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// ParseNumber accepts plain decimals, an optional sign, exponents and a
// trailing percent sign ("12.5%" is 0.125). Thousands separators are allowed
// when they are well placed ("1,250.75").
func ParseNumber(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	scale := 1.0
	if strings.HasSuffix(s, "%") {
		scale, s = 0.01, strings.TrimSpace(s[:len(s)-1])
	}
	if strings.Contains(s, ",") {
		var ok bool
		if s, ok = stripThousands(s); !ok {
			return 0, false
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c == '.' || c == '-' || c == '+' || c == 'e' || c == 'E') {
			return 0, false
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(f, 0) {
		return 0, false
	}
	return f * scale, true
}

func stripThousands(s string) (string, bool) {
	sign := ""
	if s[0] == '-' || s[0] == '+' {
		sign, s = s[:1], s[1:]
	}
	whole, frac, hasFrac := strings.Cut(s, ".")
	groups := strings.Split(whole, ",")
	if len(groups[0]) == 0 || len(groups[0]) > 3 {
		return "", false
	}
	for _, g := range groups[1:] {
		if len(g) != 3 {
			return "", false
		}
	}
	out := sign + strings.Join(groups, "")
	if hasFrac {
		out += "." + frac
	}
	return out, true
}

// Literal interprets what a user typed into a non-formula cell.
func Literal(input string) Value {
	if input == "" {
		return Value{}
	}
	if f, ok := ParseNumber(input); ok {
		return Num(f)
	}
	switch strings.ToUpper(strings.TrimSpace(input)) {
	case "TRUE":
		return Boolean(true)
	case "FALSE":
		return Boolean(false)
	}
	if strings.HasPrefix(input, "'") {
		return Str(input[1:])
	}
	return Str(input)
}

// Compare orders two values for the comparison operators: numbers before
// text before booleans, text compared without regard to case. Empty acts as
// 0 against a number, "" against text and FALSE against a boolean.
func Compare(a, b Value) int {
	a, b = emptyLike(a, b), emptyLike(b, a)
	ra, rb := rank(a.kind), rank(b.kind)
	if ra != rb {
		return sign(ra - rb)
	}
	switch a.kind {
	case Text:
		return strings.Compare(strings.ToLower(a.str), strings.ToLower(b.str))
	default:
		switch {
		case a.num < b.num:
			return -1
		case a.num > b.num:
			return 1
		}
		return 0
	}
}

func emptyLike(v, other Value) Value {
	if v.kind != Empty {
		return v
	}
	switch other.kind {
	case Text:
		return Str("")
	case Bool:
		return Boolean(false)
	}
	return Num(0)
}

func rank(k Kind) int {
	switch k {
	case Number, Empty:
		return 0
	case Text:
		return 1
	}
	return 2
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}

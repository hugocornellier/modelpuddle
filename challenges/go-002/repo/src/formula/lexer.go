package formula

import (
	"fmt"
	"strings"

	"example.com/sheetd/src/value"
)

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokNumber
	tokString
	tokRef   // A1, $A$1
	tokName  // function names, TRUE, FALSE
	tokError // #DIV/0! and friends
	tokOp
	tokLParen
	tokRParen
	tokComma
	tokColon
)

type token struct {
	kind tokenKind
	text string // upper case for refs and names
	pos  int
}

// SyntaxError describes a formula that cannot be parsed.
type SyntaxError struct {
	Pos int
	Msg string
}

func (e *SyntaxError) Error() string { return fmt.Sprintf("formula: %s at offset %d", e.Msg, e.Pos) }

var errorCodes = []string{value.ErrDiv0, value.ErrValue, value.ErrRef, value.ErrName, value.ErrNum, value.ErrNA, value.ErrCycle}

func lex(src string) ([]token, error) {
	var out []token
	i := 0
	for i < len(src) {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c >= '0' && c <= '9' || c == '.':
			start := i
			i = scanNumber(src, i)
			out = append(out, token{tokNumber, src[start:i], start})
		case c == '"':
			text, next, err := scanString(src, i)
			if err != nil {
				return nil, err
			}
			out = append(out, token{tokString, text, i})
			i = next
		case c == '#':
			code := ""
			for _, e := range errorCodes {
				if strings.HasPrefix(strings.ToUpper(src[i:]), e) {
					code = e
					break
				}
			}
			if code == "" {
				return nil, &SyntaxError{i, "unknown error code"}
			}
			out = append(out, token{tokError, code, i})
			i += len(code)
		case c == '$' || isAlpha(c) || c == '_':
			start := i
			i = scanWord(src, i)
			word := strings.ToUpper(src[start:i])
			kind := tokName
			if looksLikeRef(word) && !(i < len(src) && src[i] == '(') {
				kind = tokRef
			} else if strings.Contains(word, "$") {
				return nil, &SyntaxError{start, "bad reference " + word}
			}
			out = append(out, token{kind, word, start})
		case c == '(':
			out = append(out, token{tokLParen, "(", i})
			i++
		case c == ')':
			out = append(out, token{tokRParen, ")", i})
			i++
		case c == ',' || c == ';':
			out = append(out, token{tokComma, ",", i})
			i++
		case c == ':':
			out = append(out, token{tokColon, ":", i})
			i++
		case c == '<' || c == '>':
			op := string(c)
			if i+1 < len(src) && (src[i+1] == '=' || c == '<' && src[i+1] == '>') {
				op = src[i : i+2]
			}
			out = append(out, token{tokOp, op, i})
			i += len(op)
		case strings.IndexByte("+-*/^&=%", c) >= 0:
			out = append(out, token{tokOp, string(c), i})
			i++
		default:
			return nil, &SyntaxError{i, fmt.Sprintf("unexpected %q", c)}
		}
	}
	return append(out, token{tokEOF, "", len(src)}), nil
}

func scanNumber(src string, i int) int {
	for i < len(src) && (src[i] >= '0' && src[i] <= '9' || src[i] == '.') {
		i++
	}
	if i < len(src) && (src[i] == 'e' || src[i] == 'E') {
		j := i + 1
		if j < len(src) && (src[j] == '+' || src[j] == '-') {
			j++
		}
		if j < len(src) && src[j] >= '0' && src[j] <= '9' {
			for j < len(src) && src[j] >= '0' && src[j] <= '9' {
				j++
			}
			i = j
		}
	}
	return i
}

func scanString(src string, i int) (string, int, error) {
	var b strings.Builder
	start := i
	i++
	for i < len(src) {
		if src[i] == '"' {
			if i+1 < len(src) && src[i+1] == '"' {
				b.WriteByte('"')
				i += 2
				continue
			}
			return b.String(), i + 1, nil
		}
		b.WriteByte(src[i])
		i++
	}
	return "", 0, &SyntaxError{start, "unterminated string"}
}

func scanWord(src string, i int) int {
	for i < len(src) && (isAlpha(src[i]) || src[i] >= '0' && src[i] <= '9' || src[i] == '$' || src[i] == '_' || src[i] == '.') {
		i++
	}
	return i
}

// looksLikeRef matches letters and digits with optional $ markers: A1, $B$2.
func looksLikeRef(w string) bool {
	i := 0
	if i < len(w) && w[i] == '$' {
		i++
	}
	letters := i
	for i < len(w) && isAlpha(w[i]) {
		i++
	}
	if i == letters || i-letters > 3 {
		return false
	}
	if i < len(w) && w[i] == '$' {
		i++
	}
	digits := i
	for i < len(w) && w[i] >= '0' && w[i] <= '9' {
		i++
	}
	return i == len(w) && i > digits
}

func isAlpha(c byte) bool { return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }

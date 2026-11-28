package formula

import (
	"strconv"

	"example.com/sheetd/src/cell"
)

// Binary operator precedence, loosest first. Unary signs and the postfix %
// bind tighter than any of these, so -2^2 is 4, as in most spreadsheets.
var precedence = map[string]int{
	"=": 1, "<>": 1, "<": 1, "<=": 1, ">": 1, ">=": 1,
	"&": 2,
	"+": 3, "-": 3,
	"*": 4, "/": 4,
	"^": 5,
}

// unaryPrec is above every binary operator: a binary operand of a sign or
// % needs parentheses when formatted.
const unaryPrec = 6

const maxDepth = 100

type parser struct {
	toks  []token
	pos   int
	depth int
}

// Parse reads formula text without the leading =.
func Parse(src string) (Node, error) {
	toks, err := lex(src)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks}
	if p.peek().kind == tokEOF {
		return nil, &SyntaxError{0, "empty formula"}
	}
	n, err := p.expr(1)
	if err != nil {
		return nil, err
	}
	if t := p.peek(); t.kind != tokEOF {
		return nil, &SyntaxError{t.pos, "unexpected " + strconv.Quote(t.text)}
	}
	return n, nil
}

func (p *parser) peek() token { return p.toks[p.pos] }

func (p *parser) next() token {
	t := p.toks[p.pos]
	if t.kind != tokEOF {
		p.pos++
	}
	return t
}

func (p *parser) expect(kind tokenKind, what string) (token, error) {
	t := p.next()
	if t.kind != kind {
		return t, &SyntaxError{t.pos, "expected " + what}
	}
	return t, nil
}

func (p *parser) expr(minPrec int) (Node, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxDepth {
		return nil, &SyntaxError{p.peek().pos, "formula nested too deeply"}
	}
	left, err := p.unary()
	if err != nil {
		return nil, err
	}
	for {
		t := p.peek()
		prec, ok := precedence[t.text]
		if t.kind != tokOp || !ok || prec < minPrec {
			return left, nil
		}
		p.next()
		nextMin := prec + 1
		if t.text == "^" {
			nextMin = prec // right associative
		}
		right, err := p.expr(nextMin)
		if err != nil {
			return nil, err
		}
		left = &Binary{Op: t.text, L: left, R: right}
	}
}

func (p *parser) unary() (Node, error) {
	if t := p.peek(); t.kind == tokOp && (t.text == "-" || t.text == "+") {
		p.next()
		p.depth++
		defer func() { p.depth-- }()
		if p.depth > maxDepth {
			return nil, &SyntaxError{t.pos, "formula nested too deeply"}
		}
		x, err := p.unary()
		if err != nil {
			return nil, err
		}
		return &Unary{Op: t.text, X: x}, nil
	}
	x, err := p.primary()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokOp && p.peek().text == "%" {
		p.next()
		x = &Percent{X: x}
	}
	return x, nil
}

func (p *parser) primary() (Node, error) {
	t := p.next()
	switch t.kind {
	case tokNumber:
		f, err := strconv.ParseFloat(t.text, 64)
		if err != nil {
			return nil, &SyntaxError{t.pos, "bad number " + t.text}
		}
		return &NumberLit{Value: f}, nil
	case tokString:
		return &StringLit{Value: t.text}, nil
	case tokError:
		return &ErrorLit{Code: t.text}, nil
	case tokRef:
		from, err := cell.Parse(t.text)
		if err != nil {
			return nil, &SyntaxError{t.pos, "bad reference " + t.text}
		}
		if p.peek().kind != tokColon {
			return &Ref{Addr: from}, nil
		}
		p.next()
		end, err := p.expect(tokRef, "a cell after ':'")
		if err != nil {
			return nil, err
		}
		to, err := cell.Parse(end.text)
		if err != nil {
			return nil, &SyntaxError{end.pos, "bad reference " + end.text}
		}
		if cell.NewRange(from, to).Size() > cell.MaxRangeCells {
			return nil, &SyntaxError{t.pos, "range too large"}
		}
		return &RangeRef{From: from, To: to}, nil
	case tokName:
		if p.peek().kind == tokLParen {
			return p.call(t)
		}
		switch t.text {
		case "TRUE":
			return &BoolLit{Value: true}, nil
		case "FALSE":
			return &BoolLit{Value: false}, nil
		}
		return nil, &SyntaxError{t.pos, "unknown name " + t.text}
	case tokLParen:
		x, err := p.expr(1)
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(tokRParen, "')'"); err != nil {
			return nil, err
		}
		return x, nil
	case tokEOF:
		return nil, &SyntaxError{t.pos, "unexpected end of formula"}
	}
	return nil, &SyntaxError{t.pos, "unexpected " + strconv.Quote(t.text)}
}

func (p *parser) call(name token) (Node, error) {
	p.next() // (
	c := &Call{Name: name.text}
	if p.peek().kind == tokRParen {
		p.next()
		return c, nil
	}
	for {
		arg, err := p.expr(1)
		if err != nil {
			return nil, err
		}
		c.Args = append(c.Args, arg)
		t := p.next()
		if t.kind == tokRParen {
			return c, nil
		}
		if t.kind != tokComma {
			return nil, &SyntaxError{t.pos, "expected ',' or ')'"}
		}
	}
}

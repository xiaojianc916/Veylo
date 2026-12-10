package slot

import (
	"fmt"
	"strings"
	"unicode"
)

// Compile parses a When expression. The grammar is deliberately tiny:
//
//	expr    := or
//	or      := and ("||" and)*
//	and     := unary ("&&" unary)*
//	unary   := "!" unary | primary
//	primary := "(" expr ")" | compare
//	compare := operand (("=="|"!=") operand)?
//	operand := ident | string | "true" | "false"
//
// Identifiers read Context.Values; a missing or empty value is false, and
// "true"/"1"/"yes" are true. Anything else is a compile error and the
// contribution is rejected, so a typo cannot silently hide a button forever.
func Compile(src string) (func(Context) bool, error) {
	p := &parser{src: src}
	expr, err := p.parseOr()
	if err != nil {
		return nil, err
	}
	p.skipSpace()
	if p.pos != len(p.src) {
		return nil, fmt.Errorf("unexpected %q at %d", p.src[p.pos:], p.pos)
	}
	return func(ctx Context) bool {
		return expr(ctx)
	}, nil
}

type expr func(Context) bool

type parser struct {
	src string
	pos int
}

func (p *parser) skipSpace() {
	for p.pos < len(p.src) && unicode.IsSpace(rune(p.src[p.pos])) {
		p.pos++
	}
}

func (p *parser) peek(op string) bool {
	p.skipSpace()
	return strings.HasPrefix(p.src[p.pos:], op)
}

func (p *parser) take(op string) bool {
	if p.peek(op) {
		p.pos += len(op)
		return true
	}
	return false
}

func (p *parser) parseOr() (expr, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.take("||") {
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		l := left
		left = func(ctx Context) bool { return l(ctx) || right(ctx) }
	}
	return left, nil
}

func (p *parser) parseAnd() (expr, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for p.take("&&") {
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		l := left
		left = func(ctx Context) bool { return l(ctx) && right(ctx) }
	}
	return left, nil
}

func (p *parser) parseUnary() (expr, error) {
	if p.take("!") {
		if p.peek("=") {
			return nil, fmt.Errorf("unexpected !=")
		}
		inner, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return func(ctx Context) bool { return !inner(ctx) }, nil
	}
	return p.parsePrimary()
}

func (p *parser) parsePrimary() (expr, error) {
	p.skipSpace()
	if p.take("(") {
		inner, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		p.skipSpace()
		if !p.take(")") {
			return nil, fmt.Errorf("missing )")
		}
		return inner, nil
	}
	return p.parseCompare()
}

func (p *parser) parseCompare() (expr, error) {
	left, err := p.parseOperand()
	if err != nil {
		return nil, err
	}
	p.skipSpace()
	var negate bool
	switch {
	case p.take("=="):
		negate = false
	case p.take("!="):
		negate = true
	default:
		return func(ctx Context) bool { return truthy(left(ctx)) }, nil
	}
	right, err := p.parseOperand()
	if err != nil {
		return nil, err
	}
	return func(ctx Context) bool {
		eq := left(ctx) == right(ctx)
		if negate {
			return !eq
		}
		return eq
	}, nil
}

type operand func(Context) string

// truthy interprets a bare operand: "true", "1" and "yes" are true and an
// empty value is false.
func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1", "yes":
		return true
	}
	return false
}

func (p *parser) parseOperand() (operand, error) {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return nil, fmt.Errorf("unexpected end")
	}
	if p.src[p.pos] == '\'' || p.src[p.pos] == '"' {
		quote := p.src[p.pos]
		p.pos++
		start := p.pos
		for p.pos < len(p.src) && p.src[p.pos] != quote {
			p.pos++
		}
		if p.pos >= len(p.src) {
			return nil, fmt.Errorf("unterminated string")
		}
		value := p.src[start:p.pos]
		p.pos++
		return func(Context) string { return value }, nil
	}
	start := p.pos
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '.' || c == '-' {
			p.pos++
			continue
		}
		break
	}
	if start == p.pos {
		return nil, fmt.Errorf("unexpected %q", p.src[p.pos:])
	}
	ident := p.src[start:p.pos]
	if ident == "true" || ident == "false" {
		return func(Context) string { return ident }, nil
	}
	return func(ctx Context) string {
		// An unset value is the empty string: `x != ''` must be false, and a
		// bare x is false as truthy("") is. Mapping it to "false" made every
		// `x != ''` condition true, which is how a tool renderer registered
		// for a display payload drew an empty card for every tool call.
		// An unset value is the empty string: `x != ''` must be false, and a
		// bare x is false as truthy("") is. Mapping it to "false" made every
		// `x != ''` condition true, which is how a tool renderer registered
		// for a display payload drew an empty card for every tool call.
		return ctx.Get(ident)
	}, nil
}

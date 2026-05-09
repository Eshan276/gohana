package parser

import (
	"fmt"
	"strings"
	"unicode"
)

type tokKind int

const (
	tkEOF tokKind = iota
	tkIdent
	tkKeyword
	tkInt
	tkFloat
	tkString
	tkPunct // ( ) , ; *
	tkOp    // = != <> < <= > >= + - * /
)

type token struct {
	kind tokKind
	val  string
	pos  int
}

var keywords = map[string]bool{
	"SELECT": true, "FROM": true, "WHERE": true, "AND": true, "OR": true,
	"NOT": true, "BETWEEN": true, "GROUP": true, "BY": true, "ORDER": true,
	"ASC": true, "DESC": true, "INSERT": true, "INTO": true, "VALUES": true,
	"CREATE": true, "TABLE": true, "UPDATE": true, "SET": true, "DELETE": true,
	"AS": true, "DATE": true, "INT": true, "INTEGER": true, "BIGINT": true,
	"FLOAT": true, "DOUBLE": true, "REAL": true, "NUMERIC": true, "DECIMAL": true,
	"STRING": true, "TEXT": true, "VARCHAR": true, "CHAR": true,
	"INT64": true, "FLOAT64": true,
	"INTERVAL": true, "DAY": true,
}

type lexer struct {
	src string
	pos int
}

func newLexer(s string) *lexer { return &lexer{src: s} }

func (l *lexer) peek() byte {
	if l.pos >= len(l.src) {
		return 0
	}
	return l.src[l.pos]
}

func (l *lexer) peekAt(off int) byte {
	if l.pos+off >= len(l.src) {
		return 0
	}
	return l.src[l.pos+off]
}

// skipWhitespaceAndComments consumes spaces and -- line comments.
func (l *lexer) skipWhitespaceAndComments() {
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		if unicode.IsSpace(rune(c)) {
			l.pos++
			continue
		}
		if c == '-' && l.peekAt(1) == '-' {
			for l.pos < len(l.src) && l.src[l.pos] != '\n' {
				l.pos++
			}
			continue
		}
		return
	}
}

func (l *lexer) next() (token, error) {
	l.skipWhitespaceAndComments()
	if l.pos >= len(l.src) {
		return token{kind: tkEOF, pos: l.pos}, nil
	}
	start := l.pos
	c := l.src[l.pos]

	// Identifier or keyword.
	if isIdentStart(c) {
		l.pos++
		for l.pos < len(l.src) && isIdentCont(l.src[l.pos]) {
			l.pos++
		}
		raw := l.src[start:l.pos]
		upper := strings.ToUpper(raw)
		if keywords[upper] {
			return token{kind: tkKeyword, val: upper, pos: start}, nil
		}
		return token{kind: tkIdent, val: raw, pos: start}, nil
	}

	// Number.
	if isDigit(c) || (c == '.' && isDigit(l.peekAt(1))) {
		isFloat := false
		for l.pos < len(l.src) && isDigit(l.src[l.pos]) {
			l.pos++
		}
		if l.pos < len(l.src) && l.src[l.pos] == '.' {
			isFloat = true
			l.pos++
			for l.pos < len(l.src) && isDigit(l.src[l.pos]) {
				l.pos++
			}
		}
		if l.pos < len(l.src) && (l.src[l.pos] == 'e' || l.src[l.pos] == 'E') {
			isFloat = true
			l.pos++
			if l.pos < len(l.src) && (l.src[l.pos] == '+' || l.src[l.pos] == '-') {
				l.pos++
			}
			for l.pos < len(l.src) && isDigit(l.src[l.pos]) {
				l.pos++
			}
		}
		val := l.src[start:l.pos]
		if isFloat {
			return token{kind: tkFloat, val: val, pos: start}, nil
		}
		return token{kind: tkInt, val: val, pos: start}, nil
	}

	// String literal: single-quoted; '' is an escaped quote.
	if c == '\'' {
		l.pos++
		var b strings.Builder
		for l.pos < len(l.src) {
			if l.src[l.pos] == '\'' {
				if l.peekAt(1) == '\'' {
					b.WriteByte('\'')
					l.pos += 2
					continue
				}
				l.pos++
				return token{kind: tkString, val: b.String(), pos: start}, nil
			}
			b.WriteByte(l.src[l.pos])
			l.pos++
		}
		return token{}, fmt.Errorf("unterminated string at pos %d", start)
	}

	// Operators / punctuation.
	switch c {
	case '(', ')', ',', ';':
		l.pos++
		return token{kind: tkPunct, val: string(c), pos: start}, nil
	case '*', '+', '-', '/':
		l.pos++
		return token{kind: tkOp, val: string(c), pos: start}, nil
	case '=':
		l.pos++
		return token{kind: tkOp, val: "=", pos: start}, nil
	case '!':
		if l.peekAt(1) == '=' {
			l.pos += 2
			return token{kind: tkOp, val: "!=", pos: start}, nil
		}
	case '<':
		if l.peekAt(1) == '=' {
			l.pos += 2
			return token{kind: tkOp, val: "<=", pos: start}, nil
		}
		if l.peekAt(1) == '>' {
			l.pos += 2
			return token{kind: tkOp, val: "!=", pos: start}, nil
		}
		l.pos++
		return token{kind: tkOp, val: "<", pos: start}, nil
	case '>':
		if l.peekAt(1) == '=' {
			l.pos += 2
			return token{kind: tkOp, val: ">=", pos: start}, nil
		}
		l.pos++
		return token{kind: tkOp, val: ">", pos: start}, nil
	}
	return token{}, fmt.Errorf("unexpected character %q at pos %d", c, start)
}

func isIdentStart(c byte) bool { return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }
func isIdentCont(c byte) bool  { return isIdentStart(c) || isDigit(c) }
func isDigit(c byte) bool      { return c >= '0' && c <= '9' }

// tokenize returns all tokens up to EOF (excluding the EOF sentinel).
func tokenize(s string) ([]token, error) {
	l := newLexer(s)
	var out []token
	for {
		t, err := l.next()
		if err != nil {
			return nil, err
		}
		if t.kind == tkEOF {
			return out, nil
		}
		out = append(out, t)
	}
}

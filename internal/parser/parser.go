package parser

import (
	"fmt"
	"strconv"
	"strings"

	"gohana/internal/types"
)

// Parse parses a single SQL statement. A trailing semicolon is allowed.
func Parse(sql string) (Statement, error) {
	toks, err := tokenize(sql)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks}
	stmt, err := p.parseStmt()
	if err != nil {
		return nil, err
	}
	if !p.eof() && !(p.peek().kind == tkPunct && p.peek().val == ";") {
		return nil, fmt.Errorf("unexpected token %q after statement", p.peek().val)
	}
	return stmt, nil
}

type parser struct {
	toks []token
	pos  int
}

func (p *parser) peek() token {
	if p.pos >= len(p.toks) {
		return token{kind: tkEOF}
	}
	return p.toks[p.pos]
}

func (p *parser) advance() token {
	t := p.peek()
	p.pos++
	return t
}

func (p *parser) eof() bool { return p.pos >= len(p.toks) }

func (p *parser) expectKw(kw string) error {
	t := p.peek()
	if t.kind != tkKeyword || t.val != kw {
		return fmt.Errorf("expected keyword %s, got %q", kw, t.val)
	}
	p.advance()
	return nil
}

func (p *parser) expectPunct(c string) error {
	t := p.peek()
	if t.kind != tkPunct || t.val != c {
		return fmt.Errorf("expected %q, got %q", c, t.val)
	}
	p.advance()
	return nil
}

func (p *parser) parseStmt() (Statement, error) {
	t := p.peek()
	if t.kind != tkKeyword {
		return nil, fmt.Errorf("expected statement, got %q", t.val)
	}
	switch t.val {
	case "SELECT":
		return p.parseSelect()
	case "INSERT":
		return p.parseInsert()
	case "CREATE":
		return p.parseCreate()
	case "UPDATE":
		return p.parseUpdate()
	case "DELETE":
		return p.parseDelete()
	}
	return nil, fmt.Errorf("unsupported statement: %s", t.val)
}

// ----- CREATE TABLE -----

func (p *parser) parseCreate() (Statement, error) {
	if err := p.expectKw("CREATE"); err != nil {
		return nil, err
	}
	if err := p.expectKw("TABLE"); err != nil {
		return nil, err
	}
	t := p.advance()
	if t.kind != tkIdent {
		return nil, fmt.Errorf("expected table name, got %q", t.val)
	}
	name := t.val
	if err := p.expectPunct("("); err != nil {
		return nil, err
	}
	var cols []types.ColumnDef
	for {
		nameTok := p.advance()
		if nameTok.kind != tkIdent {
			return nil, fmt.Errorf("expected column name, got %q", nameTok.val)
		}
		typeTok := p.advance()
		if typeTok.kind != tkKeyword && typeTok.kind != tkIdent {
			return nil, fmt.Errorf("expected column type, got %q", typeTok.val)
		}
		ct, err := types.ParseColumnType(strings.ToUpper(typeTok.val))
		if err != nil {
			return nil, err
		}
		// Optional (precision[, scale]) — we don't store it for FLOAT64/INT64.
		if p.peek().kind == tkPunct && p.peek().val == "(" {
			p.advance()
			depth := 1
			for depth > 0 && !p.eof() {
				tt := p.advance()
				if tt.kind == tkPunct && tt.val == "(" {
					depth++
				} else if tt.kind == tkPunct && tt.val == ")" {
					depth--
				}
			}
		}
		cols = append(cols, types.ColumnDef{Name: nameTok.val, Type: ct})
		nx := p.peek()
		if nx.kind == tkPunct && nx.val == "," {
			p.advance()
			continue
		}
		break
	}
	if err := p.expectPunct(")"); err != nil {
		return nil, err
	}
	return &CreateTableStmt{Name: name, Columns: cols}, nil
}

// ----- INSERT -----

func (p *parser) parseInsert() (Statement, error) {
	if err := p.expectKw("INSERT"); err != nil {
		return nil, err
	}
	if err := p.expectKw("INTO"); err != nil {
		return nil, err
	}
	t := p.advance()
	if t.kind != tkIdent {
		return nil, fmt.Errorf("expected table name, got %q", t.val)
	}
	name := t.val
	stmt := &InsertStmt{Table: name}
	// Optional column list.
	if p.peek().kind == tkPunct && p.peek().val == "(" {
		p.advance()
		for {
			ct := p.advance()
			if ct.kind != tkIdent {
				return nil, fmt.Errorf("expected column name, got %q", ct.val)
			}
			stmt.Columns = append(stmt.Columns, ct.val)
			nx := p.peek()
			if nx.kind == tkPunct && nx.val == "," {
				p.advance()
				continue
			}
			break
		}
		if err := p.expectPunct(")"); err != nil {
			return nil, err
		}
	}
	if err := p.expectKw("VALUES"); err != nil {
		return nil, err
	}
	for {
		if err := p.expectPunct("("); err != nil {
			return nil, err
		}
		var row []Expr
		for {
			e, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			row = append(row, e)
			nx := p.peek()
			if nx.kind == tkPunct && nx.val == "," {
				p.advance()
				continue
			}
			break
		}
		if err := p.expectPunct(")"); err != nil {
			return nil, err
		}
		stmt.Rows = append(stmt.Rows, row)
		nx := p.peek()
		if nx.kind == tkPunct && nx.val == "," {
			p.advance()
			continue
		}
		break
	}
	return stmt, nil
}

// ----- SELECT -----

func (p *parser) parseSelect() (Statement, error) {
	if err := p.expectKw("SELECT"); err != nil {
		return nil, err
	}
	stmt := &SelectStmt{}
	for {
		// Allow `*` as a select item (returns all columns).
		if p.peek().kind == tkOp && p.peek().val == "*" {
			// Could be COUNT(*) handled in primary, but at top level
			// "SELECT *" is fine.
			p.advance()
			stmt.Items = append(stmt.Items, SelectItem{Expr: StarLit{}})
		} else {
			e, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			alias := ""
			if p.peek().kind == tkKeyword && p.peek().val == "AS" {
				p.advance()
				at := p.advance()
				if at.kind != tkIdent {
					return nil, fmt.Errorf("expected alias, got %q", at.val)
				}
				alias = at.val
			} else if p.peek().kind == tkIdent {
				// implicit alias: <expr> <ident>
				alias = p.advance().val
			}
			stmt.Items = append(stmt.Items, SelectItem{Expr: e, Alias: alias})
		}
		nx := p.peek()
		if nx.kind == tkPunct && nx.val == "," {
			p.advance()
			continue
		}
		break
	}
	if err := p.expectKw("FROM"); err != nil {
		return nil, err
	}
	tnTok := p.advance()
	if tnTok.kind != tkIdent {
		return nil, fmt.Errorf("expected table name, got %q", tnTok.val)
	}
	stmt.From = tnTok.val
	if p.peek().kind == tkKeyword && p.peek().val == "WHERE" {
		p.advance()
		w, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		stmt.Where = w
	}
	if p.peek().kind == tkKeyword && p.peek().val == "GROUP" {
		p.advance()
		if err := p.expectKw("BY"); err != nil {
			return nil, err
		}
		for {
			gt := p.advance()
			if gt.kind != tkIdent {
				return nil, fmt.Errorf("expected column name in GROUP BY, got %q", gt.val)
			}
			stmt.GroupBy = append(stmt.GroupBy, gt.val)
			if p.peek().kind == tkPunct && p.peek().val == "," {
				p.advance()
				continue
			}
			break
		}
	}
	if p.peek().kind == tkKeyword && p.peek().val == "ORDER" {
		p.advance()
		if err := p.expectKw("BY"); err != nil {
			return nil, err
		}
		for {
			oe, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			desc := false
			if p.peek().kind == tkKeyword && p.peek().val == "ASC" {
				p.advance()
			} else if p.peek().kind == tkKeyword && p.peek().val == "DESC" {
				p.advance()
				desc = true
			}
			stmt.OrderBy = append(stmt.OrderBy, OrderItem{Expr: oe, Desc: desc})
			if p.peek().kind == tkPunct && p.peek().val == "," {
				p.advance()
				continue
			}
			break
		}
	}
	return stmt, nil
}

// ----- UPDATE -----

func (p *parser) parseUpdate() (Statement, error) {
	if err := p.expectKw("UPDATE"); err != nil {
		return nil, err
	}
	tt := p.advance()
	if tt.kind != tkIdent {
		return nil, fmt.Errorf("expected table name, got %q", tt.val)
	}
	stmt := &UpdateStmt{Table: tt.val}
	if err := p.expectKw("SET"); err != nil {
		return nil, err
	}
	for {
		ct := p.advance()
		if ct.kind != tkIdent {
			return nil, fmt.Errorf("expected column name, got %q", ct.val)
		}
		eq := p.advance()
		if eq.kind != tkOp || eq.val != "=" {
			return nil, fmt.Errorf("expected =, got %q", eq.val)
		}
		v, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		stmt.Assignments = append(stmt.Assignments, Assignment{Column: ct.val, Value: v})
		if p.peek().kind == tkPunct && p.peek().val == "," {
			p.advance()
			continue
		}
		break
	}
	if p.peek().kind == tkKeyword && p.peek().val == "WHERE" {
		p.advance()
		w, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		stmt.Where = w
	}
	return stmt, nil
}

// ----- DELETE -----

func (p *parser) parseDelete() (Statement, error) {
	if err := p.expectKw("DELETE"); err != nil {
		return nil, err
	}
	if err := p.expectKw("FROM"); err != nil {
		return nil, err
	}
	tt := p.advance()
	if tt.kind != tkIdent {
		return nil, fmt.Errorf("expected table name, got %q", tt.val)
	}
	stmt := &DeleteStmt{Table: tt.val}
	if p.peek().kind == tkKeyword && p.peek().val == "WHERE" {
		p.advance()
		w, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		stmt.Where = w
	}
	return stmt, nil
}

// ----- Expressions: precedence-climbing parser -----
//
// Precedence (low to high):
//   OR
//   AND
//   NOT (unary, not yet supported beyond parens)
//   = != < <= > >= BETWEEN
//   + -
//   * /
//   primary

func (p *parser) parseExpr() (Expr, error) { return p.parseOr() }

func (p *parser) parseOr() (Expr, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tkKeyword && p.peek().val == "OR" {
		p.advance()
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = BinaryOp{Op: "OR", Left: left, Right: right}
	}
	return left, nil
}

func (p *parser) parseAnd() (Expr, error) {
	left, err := p.parseCompare()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tkKeyword && p.peek().val == "AND" {
		p.advance()
		right, err := p.parseCompare()
		if err != nil {
			return nil, err
		}
		left = BinaryOp{Op: "AND", Left: left, Right: right}
	}
	return left, nil
}

func (p *parser) parseCompare() (Expr, error) {
	left, err := p.parseAddSub()
	if err != nil {
		return nil, err
	}
	t := p.peek()
	if t.kind == tkOp && (t.val == "=" || t.val == "!=" || t.val == "<" || t.val == "<=" || t.val == ">" || t.val == ">=") {
		op := t.val
		p.advance()
		right, err := p.parseAddSub()
		if err != nil {
			return nil, err
		}
		return BinaryOp{Op: op, Left: left, Right: right}, nil
	}
	if t.kind == tkKeyword && t.val == "BETWEEN" {
		p.advance()
		lo, err := p.parseAddSub()
		if err != nil {
			return nil, err
		}
		if err := p.expectKw("AND"); err != nil {
			return nil, err
		}
		hi, err := p.parseAddSub()
		if err != nil {
			return nil, err
		}
		return BetweenOp{Expr: left, Low: lo, High: hi}, nil
	}
	return left, nil
}

func (p *parser) parseAddSub() (Expr, error) {
	left, err := p.parseMulDiv()
	if err != nil {
		return nil, err
	}
	for {
		t := p.peek()
		if t.kind == tkOp && (t.val == "+" || t.val == "-") {
			op := t.val
			p.advance()
			right, err := p.parseMulDiv()
			if err != nil {
				return nil, err
			}
			left = BinaryOp{Op: op, Left: left, Right: right}
			continue
		}
		break
	}
	return left, nil
}

func (p *parser) parseMulDiv() (Expr, error) {
	left, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	for {
		t := p.peek()
		if t.kind == tkOp && (t.val == "*" || t.val == "/") {
			op := t.val
			p.advance()
			right, err := p.parsePrimary()
			if err != nil {
				return nil, err
			}
			left = BinaryOp{Op: op, Left: left, Right: right}
			continue
		}
		break
	}
	return left, nil
}

func (p *parser) parsePrimary() (Expr, error) {
	t := p.peek()
	switch t.kind {
	case tkInt:
		p.advance()
		v, err := strconv.ParseInt(t.val, 10, 64)
		if err != nil {
			return nil, err
		}
		return IntLit{V: v}, nil
	case tkFloat:
		p.advance()
		v, err := strconv.ParseFloat(t.val, 64)
		if err != nil {
			return nil, err
		}
		return FloatLit{V: v}, nil
	case tkString:
		p.advance()
		return StringLit{V: t.val}, nil
	case tkPunct:
		if t.val == "(" {
			p.advance()
			e, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			if err := p.expectPunct(")"); err != nil {
				return nil, err
			}
			return e, nil
		}
	case tkOp:
		if t.val == "-" {
			p.advance()
			inner, err := p.parsePrimary()
			if err != nil {
				return nil, err
			}
			// fold unary minus into literal where possible
			switch v := inner.(type) {
			case IntLit:
				return IntLit{V: -v.V}, nil
			case FloatLit:
				return FloatLit{V: -v.V}, nil
			}
			return BinaryOp{Op: "-", Left: IntLit{V: 0}, Right: inner}, nil
		}
	case tkKeyword:
		if t.val == "DATE" {
			p.advance()
			st := p.advance()
			if st.kind != tkString {
				return nil, fmt.Errorf("expected date string after DATE, got %q", st.val)
			}
			d, err := types.ParseDate(st.val)
			if err != nil {
				return nil, err
			}
			return DateLit{V: d}, nil
		}
	case tkIdent:
		// Could be a column ref or a function call.
		name := t.val
		p.advance()
		upper := strings.ToUpper(name)
		if p.peek().kind == tkPunct && p.peek().val == "(" {
			p.advance()
			// Aggregate functions only.
			if !isAggFunc(upper) {
				return nil, fmt.Errorf("unsupported function %s", name)
			}
			if p.peek().kind == tkOp && p.peek().val == "*" {
				p.advance()
				if err := p.expectPunct(")"); err != nil {
					return nil, err
				}
				if upper != "COUNT" {
					return nil, fmt.Errorf("only COUNT(*) is supported")
				}
				return AggCall{Func: upper, Star: true}, nil
			}
			arg, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			if err := p.expectPunct(")"); err != nil {
				return nil, err
			}
			return AggCall{Func: upper, Arg: arg}, nil
		}
		return ColumnRef{Name: name}, nil
	}
	return nil, fmt.Errorf("unexpected token %q in expression", t.val)
}

func isAggFunc(name string) bool {
	switch name {
	case "SUM", "AVG", "COUNT", "MIN", "MAX":
		return true
	}
	return false
}

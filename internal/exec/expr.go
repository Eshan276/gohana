package exec

import (
	"fmt"

	"gohana/internal/parser"
	"gohana/internal/storage"
	"gohana/internal/types"
)

// CompiledExpr represents an expression bound to a specific table's schema.
// Column references are resolved to column indices for fast access.
//
// The interpretation is deliberately small: at runtime we walk this tree per row.
// The hot paths (filter, hash-agg key) bypass this and dispatch directly on
// concrete typed columns — see filter.go.
type CompiledExpr struct {
	Op        string // "" for literals/refs; otherwise = != < <= > >= AND OR + - * / BETWEEN
	Kind      ExprKind
	ColIdx    int
	I64       int64
	F64       float64
	Str       string
	StrCode   uint32 // for STRING column equality, pre-encoded against the dict
	StrCodeOK bool
	D32       int32
	Type      types.ColumnType // result type
	L, R      *CompiledExpr    // for binary
	Hi        *CompiledExpr    // for BETWEEN: between L and Hi
	Args      []*CompiledExpr  // unused in current set
}

type ExprKind int

const (
	ExprColRef ExprKind = iota
	ExprIntLit
	ExprFloatLit
	ExprStringLit
	ExprDateLit
	ExprBinary
	ExprBetween
)

func Compile(e parser.Expr, tbl *storage.Table) (*CompiledExpr, error) {
	switch v := e.(type) {
	case parser.ColumnRef:
		idx := tbl.Schema.IndexOf(v.Name)
		if idx < 0 {
			return nil, fmt.Errorf("unknown column %s", v.Name)
		}
		return &CompiledExpr{Kind: ExprColRef, ColIdx: idx, Type: tbl.Schema.Columns[idx].Type}, nil
	case parser.IntLit:
		return &CompiledExpr{Kind: ExprIntLit, I64: v.V, Type: types.TypeInt64}, nil
	case parser.FloatLit:
		return &CompiledExpr{Kind: ExprFloatLit, F64: v.V, Type: types.TypeFloat64}, nil
	case parser.StringLit:
		return &CompiledExpr{Kind: ExprStringLit, Str: v.V, Type: types.TypeString}, nil
	case parser.DateLit:
		return &CompiledExpr{Kind: ExprDateLit, D32: v.V, Type: types.TypeDate}, nil
	case parser.BinaryOp:
		l, err := Compile(v.Left, tbl)
		if err != nil {
			return nil, err
		}
		r, err := Compile(v.Right, tbl)
		if err != nil {
			return nil, err
		}
		ce := &CompiledExpr{Kind: ExprBinary, Op: v.Op, L: l, R: r, Type: resultType(v.Op, l.Type, r.Type)}
		// Pre-encode string literals against the dictionary if comparing to a string column.
		// "Not present in dict" is a useful early signal: equality is unsatisfiable.
		if (v.Op == "=" || v.Op == "!=") && l.Kind == ExprColRef && r.Kind == ExprStringLit {
			col := tbl.Columns[l.ColIdx]
			if col.Type == types.TypeString {
				code, ok := col.Dict.Lookup(r.Str)
				ce.R.StrCode = code
				ce.R.StrCodeOK = ok
			}
		}
		return ce, nil
	case parser.BetweenOp:
		ex, err := Compile(v.Expr, tbl)
		if err != nil {
			return nil, err
		}
		lo, err := Compile(v.Low, tbl)
		if err != nil {
			return nil, err
		}
		hi, err := Compile(v.High, tbl)
		if err != nil {
			return nil, err
		}
		return &CompiledExpr{Kind: ExprBetween, L: ex, R: lo, Hi: hi, Type: types.TypeInt64}, nil
	}
	return nil, fmt.Errorf("unsupported expression %T", e)
}

func resultType(op string, l, r types.ColumnType) types.ColumnType {
	switch op {
	case "=", "!=", "<", "<=", ">", ">=", "AND", "OR":
		return types.TypeInt64 // bool as 0/1
	}
	if l == types.TypeFloat64 || r == types.TypeFloat64 {
		return types.TypeFloat64
	}
	return l
}

// EvalFloat evaluates an expression at a specific row, producing a float64.
// Used for SELECT-list arithmetic (e.g. l_extendedprice * (1 - l_discount)).
// Hot path: callers should hoist this out of inner loops where possible.
func (e *CompiledExpr) EvalFloat(tbl *storage.Table, row int) float64 {
	switch e.Kind {
	case ExprColRef:
		col := tbl.Columns[e.ColIdx]
		switch col.Type {
		case types.TypeInt64:
			return float64(col.I64[row])
		case types.TypeFloat64:
			return col.F64[row]
		case types.TypeDate:
			return float64(col.D32[row])
		}
		return 0
	case ExprIntLit:
		return float64(e.I64)
	case ExprFloatLit:
		return e.F64
	case ExprBinary:
		lv := e.L.EvalFloat(tbl, row)
		rv := e.R.EvalFloat(tbl, row)
		switch e.Op {
		case "+":
			return lv + rv
		case "-":
			return lv - rv
		case "*":
			return lv * rv
		case "/":
			if rv == 0 {
				return 0
			}
			return lv / rv
		}
	}
	return 0
}

package exec

import (
	"gohana/internal/storage"
	"gohana/internal/types"
)

// EvalPredicate evaluates a boolean predicate at a given row and returns
// whether the row qualifies. This is the slow generic path. The fast path
// for simple conjunctions of column-vs-literal comparisons is materialized
// by BuildSelectionBitmap below.
func EvalPredicate(e *CompiledExpr, tbl *storage.Table, row int) bool {
	if e == nil {
		return true
	}
	switch e.Kind {
	case ExprBinary:
		switch e.Op {
		case "AND":
			return EvalPredicate(e.L, tbl, row) && EvalPredicate(e.R, tbl, row)
		case "OR":
			return EvalPredicate(e.L, tbl, row) || EvalPredicate(e.R, tbl, row)
		case "=", "!=", "<", "<=", ">", ">=":
			return evalCompare(e, tbl, row)
		}
	case ExprBetween:
		return evalBetween(e, tbl, row)
	}
	return false
}

func evalCompare(e *CompiledExpr, tbl *storage.Table, row int) bool {
	// Fast path: column vs literal where the column is a direct ColRef.
	if e.L.Kind == ExprColRef && isLit(e.R) {
		col := tbl.Columns[e.L.ColIdx]
		switch col.Type {
		case types.TypeInt64:
			rv := litInt64(e.R)
			return cmpInt(col.I64[row], rv, e.Op)
		case types.TypeFloat64:
			rv := litFloat64(e.R)
			return cmpFloat(col.F64[row], rv, e.Op)
		case types.TypeDate:
			rv := litDate(e.R)
			return cmpInt(int64(col.D32[row]), int64(rv), e.Op)
		case types.TypeString:
			// Equality only; range comparison on dict-encoded strings is meaningless.
			if e.R.Kind == ExprStringLit && (e.Op == "=" || e.Op == "!=") {
				if !e.R.StrCodeOK {
					return e.Op == "!="
				}
				eq := uint32(col.D32[row]) == e.R.StrCode
				if e.Op == "=" {
					return eq
				}
				return !eq
			}
		}
	}
	// Float fallback for arithmetic vs literals (e.g. "x+1 > 5").
	lv := e.L.EvalFloat(tbl, row)
	rv := e.R.EvalFloat(tbl, row)
	return cmpFloat(lv, rv, e.Op)
}

func evalBetween(e *CompiledExpr, tbl *storage.Table, row int) bool {
	// Fast path: column BETWEEN lit AND lit
	if e.L.Kind == ExprColRef && isLit(e.R) && isLit(e.Hi) {
		col := tbl.Columns[e.L.ColIdx]
		switch col.Type {
		case types.TypeInt64:
			lo := litInt64(e.R)
			hi := litInt64(e.Hi)
			v := col.I64[row]
			return v >= lo && v <= hi
		case types.TypeFloat64:
			lo := litFloat64(e.R)
			hi := litFloat64(e.Hi)
			v := col.F64[row]
			return v >= lo && v <= hi
		case types.TypeDate:
			lo := int64(litDate(e.R))
			hi := int64(litDate(e.Hi))
			v := int64(col.D32[row])
			return v >= lo && v <= hi
		}
	}
	v := e.L.EvalFloat(tbl, row)
	lo := e.R.EvalFloat(tbl, row)
	hi := e.Hi.EvalFloat(tbl, row)
	return v >= lo && v <= hi
}

func isLit(e *CompiledExpr) bool {
	switch e.Kind {
	case ExprIntLit, ExprFloatLit, ExprStringLit, ExprDateLit:
		return true
	}
	return false
}

func litInt64(e *CompiledExpr) int64 {
	switch e.Kind {
	case ExprIntLit:
		return e.I64
	case ExprFloatLit:
		return int64(e.F64)
	case ExprDateLit:
		return int64(e.D32)
	}
	return 0
}

func litFloat64(e *CompiledExpr) float64 {
	switch e.Kind {
	case ExprIntLit:
		return float64(e.I64)
	case ExprFloatLit:
		return e.F64
	case ExprDateLit:
		return float64(e.D32)
	}
	return 0
}

func litDate(e *CompiledExpr) int32 {
	if e.Kind == ExprDateLit {
		return e.D32
	}
	return int32(litInt64(e))
}

func cmpInt(a, b int64, op string) bool {
	switch op {
	case "=":
		return a == b
	case "!=":
		return a != b
	case "<":
		return a < b
	case "<=":
		return a <= b
	case ">":
		return a > b
	case ">=":
		return a >= b
	}
	return false
}

func cmpFloat(a, b float64, op string) bool {
	switch op {
	case "=":
		return a == b
	case "!=":
		return a != b
	case "<":
		return a < b
	case "<=":
		return a <= b
	case ">":
		return a > b
	case ">=":
		return a >= b
	}
	return false
}

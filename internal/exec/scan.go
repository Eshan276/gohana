package exec

import (
	"gohana/internal/storage"
	"gohana/internal/types"
)

// chunkOverlap returns true if rows in [start,end) for the given column could
// possibly satisfy the predicate, based on zone-map min/max. A "false" result
// means the entire chunk can be skipped — the columnar magic.
//
// We only handle simple conjunctions of column-vs-literal comparisons here.
// Anything else short-circuits to "true" (must scan).
func chunkOverlap(e *CompiledExpr, tbl *storage.Table, chunkIdx int) bool {
	if e == nil {
		return true
	}
	switch e.Kind {
	case ExprBinary:
		if e.Op == "AND" {
			return chunkOverlap(e.L, tbl, chunkIdx) && chunkOverlap(e.R, tbl, chunkIdx)
		}
		if e.Op == "OR" {
			return chunkOverlap(e.L, tbl, chunkIdx) || chunkOverlap(e.R, tbl, chunkIdx)
		}
		// column vs literal
		if e.L.Kind == ExprColRef && isLit(e.R) {
			return rangeOverlap(tbl, e.L.ColIdx, chunkIdx, e.Op, e.R)
		}
	case ExprBetween:
		if e.L.Kind == ExprColRef && isLit(e.R) && isLit(e.Hi) {
			return rangeOverlap(tbl, e.L.ColIdx, chunkIdx, ">=", e.R) &&
				rangeOverlap(tbl, e.L.ColIdx, chunkIdx, "<=", e.Hi)
		}
	}
	return true
}

func rangeOverlap(tbl *storage.Table, colIdx, chunkIdx int, op string, lit *CompiledExpr) bool {
	col := tbl.Columns[colIdx]
	zm := tbl.ZoneMap(colIdx)
	switch col.Type {
	case types.TypeInt64:
		if chunkIdx >= len(zm.MinI64) {
			return true
		}
		mn, mx := zm.MinI64[chunkIdx], zm.MaxI64[chunkIdx]
		v := litInt64(lit)
		return rangeOverlapInt(mn, mx, v, op)
	case types.TypeFloat64:
		if chunkIdx >= len(zm.MinF64) {
			return true
		}
		mn, mx := zm.MinF64[chunkIdx], zm.MaxF64[chunkIdx]
		v := litFloat64(lit)
		return rangeOverlapFloat(mn, mx, v, op)
	case types.TypeDate:
		if chunkIdx >= len(zm.MinD32) {
			return true
		}
		mn, mx := int64(zm.MinD32[chunkIdx]), int64(zm.MaxD32[chunkIdx])
		v := int64(litDate(lit))
		return rangeOverlapInt(mn, mx, v, op)
	}
	return true
}

// rangeOverlapInt: does any value in [mn,mx] satisfy "x op v"?
func rangeOverlapInt(mn, mx, v int64, op string) bool {
	switch op {
	case "=":
		return mn <= v && v <= mx
	case "!=":
		// Only false if every value equals v, which means mn==mx==v.
		return !(mn == v && mx == v)
	case "<":
		return mn < v
	case "<=":
		return mn <= v
	case ">":
		return mx > v
	case ">=":
		return mx >= v
	}
	return true
}

func rangeOverlapFloat(mn, mx, v float64, op string) bool {
	switch op {
	case "=":
		return mn <= v && v <= mx
	case "!=":
		return !(mn == v && mx == v)
	case "<":
		return mn < v
	case "<=":
		return mn <= v
	case ">":
		return mx > v
	case ">=":
		return mx >= v
	}
	return true
}

// ForEachQualifyingRow iterates over rows that survive both the tombstone check
// and the predicate, calling fn for each row index. Skips whole chunks via
// zone maps when possible.
//
// startRow / endRow allow callers (the parallel-scan splitter) to limit work
// to a range. If endRow < 0, scans to the end of the table.
func ForEachQualifyingRow(
	tbl *storage.Table,
	pred *CompiledExpr,
	startRow, endRow int,
	fn func(row int),
) {
	n := tbl.NumRows()
	if endRow < 0 || endRow > n {
		endRow = n
	}
	if startRow < 0 {
		startRow = 0
	}
	tomb := tbl.Tombstones()
	hasDeletes := false
	for _, d := range tomb {
		if d {
			hasDeletes = true
			break
		}
	}
	startCk := startRow / storage.ChunkSize
	endCk := (endRow + storage.ChunkSize - 1) / storage.ChunkSize
	for ck := startCk; ck < endCk; ck++ {
		cs := ck * storage.ChunkSize
		ce := cs + storage.ChunkSize
		if cs < startRow {
			cs = startRow
		}
		if ce > endRow {
			ce = endRow
		}
		if !chunkOverlap(pred, tbl, ck) {
			continue
		}
		if hasDeletes {
			for r := cs; r < ce; r++ {
				if tomb[r] {
					continue
				}
				if EvalPredicate(pred, tbl, r) {
					fn(r)
				}
			}
		} else {
			for r := cs; r < ce; r++ {
				if EvalPredicate(pred, tbl, r) {
					fn(r)
				}
			}
		}
	}
}

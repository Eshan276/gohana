package exec

import (
	"fmt"
	"math"
	"runtime"
	"sort"
	"strings"
	"sync"

	"gohana/internal/parser"
	"gohana/internal/storage"
	"gohana/internal/types"
)

// ParallelThreshold: rows above which scans split across goroutines. Below
// this, the merging overhead dominates the per-core scan win.
var ParallelThreshold = 200_000

// ExecuteSelect runs a SELECT statement against a single table.
func ExecuteSelect(stmt *parser.SelectStmt, tbl *storage.Table) (*Result, error) {
	tbl.RLock()
	defer tbl.RUnlock()

	pred, err := compilePredicate(stmt.Where, tbl)
	if err != nil {
		return nil, err
	}

	hasAgg := false
	for _, it := range stmt.Items {
		if containsAgg(it.Expr) {
			hasAgg = true
			break
		}
	}
	if hasAgg || len(stmt.GroupBy) > 0 {
		return runAggregate(stmt, tbl, pred)
	}
	return runProjection(stmt, tbl, pred)
}

func compilePredicate(where parser.Expr, tbl *storage.Table) (*CompiledExpr, error) {
	if where == nil {
		return nil, nil
	}
	return Compile(where, tbl)
}

func containsAgg(e parser.Expr) bool {
	switch v := e.(type) {
	case parser.AggCall:
		return true
	case parser.BinaryOp:
		return containsAgg(v.Left) || containsAgg(v.Right)
	case parser.BetweenOp:
		return containsAgg(v.Expr) || containsAgg(v.Low) || containsAgg(v.High)
	}
	return false
}

// ----- Projection (no aggregates) -----

func runProjection(stmt *parser.SelectStmt, tbl *storage.Table, pred *CompiledExpr) (*Result, error) {
	type projItem struct {
		isCol  bool
		colIdx int
		expr   *CompiledExpr
		name   string
		t      types.ColumnType
	}
	var items []projItem
	var colNames []string
	var colTypes []types.ColumnType

	for _, it := range stmt.Items {
		if _, ok := it.Expr.(parser.StarLit); ok {
			for i, c := range tbl.Schema.Columns {
				items = append(items, projItem{isCol: true, colIdx: i, name: c.Name, t: c.Type})
				colNames = append(colNames, c.Name)
				colTypes = append(colTypes, c.Type)
			}
			continue
		}
		if cr, ok := it.Expr.(parser.ColumnRef); ok {
			idx := tbl.Schema.IndexOf(cr.Name)
			if idx < 0 {
				return nil, fmt.Errorf("unknown column %s", cr.Name)
			}
			name := cr.Name
			if it.Alias != "" {
				name = it.Alias
			}
			items = append(items, projItem{isCol: true, colIdx: idx, name: name, t: tbl.Schema.Columns[idx].Type})
			colNames = append(colNames, name)
			colTypes = append(colTypes, tbl.Schema.Columns[idx].Type)
			continue
		}
		ce, err := Compile(it.Expr, tbl)
		if err != nil {
			return nil, err
		}
		name := it.Alias
		if name == "" {
			name = "?"
		}
		items = append(items, projItem{expr: ce, name: name, t: types.TypeFloat64})
		colNames = append(colNames, name)
		colTypes = append(colTypes, types.TypeFloat64)
	}

	var rows [][]types.Value
	ForEachQualifyingRow(tbl, pred, 0, -1, func(r int) {
		row := make([]types.Value, len(items))
		for i, it := range items {
			if it.isCol {
				row[i] = tbl.Columns[it.colIdx].ValueAt(r)
			} else {
				row[i] = types.Value{Type: types.TypeFloat64, Float64: it.expr.EvalFloat(tbl, r)}
			}
		}
		rows = append(rows, row)
	})

	if len(stmt.OrderBy) > 0 {
		if err := sortRows(rows, stmt.OrderBy, colNames); err != nil {
			return nil, err
		}
	}
	return &Result{Columns: colNames, Types: colTypes, Rows: rows}, nil
}

func sortRows(rows [][]types.Value, order []parser.OrderItem, projNames []string) error {
	type key struct {
		idx  int
		desc bool
	}
	var keys []key
	for _, oi := range order {
		cr, ok := oi.Expr.(parser.ColumnRef)
		if !ok {
			return fmt.Errorf("ORDER BY only supports column references / select-list aliases")
		}
		idx := -1
		for i, n := range projNames {
			if n == cr.Name {
				idx = i
				break
			}
		}
		if idx < 0 {
			return fmt.Errorf("ORDER BY column %s not in select list", cr.Name)
		}
		keys = append(keys, key{idx: idx, desc: oi.Desc})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		for _, k := range keys {
			c := compareValues(rows[i][k.idx], rows[j][k.idx])
			if c == 0 {
				continue
			}
			if k.desc {
				return c > 0
			}
			return c < 0
		}
		return false
	})
	return nil
}

func compareValues(a, b types.Value) int {
	if a.Type != b.Type {
		return 0
	}
	switch a.Type {
	case types.TypeInt64:
		switch {
		case a.Int64 < b.Int64:
			return -1
		case a.Int64 > b.Int64:
			return 1
		}
	case types.TypeFloat64:
		switch {
		case a.Float64 < b.Float64:
			return -1
		case a.Float64 > b.Float64:
			return 1
		}
	case types.TypeDate:
		switch {
		case a.Date < b.Date:
			return -1
		case a.Date > b.Date:
			return 1
		}
	case types.TypeString:
		return strings.Compare(a.String, b.String)
	}
	return 0
}

// ----- Aggregation -----

type aggKind int

const (
	aggSum aggKind = iota
	aggAvg
	aggCount
	aggMin
	aggMax
)

func parseAggKind(name string) (aggKind, error) {
	switch name {
	case "SUM":
		return aggSum, nil
	case "AVG":
		return aggAvg, nil
	case "COUNT":
		return aggCount, nil
	case "MIN":
		return aggMin, nil
	case "MAX":
		return aggMax, nil
	}
	return 0, fmt.Errorf("unknown aggregate %s", name)
}

type aggSpec struct {
	kind aggKind
	star bool
	arg  *CompiledExpr // nil for COUNT(*)
	key  string        // dedup key built from source positions
}

type aggState struct {
	sum  float64
	cnt  int64
	mn   float64
	mx   float64
	have bool
}

// projTree evaluates a SELECT-list expression in the GROUP BY context, where
// leaves are either the current group's column value or one of the precomputed
// aggregate results.
type projTree struct {
	op    string
	kind  ptKind
	gIdx  int // index into groupCols
	agg   int // index into aggs
	cI    int64
	cF    float64
	cS    string
	cD    int32
	ctype types.ColumnType
	l, r  *projTree
}

type ptKind int

const (
	ptGroupCol ptKind = iota
	ptAgg
	ptConstInt
	ptConstFloat
	ptConstStr
	ptConstDate
	ptBinary
)

func runAggregate(stmt *parser.SelectStmt, tbl *storage.Table, pred *CompiledExpr) (*Result, error) {
	groupCols := make([]int, len(stmt.GroupBy))
	for i, name := range stmt.GroupBy {
		idx := tbl.Schema.IndexOf(name)
		if idx < 0 {
			return nil, fmt.Errorf("unknown group-by column %s", name)
		}
		groupCols[i] = idx
	}

	var aggs []aggSpec
	aggIdx := map[string]int{}

	addAgg := func(call parser.AggCall, key string) (int, error) {
		if i, ok := aggIdx[key]; ok {
			return i, nil
		}
		k, err := parseAggKind(call.Func)
		if err != nil {
			return 0, err
		}
		spec := aggSpec{kind: k, star: call.Star, key: key}
		if !call.Star {
			ce, err := Compile(call.Arg, tbl)
			if err != nil {
				return 0, err
			}
			spec.arg = ce
		}
		idx := len(aggs)
		aggs = append(aggs, spec)
		aggIdx[key] = idx
		return idx, nil
	}

	var build func(e parser.Expr) (*projTree, error)
	build = func(e parser.Expr) (*projTree, error) {
		switch v := e.(type) {
		case parser.AggCall:
			key := exprText(e)
			i, err := addAgg(v, key)
			if err != nil {
				return nil, err
			}
			ct := types.TypeFloat64
			if v.Func == "COUNT" {
				ct = types.TypeInt64
			}
			return &projTree{kind: ptAgg, agg: i, ctype: ct}, nil
		case parser.ColumnRef:
			idx := tbl.Schema.IndexOf(v.Name)
			if idx < 0 {
				return nil, fmt.Errorf("unknown column %s", v.Name)
			}
			gIdx := -1
			for i, g := range groupCols {
				if g == idx {
					gIdx = i
					break
				}
			}
			if gIdx < 0 {
				return nil, fmt.Errorf("column %s must appear in GROUP BY or aggregate", v.Name)
			}
			return &projTree{kind: ptGroupCol, gIdx: gIdx, ctype: tbl.Schema.Columns[idx].Type}, nil
		case parser.IntLit:
			return &projTree{kind: ptConstInt, cI: v.V, ctype: types.TypeInt64}, nil
		case parser.FloatLit:
			return &projTree{kind: ptConstFloat, cF: v.V, ctype: types.TypeFloat64}, nil
		case parser.StringLit:
			return &projTree{kind: ptConstStr, cS: v.V, ctype: types.TypeString}, nil
		case parser.DateLit:
			return &projTree{kind: ptConstDate, cD: v.V, ctype: types.TypeDate}, nil
		case parser.BinaryOp:
			l, err := build(v.Left)
			if err != nil {
				return nil, err
			}
			r, err := build(v.Right)
			if err != nil {
				return nil, err
			}
			return &projTree{kind: ptBinary, op: v.Op, l: l, r: r, ctype: types.TypeFloat64}, nil
		}
		return nil, fmt.Errorf("unsupported aggregate-context expression %T", e)
	}

	var trees []*projTree
	var names []string
	var colTypes []types.ColumnType
	for _, it := range stmt.Items {
		if _, ok := it.Expr.(parser.StarLit); ok {
			return nil, fmt.Errorf("SELECT * with GROUP BY/aggregates not supported")
		}
		t, err := build(it.Expr)
		if err != nil {
			return nil, err
		}
		trees = append(trees, t)
		name := it.Alias
		if name == "" {
			if cr, ok := it.Expr.(parser.ColumnRef); ok {
				name = cr.Name
			} else if call, ok := it.Expr.(parser.AggCall); ok {
				if call.Star {
					name = "count_star"
				} else {
					name = strings.ToLower(call.Func)
				}
			} else {
				name = "?"
			}
		}
		names = append(names, name)
		colTypes = append(colTypes, t.ctype)
	}

	groups, keys := computeAggregates(tbl, pred, groupCols, aggs)

	var rows [][]types.Value
	for _, k := range keys {
		gs := groups[k]
		row := make([]types.Value, len(trees))
		for j, t := range trees {
			row[j] = evalProjTree(t, k, gs, groupCols, tbl, aggs)
		}
		rows = append(rows, row)
	}

	if len(stmt.OrderBy) > 0 {
		if err := sortRows(rows, stmt.OrderBy, names); err != nil {
			return nil, err
		}
	}
	return &Result{Columns: names, Types: colTypes, Rows: rows}, nil
}

func evalProjTree(t *projTree, gkey groupKey, gs []aggState, groupCols []int, tbl *storage.Table, specs []aggSpec) types.Value {
	switch t.kind {
	case ptConstInt:
		return types.Value{Type: types.TypeInt64, Int64: t.cI}
	case ptConstFloat:
		return types.Value{Type: types.TypeFloat64, Float64: t.cF}
	case ptConstStr:
		return types.Value{Type: types.TypeString, String: t.cS}
	case ptConstDate:
		return types.Value{Type: types.TypeDate, Date: t.cD}
	case ptGroupCol:
		return decodeGroupKeyAt(gkey, t.gIdx, groupCols, tbl)
	case ptAgg:
		return aggValue(specs[t.agg], gs[t.agg])
	case ptBinary:
		lv := projFloat(evalProjTree(t.l, gkey, gs, groupCols, tbl, specs))
		rv := projFloat(evalProjTree(t.r, gkey, gs, groupCols, tbl, specs))
		var v float64
		switch t.op {
		case "+":
			v = lv + rv
		case "-":
			v = lv - rv
		case "*":
			v = lv * rv
		case "/":
			if rv == 0 {
				v = 0
			} else {
				v = lv / rv
			}
		}
		return types.Value{Type: types.TypeFloat64, Float64: v}
	}
	return types.Value{IsNull: true}
}

func projFloat(v types.Value) float64 {
	switch v.Type {
	case types.TypeInt64:
		return float64(v.Int64)
	case types.TypeFloat64:
		return v.Float64
	case types.TypeDate:
		return float64(v.Date)
	}
	return 0
}

func aggValue(spec aggSpec, s aggState) types.Value {
	switch spec.kind {
	case aggCount:
		return types.Value{Type: types.TypeInt64, Int64: s.cnt}
	case aggSum:
		return types.Value{Type: types.TypeFloat64, Float64: s.sum}
	case aggAvg:
		if s.cnt == 0 {
			return types.Value{Type: types.TypeFloat64, Float64: 0}
		}
		return types.Value{Type: types.TypeFloat64, Float64: s.sum / float64(s.cnt)}
	case aggMin:
		return types.Value{Type: types.TypeFloat64, Float64: s.mn}
	case aggMax:
		return types.Value{Type: types.TypeFloat64, Float64: s.mx}
	}
	return types.Value{IsNull: true}
}

// groupKey: 16 bytes packs up to 4 dict-encoded/date columns or 2 int/float.
// For our SELECT-list workload (Q1: 2 single-char dict columns) this is plenty.
type groupKey [16]byte

func makeGroupKey(tbl *storage.Table, groupCols []int, row int) groupKey {
	var k groupKey
	off := 0
	for _, gc := range groupCols {
		col := tbl.Columns[gc]
		switch col.Type {
		case types.TypeString, types.TypeDate:
			c := uint32(col.D32[row])
			k[off] = byte(c)
			k[off+1] = byte(c >> 8)
			k[off+2] = byte(c >> 16)
			k[off+3] = byte(c >> 24)
			off += 4
		case types.TypeInt64:
			c := uint64(col.I64[row])
			for i := 0; i < 8; i++ {
				k[off+i] = byte(c >> (i * 8))
			}
			off += 8
		case types.TypeFloat64:
			c := math.Float64bits(col.F64[row])
			for i := 0; i < 8; i++ {
				k[off+i] = byte(c >> (i * 8))
			}
			off += 8
		}
		if off > 16 {
			break
		}
	}
	return k
}

func decodeGroupKeyAt(k groupKey, gIdx int, groupCols []int, tbl *storage.Table) types.Value {
	off := 0
	for i := 0; i < gIdx; i++ {
		col := tbl.Columns[groupCols[i]]
		switch col.Type {
		case types.TypeString, types.TypeDate:
			off += 4
		default:
			off += 8
		}
	}
	col := tbl.Columns[groupCols[gIdx]]
	switch col.Type {
	case types.TypeString:
		c := uint32(k[off]) | uint32(k[off+1])<<8 | uint32(k[off+2])<<16 | uint32(k[off+3])<<24
		return types.Value{Type: types.TypeString, String: col.Dict.Decode(c)}
	case types.TypeDate:
		c := int32(uint32(k[off]) | uint32(k[off+1])<<8 | uint32(k[off+2])<<16 | uint32(k[off+3])<<24)
		return types.Value{Type: types.TypeDate, Date: c}
	case types.TypeInt64:
		var c uint64
		for i := 0; i < 8; i++ {
			c |= uint64(k[off+i]) << (i * 8)
		}
		return types.Value{Type: types.TypeInt64, Int64: int64(c)}
	case types.TypeFloat64:
		var c uint64
		for i := 0; i < 8; i++ {
			c |= uint64(k[off+i]) << (i * 8)
		}
		return types.Value{Type: types.TypeFloat64, Float64: math.Float64frombits(c)}
	}
	return types.Value{IsNull: true}
}

func computeAggregates(
	tbl *storage.Table,
	pred *CompiledExpr,
	groupCols []int,
	aggs []aggSpec,
) (map[groupKey][]aggState, []groupKey) {
	n := tbl.NumRows()

	// No GROUP BY: single bucket.
	if len(groupCols) == 0 {
		var states []aggState
		if n >= ParallelThreshold {
			states = parallelAgg(tbl, pred, aggs)
		} else {
			states = make([]aggState, len(aggs))
			ForEachQualifyingRow(tbl, pred, 0, -1, func(r int) {
				updateAggs(states, aggs, tbl, r)
			})
		}
		key := groupKey{}
		return map[groupKey][]aggState{key: states}, []groupKey{key}
	}

	// Grouped path.
	if n >= ParallelThreshold {
		groups := parallelGroupAgg(tbl, pred, groupCols, aggs)
		keys := make([]groupKey, 0, len(groups))
		for k := range groups {
			keys = append(keys, k)
		}
		return groups, keys
	}

	groups := map[groupKey][]aggState{}
	var keys []groupKey
	ForEachQualifyingRow(tbl, pred, 0, -1, func(r int) {
		k := makeGroupKey(tbl, groupCols, r)
		s, ok := groups[k]
		if !ok {
			s = make([]aggState, len(aggs))
			groups[k] = s
			keys = append(keys, k)
		}
		updateAggs(s, aggs, tbl, r)
	})
	return groups, keys
}

func updateAggs(states []aggState, specs []aggSpec, tbl *storage.Table, row int) {
	for i, sp := range specs {
		if sp.star {
			states[i].cnt++
			continue
		}
		switch sp.kind {
		case aggCount:
			states[i].cnt++
		case aggSum, aggAvg:
			states[i].sum += sp.arg.EvalFloat(tbl, row)
			states[i].cnt++
		case aggMin:
			v := sp.arg.EvalFloat(tbl, row)
			if !states[i].have || v < states[i].mn {
				states[i].mn = v
				states[i].have = true
			}
		case aggMax:
			v := sp.arg.EvalFloat(tbl, row)
			if !states[i].have || v > states[i].mx {
				states[i].mx = v
				states[i].have = true
			}
		}
	}
}

func parallelAgg(tbl *storage.Table, pred *CompiledExpr, specs []aggSpec) []aggState {
	workers := runtime.NumCPU()
	n := tbl.NumRows()
	if workers > n || workers < 1 {
		workers = 1
	}
	per := (n + workers - 1) / workers

	partials := make([][]aggState, workers)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		start := w * per
		end := start + per
		if end > n {
			end = n
		}
		partials[w] = make([]aggState, len(specs))
		if start >= end {
			continue
		}
		wg.Add(1)
		go func(idx, s, e int) {
			defer wg.Done()
			local := partials[idx]
			ForEachQualifyingRow(tbl, pred, s, e, func(r int) {
				updateAggs(local, specs, tbl, r)
			})
			partials[idx] = local
		}(w, start, end)
	}
	wg.Wait()

	merged := make([]aggState, len(specs))
	for _, p := range partials {
		mergeAggs(merged, p, specs)
	}
	return merged
}

func parallelGroupAgg(tbl *storage.Table, pred *CompiledExpr, groupCols []int, specs []aggSpec) map[groupKey][]aggState {
	workers := runtime.NumCPU()
	n := tbl.NumRows()
	if workers > n || workers < 1 {
		workers = 1
	}
	per := (n + workers - 1) / workers

	partials := make([]map[groupKey][]aggState, workers)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		start := w * per
		end := start + per
		if end > n {
			end = n
		}
		partials[w] = map[groupKey][]aggState{}
		if start >= end {
			continue
		}
		wg.Add(1)
		go func(idx, s, e int) {
			defer wg.Done()
			local := map[groupKey][]aggState{}
			ForEachQualifyingRow(tbl, pred, s, e, func(r int) {
				k := makeGroupKey(tbl, groupCols, r)
				st, ok := local[k]
				if !ok {
					st = make([]aggState, len(specs))
					local[k] = st
				}
				updateAggs(st, specs, tbl, r)
			})
			partials[idx] = local
		}(w, start, end)
	}
	wg.Wait()

	merged := map[groupKey][]aggState{}
	for _, m := range partials {
		for k, v := range m {
			cur, ok := merged[k]
			if !ok {
				cur = make([]aggState, len(specs))
				merged[k] = cur
			}
			mergeAggs(cur, v, specs)
		}
	}
	return merged
}

func mergeAggs(dst, src []aggState, specs []aggSpec) {
	for i, sp := range specs {
		switch sp.kind {
		case aggCount:
			dst[i].cnt += src[i].cnt
		case aggSum, aggAvg:
			dst[i].sum += src[i].sum
			dst[i].cnt += src[i].cnt
		case aggMin:
			if src[i].have && (!dst[i].have || src[i].mn < dst[i].mn) {
				dst[i].mn = src[i].mn
				dst[i].have = true
			}
		case aggMax:
			if src[i].have && (!dst[i].have || src[i].mx > dst[i].mx) {
				dst[i].mx = src[i].mx
				dst[i].have = true
			}
		}
	}
}

// exprText is a lightweight stringification used to dedup syntactically
// identical aggregate expressions across the SELECT list (e.g. "AVG(l_quantity)"
// referenced twice would otherwise be computed twice).
func exprText(e parser.Expr) string {
	var b strings.Builder
	writeExpr(&b, e)
	return b.String()
}

func writeExpr(b *strings.Builder, e parser.Expr) {
	switch v := e.(type) {
	case parser.ColumnRef:
		b.WriteString(v.Name)
	case parser.IntLit:
		fmt.Fprintf(b, "%d", v.V)
	case parser.FloatLit:
		fmt.Fprintf(b, "%g", v.V)
	case parser.StringLit:
		b.WriteByte('\'')
		b.WriteString(v.V)
		b.WriteByte('\'')
	case parser.DateLit:
		fmt.Fprintf(b, "DATE(%d)", v.V)
	case parser.BinaryOp:
		b.WriteByte('(')
		writeExpr(b, v.Left)
		b.WriteByte(' ')
		b.WriteString(v.Op)
		b.WriteByte(' ')
		writeExpr(b, v.Right)
		b.WriteByte(')')
	case parser.BetweenOp:
		writeExpr(b, v.Expr)
		b.WriteString(" BETWEEN ")
		writeExpr(b, v.Low)
		b.WriteString(" AND ")
		writeExpr(b, v.High)
	case parser.AggCall:
		b.WriteString(v.Func)
		b.WriteByte('(')
		if v.Star {
			b.WriteByte('*')
		} else {
			writeExpr(b, v.Arg)
		}
		b.WriteByte(')')
	}
}

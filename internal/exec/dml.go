package exec

import (
	"fmt"

	"gohana/internal/parser"
	"gohana/internal/storage"
	"gohana/internal/types"
)

// ExecuteInsert appends rows to the table. Returns the number of rows inserted.
func ExecuteInsert(stmt *parser.InsertStmt, tbl *storage.Table) (int, error) {
	tbl.Lock()
	defer tbl.Unlock()

	// Resolve column ordering: if stmt.Columns is empty, use schema order.
	colOrder := make([]int, len(tbl.Schema.Columns))
	if len(stmt.Columns) == 0 {
		for i := range colOrder {
			colOrder[i] = i
		}
	} else {
		if len(stmt.Columns) != len(tbl.Schema.Columns) {
			return 0, fmt.Errorf("INSERT column list arity %d != %d", len(stmt.Columns), len(tbl.Schema.Columns))
		}
		// colOrder[i] = the schema index of stmt.Columns[i]
		colOrder = colOrder[:0]
		for _, name := range stmt.Columns {
			idx := tbl.Schema.IndexOf(name)
			if idx < 0 {
				return 0, fmt.Errorf("INSERT: unknown column %s", name)
			}
			colOrder = append(colOrder, idx)
		}
	}

	for _, row := range stmt.Rows {
		if len(row) != len(colOrder) {
			return 0, fmt.Errorf("INSERT row arity mismatch")
		}
		// Build the values in schema order.
		vals := make([]types.Value, len(tbl.Schema.Columns))
		for j, exprNode := range row {
			v, err := evalLiteral(exprNode)
			if err != nil {
				return 0, err
			}
			vals[colOrder[j]] = v
		}
		if err := tbl.AppendRow(vals); err != nil {
			return 0, err
		}
	}
	tbl.FinalizeZoneMaps()
	return len(stmt.Rows), nil
}

// evalLiteral evaluates a parser.Expr to a Value, only accepting literal forms.
// (INSERT VALUES doesn't permit arbitrary expressions in this implementation.)
func evalLiteral(e parser.Expr) (types.Value, error) {
	switch v := e.(type) {
	case parser.IntLit:
		return types.Value{Type: types.TypeInt64, Int64: v.V}, nil
	case parser.FloatLit:
		return types.Value{Type: types.TypeFloat64, Float64: v.V}, nil
	case parser.StringLit:
		return types.Value{Type: types.TypeString, String: v.V}, nil
	case parser.DateLit:
		return types.Value{Type: types.TypeDate, Date: v.V}, nil
	case parser.BinaryOp:
		// Allow only unary-minus folded into a literal (already handled in parser),
		// or const arithmetic — for the demo we don't need it.
		return types.Value{}, fmt.Errorf("INSERT only accepts literal values")
	}
	return types.Value{}, fmt.Errorf("INSERT only accepts literal values")
}

// ExecuteDelete marks all rows matching the predicate as deleted.
// Returns the number of rows newly marked.
func ExecuteDelete(stmt *parser.DeleteStmt, tbl *storage.Table) (int, error) {
	tbl.Lock()
	defer tbl.Unlock()

	pred, err := compilePredicate(stmt.Where, tbl)
	if err != nil {
		return 0, err
	}

	count := 0
	ForEachQualifyingRow(tbl, pred, 0, -1, func(r int) {
		if !tbl.IsDeleted(r) {
			tbl.MarkDeleted(r)
			count++
		}
	})
	// Tombstones don't shift column min/max, but UPDATE-as-delete-then-append
	// flows go through this same lock window. Finalize unconditionally so
	// readers entering RLock next never see a dirty state.
	if count > 0 {
		tbl.FinalizeZoneMaps()
	}
	return count, nil
}

// ExecuteUpdate implements UPDATE as "delete-and-reinsert". This matches how
// most columnar engines handle updates: instead of mutating in place (which
// would invalidate zone maps and complicate concurrent reads), we append the
// new version of the row and tombstone the old one.
func ExecuteUpdate(stmt *parser.UpdateStmt, tbl *storage.Table) (int, error) {
	tbl.Lock()
	defer tbl.Unlock()

	pred, err := compilePredicate(stmt.Where, tbl)
	if err != nil {
		return 0, err
	}

	// Pre-compile assignments. We support literal RHS only — keeps the demo
	// simple and matches what's exercised by tests.
	updates := make([]struct {
		idx int
		val types.Value
	}, len(stmt.Assignments))
	for i, a := range stmt.Assignments {
		idx := tbl.Schema.IndexOf(a.Column)
		if idx < 0 {
			return 0, fmt.Errorf("UPDATE: unknown column %s", a.Column)
		}
		v, err := evalLiteral(a.Value)
		if err != nil {
			return 0, err
		}
		updates[i].idx = idx
		updates[i].val = v
	}

	// Snapshot the matching rows first; we'll mutate after the scan to avoid
	// inserting new rows that the scan then re-matches.
	var targets []int
	ForEachQualifyingRow(tbl, pred, 0, -1, func(r int) {
		if !tbl.IsDeleted(r) {
			targets = append(targets, r)
		}
	})
	for _, r := range targets {
		// Build the new row from the old + assignments.
		newRow := make([]types.Value, len(tbl.Schema.Columns))
		for i, col := range tbl.Columns {
			newRow[i] = col.ValueAt(r)
			_ = col
		}
		for _, u := range updates {
			newRow[u.idx] = u.val
		}
		tbl.MarkDeleted(r)
		if err := tbl.AppendRow(newRow); err != nil {
			return 0, err
		}
	}
	if len(targets) > 0 {
		tbl.FinalizeZoneMaps()
	}
	return len(targets), nil
}

// ExecuteCreateTable creates a new table in the catalog.
func ExecuteCreateTable(stmt *parser.CreateTableStmt, capRows int) (*storage.Table, error) {
	schema := types.Schema{Columns: stmt.Columns}
	return storage.NewTable(stmt.Name, schema, capRows), nil
}

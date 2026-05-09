package storage

import (
	"fmt"
	"sync"

	"gohana/internal/types"
)

// Table is the in-memory columnar table. Columns are stored as parallel
// typed slices; tombstones mark logically-deleted rows; zone maps allow
// the scan operator to skip whole chunks.
type Table struct {
	Name      string
	Schema    types.Schema
	Columns   []*Column
	zone      []*ZoneMap // one per column; may be nil for STRING columns
	tomb      []bool     // tombstones[row] == true means deleted
	zoneDirty bool
	mu        sync.RWMutex
}

func NewTable(name string, schema types.Schema, capRows int) *Table {
	t := &Table{
		Name:   name,
		Schema: schema,
	}
	for _, c := range schema.Columns {
		t.Columns = append(t.Columns, newColumn(c.Name, c.Type, capRows))
		t.zone = append(t.zone, newZoneMap(c.Type))
	}
	return t
}

func (t *Table) RLock()   { t.mu.RLock() }
func (t *Table) RUnlock() { t.mu.RUnlock() }
func (t *Table) Lock()    { t.mu.Lock() }
func (t *Table) Unlock()  { t.mu.Unlock() }

func (t *Table) NumRows() int {
	if len(t.Columns) == 0 {
		return 0
	}
	return t.Columns[0].Len()
}

func (t *Table) Tombstones() []bool { return t.tomb }

// AppendRow appends a row of values. Caller must hold the write lock.
// Does NOT update zone maps — call FinalizeZoneMaps after the batch of
// writes completes (still under the write lock).
func (t *Table) AppendRow(vals []types.Value) error {
	if len(vals) != len(t.Columns) {
		return fmt.Errorf("row arity %d != %d", len(vals), len(t.Columns))
	}
	for i, c := range t.Columns {
		if err := c.appendValue(vals[i]); err != nil {
			return fmt.Errorf("col %s: %w", c.Name, err)
		}
	}
	t.tomb = append(t.tomb, false)
	t.zoneDirty = true
	return nil
}

// FinalizeZoneMaps rebuilds zone maps for all columns. Call after bulk
// loads or any DML that mutated the table. The caller MUST hold the write
// lock; readers must never invoke this themselves (they only RLock).
func (t *Table) FinalizeZoneMaps() {
	for i, c := range t.Columns {
		t.zone[i].recomputeFor(c)
	}
	t.zoneDirty = false
}

// ZoneMap returns the zone map for a column. Read-only; callers hold RLock.
// Zone maps must already be clean — DML paths finalize them under the write
// lock before releasing it, so readers never see a dirty state.
func (t *Table) ZoneMap(colIdx int) *ZoneMap {
	return t.zone[colIdx]
}

// MarkDeleted sets the tombstone for a row. Caller must hold the write lock.
func (t *Table) MarkDeleted(row int) {
	if row >= 0 && row < len(t.tomb) {
		t.tomb[row] = true
	}
}

func (t *Table) IsDeleted(row int) bool {
	if row < 0 || row >= len(t.tomb) {
		return true
	}
	return t.tomb[row]
}

// SetTombstonesAfterBulkLoad replaces the tombstone bitmap. Bulk-load paths
// that bypass AppendRow (e.g. the TPC-H loader writing directly into Column
// slices) call this once with a fresh, all-false bitmap.
func (t *Table) SetTombstonesAfterBulkLoad(tomb []bool) {
	t.tomb = tomb
	t.zoneDirty = true
}

// LiveRowCount returns the number of non-deleted rows. Linear scan; only
// used for diagnostics, not the hot path.
func (t *Table) LiveRowCount() int {
	live := 0
	for _, d := range t.tomb {
		if !d {
			live++
		}
	}
	return live
}

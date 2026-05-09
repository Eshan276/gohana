# Architecture

This document explains how gohana works internally, in enough detail that you can read the code with a map. It is not a tutorial on columnar databases generally — for that, the canonical reference is [*The Design and Implementation of Modern Column-Oriented Database Systems* (Abadi et al., 2013)](https://web.stanford.edu/class/cs245/readings/abadi-column-stores.pdf).

The lifecycle of a query is:

```
SQL string
  └─► parser (lexer + recursive-descent) ─► AST
        └─► executor (compile expressions against schema, run vectorized scan)
              └─► Result (columns + rows)
                    └─► formatter (REPL) or wire (TCP)
```

Everything below expands one stage of that pipeline.

---

## 1. Storage

### Columns as typed slices

A `Table` is a list of `Column`s plus a `[]bool` tombstone bitmap. Each `Column` is one of:

```go
type Column struct {
    Name string
    Type types.ColumnType
    I64  []int64    // populated when Type == TypeInt64
    F64  []float64  // populated when Type == TypeFloat64
    D32  []int32    // populated when Type == TypeDate or TypeString
    Dict *Dict      // non-nil iff Type == TypeString
}
```

We use parallel typed slices instead of an `interface{}`-shaped column. The win is that the hot path (scan, filter, aggregate) pulls the right typed slice once, then loops over plain Go values — no interface dispatch, no boxing.

### Dictionary encoding for strings

Every string column has a `Dict` that maps strings ↔ `uint32` codes. The column stores codes in `D32`. For low-cardinality columns like `l_returnflag` (3 values) and `l_linestatus` (2 values), this collapses each string into a 4-byte int and turns equality into integer comparison — about an order of magnitude faster than per-row string compares.

Dictionaries are **append-only** during inserts and **immutable in steady state**. They aren't garbage-collected; we trade some memory growth on long-running workloads for cache stability. Future versions may add a "compact dictionary" path triggered by `VACUUM`-like ops.

### Dates as int32

Dates are stored as **days since 1970-01-01** in `int32`. This is the same trick Postgres uses internally. Range comparisons on dates become `int32` compares; zone-map min/max becomes free.

The conversion routines are in [`internal/types/types.go`](../internal/types/types.go) (`ParseDate`, `FormatDate`) and in [`bench/tpch/gen.go`](../bench/tpch/gen.go) (`civilFromDays`, the Howard Hinnant algorithm we use to render dates without `time.Time` allocations on the hot path).

### Zone maps

A `ZoneMap` holds per-chunk min/max for one column. The chunk size is **65 536 rows** — large enough that the per-chunk overhead is negligible, small enough that selective filters skip useful amounts of work.

For each query, the scan operator walks chunks in order. For each chunk, it asks the predicate "could any row in this chunk possibly satisfy you?" by consulting the zone map for each compared column. If the answer is no, the chunk is skipped entirely. This is the columnar trick that makes Q6 dramatically faster than a row store: TPC-H ship dates are uniformly distributed over 1992–1998, so a `BETWEEN '1994-01-01' AND '1995-01-01'` filter can skip ~6/7 of all chunks before reading a single row.

Zone maps are computed at bulk-load time and after any append. They are read-only once finalized; readers don't need a lock.

### Tombstones

Deletes don't remove rows from columns — they just flip a bit in `tomb []bool`. The scan operator skips tombstoned rows. UPDATE is implemented as "tombstone old row + append new row," which preserves columnar locality and keeps zone maps coherent (we only need to update the *last* chunk's zone map after an append).

This trade-off is standard for columnar stores. The cost is that long-running workloads accumulate dead rows; a future `VACUUM`/`COMPACT` operation will rewrite columns to drop them.

---

## 2. Parser

A hand-rolled lexer ([`internal/parser/lexer.go`](../internal/parser/lexer.go)) and a recursive-descent parser ([`internal/parser/parser.go`](../internal/parser/parser.go)) produce an AST defined in [`internal/parser/ast.go`](../internal/parser/ast.go).

We hand-rolled it because:

- Existing Go SQL parsers (`vitess/sqlparser`, `pingcap/parser`) are MySQL-shaped and emit confusing errors for anything outside the MySQL grammar.
- The parser is ~600 lines for the SQL surface we support. The cost of writing it is less than the cost of fighting a generic parser to reject features we don't implement.
- Hand-rolled parsers are easy to extend. Adding `HAVING` or `LIMIT` is a 10-line patch.

The expression parser uses precedence climbing. Operator precedence, low to high:

```
OR
AND
=  !=  <  <=  >  >=  BETWEEN
+  -
*  /
primary  (literal, column ref, parenthesized expr, function call, DATE 'literal')
```

Anything outside this surface returns `parse error: <feature> not supported`. We do this on purpose — it's better to fail clearly than to half-implement.

---

## 3. Executor

### Compiled expressions

After parsing, the executor walks the AST and binds it to the table's schema, producing a `CompiledExpr` (in [`internal/exec/expr.go`](../internal/exec/expr.go)). The compilation step:

- Resolves column references to integer indices.
- Pre-encodes string literals against the dictionary. If a query says `WHERE l_returnflag = 'X'` and the dictionary doesn't contain `'X'`, the comparison is unsatisfiable and we short-circuit.
- Tracks result types so arithmetic-in-projection works.

### Scan with zone-map skipping

[`internal/exec/scan.go`](../internal/exec/scan.go) walks chunks. For each chunk, `chunkOverlap` asks the predicate whether any row could match using only zone-map metadata. If not, skip. If yes, iterate the rows in the chunk, evaluating the predicate per row. The predicate evaluator has a hot-path for the common shape `column op literal`, with a fallback for arbitrary arithmetic.

### Aggregation

Two paths in [`internal/exec/select.go`](../internal/exec/select.go):

- **No `GROUP BY`** — single bucket, parallel reduce.
- **With `GROUP BY`** — hash-aggregation. Group keys are packed into a fixed-size `[16]byte` array so they're hashable as Go map keys without allocation. For TPC-H Q1 (group key is two single-character dictionary codes), this packs into 8 bytes and the map has at most 6 entries — fits in L1.

Each aggregate has a small running state (`sum`, `cnt`, `min`, `max`, `have`). Five aggregates are supported: `SUM`, `AVG` (computed as `sum / cnt` at the end), `COUNT`, `MIN`, `MAX`.

### Parallel reduce

When the table has more than `ParallelThreshold` rows (200 K by default), the scan splits the row range across `runtime.NumCPU()` goroutines. Each worker computes a local hash-aggregation table; at the end, partial tables are merged. The merge is per-group-key and per-aggregate, with rules that match how the aggregate accumulates (sum and count add; min and max take the smaller / larger).

The threshold exists because parallelism has overhead — channel handoffs, goroutine scheduling, partial-table allocation. Below ~200 K rows, the overhead wins and single-threaded is faster. Above, the per-core scan win dominates.

Single-threaded mode is always available by setting `exec.ParallelThreshold = 1<<30`. The benchmark harness uses this to produce the per-engine single-threaded numbers honestly.

---

## 4. Session and wire

[`internal/session/session.go`](../internal/session/session.go) is the single entry point: it takes a SQL string and returns a formatted result string (or a `*Result` for the benchmark harness, which wants structured rows for checksumming).

The REPL ([`internal/repl/repl.go`](../internal/repl/repl.go)) is a thin loop that accumulates lines until a semicolon and calls `Session.Execute`.

The TCP server ([`internal/wire/server.go`](../internal/wire/server.go)) speaks **length-prefixed framing**: a 4-byte big-endian length followed by exactly that many bytes of UTF-8. Same framing in both directions. Each connection gets its own `Session`. Concurrent connections are independent; the per-table `RWMutex` handles read/write coordination.

We deliberately do *not* speak the Postgres wire protocol today. That's a roadmap item; see [ROADMAP.md](../ROADMAP.md).

---

## 5. Performance considerations baked into the design

A few decisions that aren't obvious from any single file:

- **Pre-sized column slices** during bulk loads. The TPC-H loader passes `n` to `NewTable` so the column slices are allocated at full capacity up front. Without this, `append` would double-and-copy ~15 times during a 600 K-row load — wasted time and a 2× memory peak.
- **Dictionaries warmed at load time**. The TPC-H loader pre-encodes the small set of strings (returnflags, lineStatus, shipModes, shipInstruct) before the row loop, so the inner loop doesn't allocate dictionary entries.
- **No interface{} on the hot path**. Every executor inner loop is plain Go arithmetic over typed slices. Boxed values appear only in the result formatter.
- **Hash-agg merge is per-key**. Workers don't share state during the scan; merging happens once at the end. This avoids contention without needing atomics.

What's *not* implemented yet, and why each is on the roadmap:

- SIMD-friendly inner loops via assembly or `simd` package — would ~2× the per-core scan rate, but requires platform-specific code.
- Late-materialization for filtered scans — produce a row-id selection vector, materialize the projection only at the end.
- Compressed columns (RLE, bit-packing) — large memory savings on sorted/low-cardinality columns; small CPU overhead.

See [ROADMAP.md](../ROADMAP.md) for the full picture.

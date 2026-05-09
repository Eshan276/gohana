# Roadmap

This roadmap turns the *"what it is not"* list from the README into a plan. Items are ordered roughly by impact and difficulty, not strictly by ETA. Anything you'd like to take on — open an issue first so we can align on scope.

The guiding principle: gohana stays a **focused OLAP engine**. We don't intend to grow into a general-purpose RDBMS. Features land when they help the analytical-workload thesis, not because they would round out a SQL conformance checklist.

---

## v0.2 — SQL surface and ergonomics

Goal: make gohana usable for real exploratory analytics on a single dataset.

- [ ] **`JOIN`s** (inner, left, right). Hash-join over column slices; build side picks the smaller table by row count. Materialize the build side's group columns; probe side scans normally.
- [ ] **Subqueries in `WHERE`** (`x IN (SELECT ...)`, scalar subqueries). Fall out for free once the executor returns a `Result` to a parent operator.
- [ ] **`CASE WHEN`** in `SELECT` lists. Useful for bucketing and conditional aggregates.
- [ ] **`HAVING`**. Filter applied to the post-aggregation row stream.
- [ ] **`LIMIT` / `OFFSET`**. Trivial; useful for `ORDER BY` previews.
- [ ] **More aggregates**: `STDDEV`, `VARIANCE`, `PERCENTILE_CONT`. Approximate variants (`APPROX_COUNT_DISTINCT` via HyperLogLog) belong here too.

---

## v0.3 — Storage and persistence

Goal: stop losing data on restart, and get bigger-than-RAM datasets working.

- [ ] **On-disk persistence**. Memory-map column files; load lazily on first access. Each column gets its own file so cold columns never touch RAM.
- [ ] **Write-ahead log + checkpointing** for `INSERT`/`UPDATE`/`DELETE` durability.
- [ ] **Block-level compression**. Run-length encoding for sorted columns, dictionary + bit-packing for low-cardinality. Postpone Zstandard/LZ4 until the simple cases land.
- [ ] **Larger-than-RAM scans**. With memory-mapped columns, the OS handles paging; the scan operator should already benefit. Add I/O-aware chunk scheduling once measured.

---

## v0.4 — Indexing and selectivity

Goal: don't full-scan when a predicate selects 0.01 % of rows.

- [ ] **Bloom filters** per chunk for equality predicates on dictionary columns. Cheap and complements zone maps.
- [ ] **Sorted-column min/max trees** for time-series style data.
- [ ] **Optional B-tree** secondary index (off by default, opt-in per column).

The plan is *not* "Postgres-style indexes everywhere." Columnar stores generally win by reading less data, not by skipping into it.

---

## v0.5 — Concurrency and isolation

Goal: more than one writer at a time, with sane semantics.

- [ ] **MVCC over the tombstone bitmap**. Each row gets a `(txid_min, txid_max)` pair; readers see a snapshot.
- [ ] **`BEGIN` / `COMMIT` / `ROLLBACK`** in the parser and executor.
- [ ] **Read-committed and snapshot-isolation** modes. Serializable is out of scope unless someone makes a strong case.

---

## v0.6 — Wire protocol and ecosystem

Goal: connect existing tools without writing a custom client.

- [ ] **Postgres wire-protocol shim** so `psql`, `pgcli`, and Postgres drivers in any language can connect. Parse the startup, auth-trust by default, translate Postgres types to gohana's, format results in Postgres binary format.
- [ ] **JDBC / ODBC**. Almost free once the Postgres wire shim is in.
- [ ] **Apache Arrow result format** as an alternative to text. Lets clients consume columnar results without re-row-ifying.

---

## v0.7 — Benchmarks and correctness

Goal: claim the columnar win with rigour.

- [ ] **TPC-H Q1, Q3, Q5, Q6, Q9, Q14, Q19** — the queries that exercise scans, joins, and grouped aggregations. Each query gets a result-set checksum compared against `dbgen`-generated reference.
- [ ] **Real `dbgen` data**. Today the harness uses a synthetic generator. Switch to either an embedded `dbgen` port or `tpchgen-rs` (shell out at SF generation time).
- [ ] **Comparisons** against DuckDB and Citus columnar (in addition to vanilla Postgres). The numbers will be less flattering; that's the point.
- [ ] **Continuous benchmarking** in CI on a fixed reference machine, so regressions show up in the PR.

---

## v1.0 — Stability and API commitments

Goal: enough surface area frozen that we can promise compatibility.

- [ ] Public Go API stabilized (today everything is `internal/`).
- [ ] Wire protocol versioned with a handshake.
- [ ] On-disk format documented and frozen.
- [ ] Migration tool from earlier formats.

---

## Explicit non-goals

These come up frequently and are deliberate **no**s:

- **Full Postgres compatibility**. Every quirk Postgres has is a tax we'd pay forever. We support what makes sense for analytics.
- **OLTP performance**. gohana is optimized for column scans. Single-row updates are correct but slow; that's the right trade.
- **Built-in clustering / sharding**. Out of scope. Run multiple gohana instances behind a federating layer if you need this.
- **Stored procedures**. SQL is for data; control flow belongs in the application.

---

## How to influence the roadmap

- Open an issue describing a use-case and the data shape that drives it.
- Send a PR for a small slice of a roadmap item — even a stub or design doc helps.
- Run gohana on your data and report back. Real workloads beat hypothetical ones for prioritization.

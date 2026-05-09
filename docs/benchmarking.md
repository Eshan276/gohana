# Benchmarking

This document explains how the TPC-H benchmark works, how to reproduce the numbers in [README.md](../README.md), and how to extend the harness for your own scenarios.

## What's measured

Two queries from TPC-H against the `lineitem` table:

- **Q6** — single aggregate (`SUM(l_extendedprice * l_discount)`) with a four-column predicate. The simplest meaningful OLAP query and the one where columnar wins most cleanly.
- **Q1** — group by `(l_returnflag, l_linestatus)`, eight aggregates per group. The denser, more aggregation-heavy workload.

Why these two: they're single-table scans, so the comparison is purely about storage layout and execution model — there's no join planning to muddy the picture. They're also load-bearing in the canonical TPC-H pricing-summary report.

## How the harness runs

Per query, per engine, per thread mode:

1. **Warmup**: 1 untimed run, to populate caches and let the planner settle.
2. **Timed runs**: 10 runs. Wall-clock from query submission to result fully consumed.
3. **Reporting**: median and 95th percentile. Per-run latencies are written to `bench/results.csv`.
4. **Result-set checksum**: SHA-256 of the canonicalized result rows. Floats are rounded to 4 decimals before hashing so cross-engine summation-order differences don't break the checksum.

Two thread modes:

- **single** — exactly one core does the work. For Postgres, `max_parallel_workers_per_gather = 0`. For gohana, `exec.ParallelThreshold` is raised above the row count.
- **parallel** — all cores. For Postgres, `max_parallel_workers_per_gather = NumCPU()`. For gohana, the default scan-partitioning logic kicks in.

## Reproducing the README numbers

### 1. Start a local Postgres

The benchmark needs Postgres. The simplest setup uses a user-owned data directory — no `sudo`:

```bash
PGDATA=/tmp/gohana_pgdata
rm -rf "$PGDATA"
initdb -D "$PGDATA" -U postgres --auth=trust --no-locale -E UTF8

cat >> "$PGDATA/postgresql.conf" <<'CONF'
port = 7777
unix_socket_directories = '/tmp'
shared_buffers = 1GB
work_mem = 256MB
max_parallel_workers = 8
max_parallel_workers_per_gather = 4
CONF

pg_ctl -D "$PGDATA" -l /tmp/gohana_pglog start
psql -h /tmp -p 7777 -U postgres -c "CREATE DATABASE gohana_bench;"
```

### 2. Build and run

```bash
go build -o gohana ./cmd/gohana

PG="postgres://postgres@/gohana_bench?host=/tmp&port=7777"
./gohana -mode=bench -sf=0.1 -pg="$PG"
```

Output goes to stdout (a summary table) and `bench/results.csv` (per-run timings). Run it three times and take the best of three to smooth out OS noise — modern laptops have variable CPU frequency that can swing single runs by ±20%.

### 3. Vary the scale factor

`-sf=0.1` produces ~600 K rows (~100 MB). `-sf=0.5` produces ~3 M rows. `-sf=1.0` is full TPC-H SF=1, ~6 M rows. The columnar advantage grows with scale: gohana scales linearly while Postgres adds I/O and tuple-deformation overhead per row.

## Reproducibility caveats

The numbers will not be identical on your machine. Variation comes from:

- **CPU frequency scaling** — on Linux, run `cpupower frequency-set -g performance` to pin to the boost clock.
- **Background load** — close other apps. Memory pressure especially distorts Postgres's I/O behavior.
- **Page cache** — first run is cold, subsequent are warm. The harness does one warmup explicitly; if you want cold numbers, prepend `echo 3 | sudo tee /proc/sys/vm/drop_caches` between runs.
- **Postgres version** — these numbers are against Postgres 16. Earlier versions are slower; later ones may close the gap on parallel queries.

The headline ratio (~8–10× on these queries) is robust across these variations. The absolute milliseconds will move.

## What the benchmark deliberately doesn't measure

- **Bulk load throughput**. Both engines load the full SF=0.1 dataset in ~1 second; this is not the comparison the README is making.
- **Concurrent query throughput**. gohana doesn't have an admission controller; if you want a multi-client benchmark, run the TCP server and write a load generator.
- **Mixed read/write workloads**. Columnar stores are bad at high-rate point updates; that's a known trade.
- **Memory footprint**. gohana keeps everything in RAM and Postgres uses its page cache plus the OS one. They're not directly comparable. Sizing is in [deployment.md](deployment.md).

## Comparing against other engines

Vanilla row-store Postgres is the meaningful baseline because it's what most people actually run. To make a fairer comparison against another columnar engine, swap the `-pg=` connection string for an engine that speaks Postgres protocol (Citus columnar, DuckDB via `duckdb_postgresql`) or extend [`bench/tpch/driver.go`](../bench/tpch/driver.go) with a new `time<Engine>` function. PRs welcome — see [CONTRIBUTING.md](../CONTRIBUTING.md).

## Extending the harness with new queries

1. Add the SQL string as a new constant in [`bench/tpch/queries.go`](../bench/tpch/queries.go).
2. Add it to the `queries` slice in [`bench/tpch/driver.go`](../bench/tpch/driver.go) (`Driver.Run`).
3. Make sure both engines accept the SQL — gohana's grammar is narrower than Postgres's. If your query uses `JOIN` or subqueries, gohana will fail to parse until those land (see roadmap).

For arbitrary user data (not TPC-H), the easier path is to embed gohana as a library and time queries inside your own code. The `*Session` API in `internal/session` is small and stable in spirit, even though it's marked `internal/` for now.

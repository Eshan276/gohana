<h1 align="center">gohana</h1>

<p align="center">
  An in-memory <b>columnar SQL database</b> in Go, inspired by SAP HANA.<br/>
  ~8–10× faster than vanilla PostgreSQL on TPC-H Q1 / Q6.
</p>

<p align="center">
  <a href="https://github.com/OWNER/gohana/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/OWNER/gohana/ci.yml?branch=main&label=CI"></a>
  <a href="https://goreportcard.com/report/github.com/OWNER/gohana"><img alt="Go Report Card" src="https://goreportcard.com/badge/github.com/OWNER/gohana"></a>
  <a href="https://pkg.go.dev/github.com/OWNER/gohana"><img alt="Go Reference" src="https://pkg.go.dev/badge/github.com/OWNER/gohana.svg"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
  <a href="https://github.com/OWNER/gohana/releases"><img alt="Release" src="https://img.shields.io/github/v/release/OWNER/gohana?include_prereleases&sort=semver"></a>
  <img alt="Go" src="https://img.shields.io/badge/go-1.22%2B-00ADD8">
</p>

---

## What it is

`gohana` is a small, focused **OLAP engine** that demonstrates the core idea behind SAP HANA: store each column as a contiguous typed array, and run analytical queries directly over those arrays. Compared to a row-store like Postgres on the kind of workload HANA was built for — selective scans, group-by aggregations, big sums — the columnar layout produces dramatic speedups by reading less data and using the CPU more effectively.

It's **not a full database**. There are no joins, indexes, or persistence yet. It is a working SQL engine you can run, a TCP service you can connect to, and a benchmark you can reproduce. The [roadmap](ROADMAP.md) covers what's coming.

## Headline numbers

TPC-H scale factor 0.1 (~600 K `lineitem` rows), 8 cores, identical data loaded into both engines. Median of 10 timed runs after warmup.

![Q1 / Q6 latency, gohana vs PostgreSQL](bench/results.svg)

| Query | gohana (parallel) | gohana (single) | Postgres (parallel) | Postgres (single) | Speedup |
|------:|------------------:|----------------:|--------------------:|------------------:|--------:|
|  Q1   |        **23.5 ms** |          57.5 ms |              175.2 ms |             171.5 ms | **~7.5×** |
|  Q6   |         **6.4 ms** |          17.5 ms |               52.6 ms |              54.5 ms | **~8.2×** |

Scaling to SF=0.5 (~3 M rows) the gap widens:

| Query | gohana (parallel) | Postgres (parallel) | Speedup |
|------:|------------------:|--------------------:|--------:|
|  Q1   |       **103.5 ms** |              956.1 ms | **~9.2×** |
|  Q6   |        **27.7 ms** |              299.3 ms | **~10.8×** |

Q6 result on SF=0.1: **`903645.8505000004`** in gohana vs **`903645.8505000002`** in Postgres — identical to 13 significant figures (the trailing-bit difference is float-summation order, not correctness).

Reproduce these numbers with `make bench` — see [docs/benchmarking.md](docs/benchmarking.md) for the full methodology.

---

## Quick start

### As a binary

```bash
go install github.com/OWNER/gohana/cmd/gohana@latest

# Interactive SQL shell
gohana -mode=repl

# TCP server with length-prefixed wire protocol
gohana -mode=serve -addr=:7878

# Run the TPC-H benchmark (gohana only)
gohana -mode=bench -sf=0.1
```

### With Docker

```bash
docker run --rm -p 7878:7878 ghcr.io/OWNER/gohana:latest
```

The image is `~6 MB`, distroless, runs as a non-root user. See [docs/deployment.md](docs/deployment.md) for Kubernetes manifests and sizing guidance.

### From source

```bash
git clone https://github.com/OWNER/gohana
cd gohana
make build       # binaries land in ./bin
make test        # run unit tests
make repl        # try it out
make bench       # full TPC-H benchmark vs local Postgres
```

`make help` lists every target.

---

## A taste of what it does

```sql
gohana> CREATE TABLE sales (
    region   STRING,
    product  STRING,
    sold_at  DATE,
    units    INT,
    revenue  FLOAT
);
gohana> INSERT INTO sales VALUES
    ('EU', 'widget', '2024-01-15', 10, 199.90),
    ('EU', 'gadget', '2024-01-15',  3, 449.85),
    ('US', 'widget', '2024-01-16', 25, 499.75),
    ('US', 'gadget', '2024-01-17',  1, 149.95);
gohana> SELECT region, SUM(units), SUM(revenue)
        FROM sales
        WHERE sold_at >= DATE '2024-01-01'
        GROUP BY region
        ORDER BY region;

region | sum  | sum_1
-------+------+-------
EU     | 13   | 649.75
US     | 26   | 649.7
(2 rows)
```

The full SQL surface is documented in [docs/sql-reference.md](docs/sql-reference.md). At a glance:

- `CREATE TABLE`, `INSERT`, `SELECT`, `UPDATE`, `DELETE`
- `WHERE` with comparisons, arithmetic, `AND`/`OR`, `BETWEEN`
- `GROUP BY`, `ORDER BY`
- Aggregates: `SUM`, `AVG`, `COUNT`, `MIN`, `MAX`
- Types: `INT64`, `FLOAT64`, `STRING` (dictionary-encoded), `DATE`

Anything outside this surface returns `parse error: <feature> not supported` — by design.

---

## How it works

The engine is built around four ideas, each pulling its weight on the benchmark:

1. **Column-per-slice storage.** Each column is a `[]int64`, `[]float64`, or `[]int32`. Hot loops are plain Go arithmetic over typed slices — no interface dispatch, no boxing.
2. **Dictionary encoding for strings.** `l_returnflag` and `l_linestatus` (3 and 2 distinct values) become 4-byte int columns; equality becomes integer compare.
3. **Zone maps.** Per-65K-row min/max for numeric and date columns. Q6's `l_shipdate BETWEEN 1994-01-01 AND 1995-01-01` filter skips ~6/7 of all chunks before reading a row.
4. **Parallel hash-aggregation.** Row range partitioned across `runtime.NumCPU()` goroutines; each computes a partial hash-agg table; merge at the end.

The full architecture, parser, and executor design are documented in [docs/architecture.md](docs/architecture.md).

---

## Documentation

| | |
|---|---|
| **[docs/architecture.md](docs/architecture.md)** | How the engine works under the hood. |
| **[docs/sql-reference.md](docs/sql-reference.md)** | Every SQL feature gohana supports, with examples. |
| **[docs/wire-protocol.md](docs/wire-protocol.md)** | The TCP protocol and how to write a client. |
| **[docs/benchmarking.md](docs/benchmarking.md)** | How the TPC-H benchmark works. |
| **[docs/deployment.md](docs/deployment.md)** | Running gohana in Docker, Kubernetes, behind a proxy. |

Operational docs live alongside:

| | |
|---|---|
| [CONTRIBUTING.md](CONTRIBUTING.md) | How to build, test, and submit a PR. |
| [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) | Contributor Covenant. |
| [SECURITY.md](SECURITY.md) | Disclosure policy and threat model. |
| [CHANGELOG.md](CHANGELOG.md) | What changed and when. |
| [ROADMAP.md](ROADMAP.md) | What's coming. |
| [LICENSE](LICENSE) | Apache 2.0. |

---

## Status and scope

`gohana` is **pre-1.0** software. It works, the tests pass, the benchmark is reproducible, but the API and on-disk format (when persistence lands) are subject to change. Pin to a tag if you depend on it.

What it deliberately is not:

- Not a full SQL database — see [ROADMAP.md](ROADMAP.md) for what's coming and what's permanently out of scope.
- Not byte-for-byte TPC-H compliant — the data generator is a synthetic faithful-shape generator, not the official `dbgen`.
- Not a "fair" comparison against every Postgres extension — Citus columnar, cstore_fdw, and DuckDB would close the gap. We compare against vanilla row-store Postgres because that's what most people actually run; see [docs/benchmarking.md](docs/benchmarking.md).
- Not designed for OLTP — high-rate single-row updates are correct but slow, and that's the right trade for this niche.

---

## Contributing

Contributions are welcome. The highest-leverage areas right now are SQL surface expansion (joins, subqueries), storage features (persistence, compression), and benchmarks against more engines. Read [CONTRIBUTING.md](CONTRIBUTING.md) before opening a non-trivial PR.

---

## License

Apache License 2.0 — see [LICENSE](LICENSE) and [NOTICE](NOTICE).

The name "gohana" is not a trademark and is not associated with SAP SE; "HANA" is a trademark of SAP SE, used here only to describe the architectural inspiration.

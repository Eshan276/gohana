# Changelog

All notable changes to gohana are recorded here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project aims to follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html) once it reaches `1.0.0`.

## [Unreleased]

Nothing yet.

## [0.1.0] — 2026-05-09

Initial release. The MVP that demonstrates the columnar-vs-row-store thesis end-to-end.

### Added

- **Columnar storage engine**: one Go slice per column, with `INT64`, `FLOAT64`, `STRING` (dictionary-encoded), and `DATE` (days-since-epoch) types.
- **Zone maps**: per-65 536-row min/max for numeric and date columns, used by the scan operator to skip whole chunks under range filters.
- **Tombstone-bitmap deletes**: `UPDATE` is implemented as tombstone + append, keeping zone maps and column slices clean.
- **Hand-rolled SQL parser**: lexer + recursive-descent parser. `CREATE TABLE`, `INSERT`, `SELECT` (with `WHERE`, `GROUP BY`, `SUM/AVG/COUNT/MIN/MAX`, `ORDER BY`), `UPDATE`, `DELETE`. Out-of-scope features return `not supported` rather than half-working.
- **Vectorized-style executor**: predicate evaluated chunk-at-a-time, qualifying rows fed straight into the aggregator without intermediate row materialization.
- **Parallel scans**: row range partitioned across `runtime.NumCPU()` goroutines; per-partition partial hash-aggregation tables merged at the end.
- **REPL** (`-mode=repl`) and **TCP wire server** (`-mode=serve`) with length-prefixed framing.
- **TPC-H benchmark harness** (`-mode=bench`): synthetic `lineitem` generator, gohana bulk loader, PostgreSQL `COPY` loader (via `pgx`), Q1 and Q6, median + p95 reporting, SHA-256 result-set checksums.
- **Apache 2.0 license**, contributor docs, security policy, code of conduct, roadmap.

### Benchmark headline

Scale factor 0.1 (~600 K `lineitem` rows), 8 CPU cores:

| Query | gohana parallel | PostgreSQL parallel | Speedup |
|------:|----------------:|--------------------:|--------:|
|   Q1  |        23.5 ms  |             175.2 ms |  ~7.5×  |
|   Q6  |         6.4 ms  |              52.6 ms |  ~8.2×  |

At SF=0.5 (~3 M rows) the gap widens to ~9–11×.

[Unreleased]: https://github.com/OWNER/gohana/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/OWNER/gohana/releases/tag/v0.1.0

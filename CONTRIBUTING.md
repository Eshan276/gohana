# Contributing to gohana

Thanks for your interest in gohana. This document explains how to set up a development environment, where the substance of the codebase lives, and how to get a change merged.

If you're here to read code first, the best entry points are [docs/architecture.md](docs/architecture.md) and the build order in the [README](README.md#how-it-works).

---

## Quick start

```bash
# Clone and build
git clone https://github.com/<owner>/gohana
cd gohana
go build ./...

# Run tests
go test ./...

# Smoke-test the REPL
./gohana -mode=repl
```

You need **Go 1.22 or newer** (developed on 1.25). The only runtime dependency is the Go standard library; `github.com/jackc/pgx/v5` is only pulled in by the benchmark harness.

---

## Repository layout

```
cmd/                          binaries
  gohana/                     main CLI: -mode=repl|serve|bench
  wireclient/                 minimal TCP wire client (used in smoke tests)
internal/                     library code (not importable outside this module)
  types/                      ColumnType, Value, Schema
  storage/                    Table, Column, Dict, ZoneMap, tombstone bitmap
  parser/                     lexer + recursive-descent parser, AST
  exec/                       compiled expressions, scan, filter, hash-agg, parallel reduce
  catalog/                    in-memory table registry
  session/                    parse → execute → formatted result
  wire/                       length-prefixed TCP server + client
  repl/                       stdin REPL
bench/
  tpch/                       data generator, gohana/Postgres loaders, Q1/Q6, driver
docs/                         architecture, SQL reference, wire protocol, benchmarking
```

Anything inside `internal/` is intentionally not part of the public API. If you find yourself wanting to expose a type, open an issue first.

---

## Development workflow

### Running tests

```bash
# Full test suite
go test ./...

# Just the executor tests (where most semantic tests live)
go test ./internal/exec -v

# With race detector — slower but catches concurrency bugs
go test -race ./...
```

### Running the benchmark locally

The benchmark needs a running PostgreSQL server for the head-to-head comparison. The simplest setup uses a **local user-owned data directory** — no `sudo` required:

```bash
PGDATA=/tmp/gohana_pgdata
initdb -D "$PGDATA" -U postgres --auth=trust
echo "port = 7777"             >> "$PGDATA/postgresql.conf"
echo "shared_buffers = 1GB"    >> "$PGDATA/postgresql.conf"
echo "work_mem = 256MB"        >> "$PGDATA/postgresql.conf"
pg_ctl -D "$PGDATA" -l /tmp/gohana_pglog start
psql -h /tmp -p 7777 -U postgres -c "CREATE DATABASE gohana_bench;"

PG="postgres://postgres@/gohana_bench?host=/tmp&port=7777"
go run ./cmd/gohana -mode=bench -sf=0.1 -pg="$PG"
```

Output goes to `bench/results.csv`.

### Code style

- `gofmt` — required. The CI check is `gofmt -l . | grep -q .` failing.
- `go vet ./...` — required.
- Comments default to none. Add a `//` comment only when the *why* is non-obvious — a hidden invariant, a workaround for a specific issue, or behaviour that would surprise a reader. Don't restate what the identifier already says.

---

## Areas where contributions are welcome

These are tracked in [ROADMAP.md](ROADMAP.md) but at any given time the highest-leverage areas are:

1. **SQL surface expansion** — `JOIN`s, subqueries, additional aggregates, `CASE` expressions. Each comes with a clear cost/benefit; check the roadmap before starting.
2. **Storage features** — secondary indexes, run-length encoding for sorted columns, on-disk persistence.
3. **Executor performance** — SIMD-friendly inner loops, vectorized dictionary equality, better hash-agg layouts for high-cardinality groups.
4. **Documentation** — particularly worked examples in `docs/sql-reference.md` and benchmarking on different hardware/scale factors.
5. **Compatibility** — a thin Postgres-wire-protocol shim so `psql` and existing clients can connect (today gohana speaks a custom length-prefixed protocol).

If you have an idea that isn't on the roadmap, **please open an issue first** before doing the work — it's the fastest way to know whether the change fits.

---

## Submitting a pull request

1. **Fork** the repository and create a topic branch from `main`.
2. **Write tests** for new behaviour. The existing `internal/exec/select_test.go` is a good template — it spins up a fresh catalog/session and runs SQL end-to-end.
3. **Run the full suite** (`go test ./...`) and `go vet ./...` before pushing.
4. **Open a PR** with a description that explains *why*, not just *what*. Reference any related issues.
5. **Sign off** your commits if your organisation requires DCO (`git commit -s`).

By submitting a contribution, you agree that it is licensed under the [Apache License 2.0](LICENSE) — the same terms as the project.

### What makes a PR easy to review

- A single, coherent change. If you find yourself writing "and also" in the description, consider splitting.
- Tests that fail before the change and pass after.
- Benchmarks for any change in the executor or storage hot path. Use the `bench` mode and report median + p95 of 10 runs.
- No unrelated whitespace or import-ordering churn.

### What slows a PR down

- Large refactors without a prior issue.
- Dependencies added without justification. The engine is intentionally standard-library-only; new deps should appear only in `bench/`, `cmd/`, or behind a clearly named optional package.
- Performance claims without measurement.

---

## Reporting bugs

Please open an issue with:

- The SQL that triggered the problem (or the smallest input that reproduces it).
- The expected behaviour, and what actually happened.
- Output of `go version` and your OS.
- For performance regressions, `bench/results.csv` from before and after, if possible.

---

## Reporting security issues

**Do not file a public issue for security vulnerabilities.** See [SECURITY.md](SECURITY.md) for the disclosure process.

---

## Code of Conduct

This project adheres to the [Contributor Covenant](CODE_OF_CONDUCT.md). By participating, you agree to abide by its terms.

---

## License

By contributing, you agree that your contributions will be licensed under the [Apache License 2.0](LICENSE).

# gohana documentation

Welcome. The docs are organized so that you can dip in based on what you need:

- **[architecture.md](architecture.md)** — how the engine works under the hood. Storage layout, executor, parallelism, dictionary encoding, zone maps. Start here if you want to understand or extend the code.
- **[sql-reference.md](sql-reference.md)** — every SQL feature that gohana supports, with examples. Start here if you just want to use it.
- **[wire-protocol.md](wire-protocol.md)** — the length-prefixed TCP protocol gohana speaks, and how to write a client in any language.
- **[benchmarking.md](benchmarking.md)** — how the TPC-H benchmark works, how to reproduce the numbers, and how to tweak the comparison.
- **[deployment.md](deployment.md)** — running gohana with Docker, in Kubernetes, behind a proxy, with persistence considerations.

If you're new and want a guided tour, the order above is a reasonable reading sequence: architecture → sql-reference → wire-protocol → benchmarking → deployment.

The code itself is reasonably documented in-place. The most-load-bearing files are:

- [`internal/storage/table.go`](../internal/storage/table.go) — column layout, zone maps, tombstones
- [`internal/exec/scan.go`](../internal/exec/scan.go) — zone-map-aware scanning
- [`internal/exec/select.go`](../internal/exec/select.go) — aggregation, GROUP BY, parallel reduce
- [`internal/parser/parser.go`](../internal/parser/parser.go) — recursive-descent SQL parser

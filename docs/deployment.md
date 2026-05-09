# Deployment

gohana is designed to run as either an **embedded analytical engine** (linked into a Go program) or a **standalone TCP service** on a trusted network. This document covers the standalone case — the embedded case is just `import "gohana/internal/session"` once we promote the package out of `internal/`.

## Quick start with Docker

```bash
docker build -t gohana:dev .
docker run --rm -p 7878:7878 gohana:dev
```

That binds gohana's TCP wire on port 7878. To talk to it from the host:

```bash
go run ./cmd/wireclient 127.0.0.1:7878 "SELECT 1+1"
```

The image is built `FROM gcr.io/distroless/static-debian12:nonroot` — about 6 MB, no shell, no package manager, runs as a non-root UID by default.

## Quick start with `docker compose`

The repo ships a [`docker-compose.yml`](../docker-compose.yml) that brings up gohana alongside a Postgres container, primarily so you can run the benchmark in a clean environment:

```bash
# Just gohana
docker compose up gohana

# Run the benchmark against Postgres
docker compose --profile bench run --rm bench
```

The `bench` profile is opt-in (it doesn't start unless you ask for it).

## Running on the host

```bash
go build -o gohana ./cmd/gohana
./gohana -mode=serve -addr=:7878
```

You probably want this under a process supervisor. A minimal systemd unit:

```ini
[Unit]
Description=gohana columnar database
After=network.target

[Service]
Type=simple
User=gohana
ExecStart=/opt/gohana/gohana -mode=serve -addr=:7878
Restart=on-failure
RestartSec=5

# Hardening (only if your distro supports these)
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
PrivateDevices=true

[Install]
WantedBy=multi-user.target
```

## Sizing

gohana keeps **all data in memory**. There is no on-disk persistence today (see [ROADMAP.md](../ROADMAP.md) for the persistence plan).

Approximate memory cost per row at the column level:

| Column type     | Bytes per row              |
|-----------------|---------------------------|
| `INT64`         | 8                          |
| `FLOAT64`       | 8                          |
| `DATE`          | 4                          |
| `STRING` (dict) | 4 (the code) + dictionary |

The dictionary's size depends on the column's cardinality. For TPC-H Q1's `l_returnflag`, the dictionary is 3 entries — negligible. For a high-cardinality string column with a million distinct values averaging 20 bytes, the dictionary is ~20 MB regardless of how many rows reference it.

Plus a 1-byte tombstone per row (`[]bool` in Go, currently one byte per element).

Rule of thumb: for a TPC-H lineitem table at SF=1 (~6 M rows × 16 columns), gohana's resident set is in the **~700 MB** range. Postgres's heap representation of the same rows is ~1.1 GB.

## Network exposure

**Do not expose gohana's TCP port on a public network.** There is no authentication and no TLS. See [SECURITY.md](../SECURITY.md) for the threat model.

If you need remote access, run gohana behind something that authenticates and encrypts:

- A reverse proxy with `mTLS` (e.g. `nginx` with client-certificate auth, or `tailscale serve`).
- A sidecar like `envoy` or `traefik`.
- An SSH tunnel for occasional admin access.

## Kubernetes

A minimal `Deployment` + `Service` looks like:

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: gohana
spec:
  replicas: 1
  selector: { matchLabels: { app: gohana } }
  template:
    metadata: { labels: { app: gohana } }
    spec:
      containers:
        - name: gohana
          image: gohana:0.1.0
          args: ["-mode=serve", "-addr=:7878"]
          ports: [{ containerPort: 7878 }]
          resources:
            requests: { memory: "1Gi", cpu: "500m" }
            limits:   { memory: "4Gi", cpu: "4" }
          securityContext:
            runAsNonRoot: true
            readOnlyRootFilesystem: true
            allowPrivilegeEscalation: false
            capabilities: { drop: ["ALL"] }
---
apiVersion: v1
kind: Service
metadata:
  name: gohana
spec:
  selector: { app: gohana }
  ports: [{ port: 7878, targetPort: 7878 }]
```

Notes:

- `replicas: 1` — gohana has no built-in clustering. Each replica has its own data; running multiple replicas behind a load balancer would give different answers from each one. Treat replicas as separate databases until [v0.6+ clustering work](../ROADMAP.md) lands (or runs as a single-tenant cache).
- `readOnlyRootFilesystem: true` is fine — gohana doesn't write anywhere on disk in `-mode=serve`. (`-mode=bench` writes `bench/results.csv`, but you won't run that in production.)
- Memory `limits` should be sized to your dataset plus headroom for query working memory (mostly the hash-aggregation tables — usually small).

## Embedded use

When ready to embed gohana in another Go program, the entry point is a `Session`:

```go
import (
    "gohana/internal/catalog"
    "gohana/internal/session"
)

cat := catalog.New()
sess := session.New(cat)

if _, err := sess.Execute("CREATE TABLE t (id INT, x FLOAT)"); err != nil {
    return err
}
res, err := sess.Execute("SELECT SUM(x) FROM t")
fmt.Println(res)
```

Today the `session` package is `internal/`. We will promote a stable subset to a public package as part of [v1.0 stability work](../ROADMAP.md). If you want to embed sooner, vendor the repo and accept that interfaces may change.

## Logging and observability

gohana writes startup messages to stdout and nothing else. It has **no metrics endpoint**, no tracing, no audit log. These are deliberate gaps — adding them properly is a meaningful design exercise (which logging library? structured? what cardinality?) and we'd rather defer until the use cases are clearer.

If you need basic visibility, scrape from outside the process: a sidecar that timestamps queries on the wire, or a TCP-level metrics collector. PRs to add a Prometheus `/metrics` endpoint are welcome — see [CONTRIBUTING.md](../CONTRIBUTING.md).

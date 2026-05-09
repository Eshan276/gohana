# Security Policy

## Supported Versions

gohana is pre-1.0 software. Only the latest commit on `main` receives security fixes.

## Reporting a Vulnerability

If you believe you have found a security issue in gohana, **please do not file a public GitHub issue**. Instead:

1. Open a private security advisory via GitHub's **Security → Report a vulnerability** form on the repository, or
2. Email the maintainers directly (address listed in the repository description).

Please include:

- A description of the issue and its impact.
- Steps to reproduce, ideally with a minimal SQL or input that triggers it.
- The commit hash you tested against.
- Any suggested mitigation, if you have one.

You should receive an acknowledgement within **5 business days**. We aim to publish a fix or a public advisory within **30 days** of the report, depending on severity and complexity.

## Scope

In scope:

- Memory-safety bugs reachable from SQL input or the wire protocol.
- Crashes or panics on untrusted input.
- Authentication / authorization bypass — though note gohana currently has **no authentication** and is not intended for use on untrusted networks. Running the TCP server on a public interface is explicitly out-of-scope as a vulnerability; see below.
- Resource-exhaustion bugs that cannot be mitigated by an operator-imposed connection or query limit.

Out of scope:

- Exposing gohana on a public network without an authentication proxy. The TCP server is documented as unauthenticated; deploying it without protection is a deployment misconfiguration, not a software vulnerability.
- DoS by sending arbitrarily large queries or result sets. The protocol caps frames at 16 MiB; beyond that, applying further limits is the operator's responsibility.
- Issues in third-party dependencies (report those upstream).

## Threat Model

gohana is designed to run as an **embedded analytical engine** or as a **TCP service on a trusted network** (e.g. inside a Kubernetes cluster, alongside an authenticating proxy). It is not designed to:

- Accept connections from untrusted clients on the open internet.
- Enforce per-user permissions.
- Provide encryption in transit (use TLS at the proxy layer or via a sidecar).
- Provide encryption at rest (data is in memory only; see [ROADMAP.md](ROADMAP.md) for persistence plans).

These are deliberate scope choices, not oversights. They are appropriate for the OLAP-engine niche gohana targets.

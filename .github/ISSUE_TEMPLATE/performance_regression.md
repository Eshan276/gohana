---
name: Performance regression
about: A query got slower after a change you can identify
title: "perf: <query> regressed by <factor>"
labels: performance
---

### What got slower

<!-- Which query, on what data, how much slower. -->

### Before

```
<!-- bench/results.csv excerpt from before, or screenshot, or median ms -->
```

### After

```
<!-- bench/results.csv excerpt from after -->
```

### Reproduction

```bash
# Commands that produce the numbers above.
```

### Environment

- gohana commit (good):  ...
- gohana commit (bad):   ...
- Go version:            `go version`
- CPU / cores:           `lscpu | head -10`
- Postgres version (if relevant):

### Suspected cause

<!-- Optional: which commit or PR you suspect, or which code path you think
     changed behavior. Skip if you don't have a hypothesis. -->

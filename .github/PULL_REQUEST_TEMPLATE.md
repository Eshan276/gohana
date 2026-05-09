### What

<!-- One paragraph: what does this PR change? -->

### Why

<!-- Why is this change needed? Link to an issue if there is one. -->

### How

<!-- The shape of the change. What's the load-bearing part? What did you
     consider and reject? -->

### Tests

- [ ] Added or updated tests that fail without this change.
- [ ] Ran `go test ./...` locally.
- [ ] Ran `go test -race ./...` locally.

### For executor / storage changes

- [ ] Ran `make bench` and reported median + p95 in the PR description.
- [ ] No regression on Q1 or Q6.

### Checklist

- [ ] `gofmt -l .` is empty.
- [ ] `go vet ./...` passes.
- [ ] No new dependencies added without justification.
- [ ] [CHANGELOG.md](../CHANGELOG.md) updated under `[Unreleased]` if user-visible.

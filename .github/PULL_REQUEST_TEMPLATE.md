## What and why

<!-- What this changes, and the issue it closes (Closes #123). -->

## How it was tested

<!-- Tests added, integration services used, manual checks. -->

## Checklist

- [ ] `go run ./internal/tools/dev ci` passes (vet, lint, tests, govulncheck).
- [ ] Integration tests pass for any driver this touches.
- [ ] New exported identifiers have doc comments; new packages have at least 80% coverage.
- [ ] Docs in `site/content` and the `CHANGELOG.md` "Unreleased" section are updated.
- [ ] No breaking change to the exported API (see [API stability](../README.md#api-stability)), or it is discussed in the linked issue.
- [ ] For a hot path: the Benchmarks workflow shows no regression.

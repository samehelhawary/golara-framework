# Golara

Golara is a batteries-included web framework for Go. It offers an expressive, convention-driven developer experience on a fast, type-safe runtime that compiles to a single binary.

> **Status: pre-alpha (Phase 0, project bootstrap).** The repository skeleton, tooling and CI are in place. The framework packages are empty placeholders until their phase lands, so the API does not exist yet and will change.

## What it will include

- **HTTP:** a zero-allocation radix router, middleware chains built once at startup, sessions, CSRF protection and rate limiting
- **Validation:** rule sets compiled once, plus typed form requests
- **Strata:** an ORM with typed generic queries, generated row scanners, relations and eager loading
- **Katana:** templates compiled to Go code at build time, so template errors are build errors
- **Async:** queues with goroutine worker pools, events, a job bus with chains and batches, and a scheduler
- **Services:** cache, Redis, filesystem disks, mail, notifications, broadcasting, auth, hashing and encryption
- **The `golara` CLI:** scaffolding, code generation and app commands

These are its design principles:
- explicit code instead of runtime magic
- generics and code generation instead of reflection
- `context.Context` everywhere
- errors as values

## Install the CLI

```sh
go install github.com/samehelhawary/golara-framework/cmd/golara@latest
golara version
```

## Repository layout

| Path | Contents |
|---|---|
| `/` (module `github.com/samehelhawary/golara-framework`) | Framework packages: `foundation`, `container`, `http`, `routing`, `database/strata`, `katana`, `queue`, … |
| `cmd/golara` | The `golara` CLI |
| `contrib/*` | Separate modules for drivers with heavy dependencies (AWS, Pusher, Ably, Memcached, mail APIs, SQL Server) |
| `tools/` | Pinned developer tools (benchstat, govulncheck), run with `go tool` |
| `internal/tools/dev` | Cross-platform task runner used locally and in CI |
| `bench/gated.txt` | Benchmarks that CI protects against regressions |

## Development

Requirements: Go 1.27+. Docker is needed for integration services.

```sh
go run ./internal/tools/dev setup   # install the pinned golangci-lint and actionlint
go run ./internal/tools/dev ci      # vet, lint, test, govulncheck
go run ./internal/tools/dev help    # all tasks
docker compose up -d postgres redis # integration services
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for conventions and quality gates.

## License

Golara is open-source software licensed under the [MIT license](LICENSE). See [NOTICE](NOTICE) for attribution of the work it is derived from.

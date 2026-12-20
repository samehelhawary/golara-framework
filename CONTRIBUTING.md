# Contributing to Golara

Thank you for helping. This guide covers setup, the conventions every change must follow, and the checks a pull request has to pass.

## Setup

1. Install Go 1.27 or newer. Docker is optional, for the integration services.
2. Install the pinned linters:

   ```sh
   go run ./internal/tools/dev setup
   ```

3. Run the full local check before you push:

   ```sh
   go run ./internal/tools/dev ci
   ```

| Task | What it does |
|---|---|
| `go run ./internal/tools/dev fmt` | Format every module (gofmt + goimports) |
| `go run ./internal/tools/dev vet` | `go vet` every module |
| `go run ./internal/tools/dev lint` | golangci-lint every module, actionlint on the workflows |
| `go run ./internal/tools/dev test [-race] [-cover]` | Test the root module and every `contrib/*` module |
| `go run ./internal/tools/dev vuln` | govulncheck every module |
| `go run ./internal/tools/dev bench [-o file] [-gated]` | Run benchmarks (10 runs each) into a file; `-gated` runs only those in `bench/gated.txt`, as CI does |
| `go run ./internal/tools/dev benchgate old.txt new.txt` | Compare two benchmark files and fail on gated regressions |
| `go run ./internal/tools/dev compilecost [-models 100]` | Compile a generated package of Strata models and report its time and peak memory; CI fails over 40 s or 3 GiB for 100 models |
| `go run ./internal/tools/dev compose-check` | Validate `docker-compose.yml` |
| `go run ./internal/tools/dev work` | Write `go.work` at the root (ignored by git), so your editor and plain `go` commands build `contrib/*` against this checkout |
| `go run ./internal/tools/dev contrib-version -version vX.Y.Z [-tag]` | Make every `contrib/*` module require framework vX.Y.Z; with `-tag`, tag them (see [Releasing](#releasing)) |
| `go run ./internal/tools/dev release-check -version vX.Y.Z` | Fail unless the framework and every `contrib/*` module are tagged vX.Y.Z on `origin` |

`-race` needs cgo and a C compiler. On Windows without one, `ci` runs tests without `-race`, and Linux CI always runs with it.

## Modules

- The **root module** holds the framework core. Its dependencies are limited to an allow-list enforced by `depguard` in `.golangci.yml`. To add a dependency to the core, open an issue first.
- **`contrib/<name>`** modules hold drivers that need large third-party SDKs. Each has its own `go.mod`, which requires a released version of the framework, as applications get it, and its own tags (`contrib/<name>/vX.Y.Z`). The `dev` tasks build them against this checkout instead, through a Go workspace they write to a temporary directory; run `dev work` to get the same in your editor. A contrib change that needs an unreleased framework change builds here, and ships once the framework version it requires is released.
- **`tools/`** pins developer tools with the `tool` directive. Run them with `go tool -modfile=tools/go.mod <tool>`.

## Code conventions

- **`context.Context` comes first.** Every function that does I/O takes `ctx context.Context` as its first parameter. Request-scoped state travels in the context, never in package-level variables.
- **Errors are values.** Return typed errors and match them with `errors.Is`/`errors.As`. Panic only for programmer errors.
- **No reflection on runtime paths.** `reflect` is allowed only in `internal/reflectx` (boot-time helpers), `internal/gen` (code generation), tests and dev tooling. `forbidigo` enforces this. Use generics or generated code instead.
- **Options: a struct for data, functional options for behaviour.** A call that takes several plain values, most of them optional, takes an options struct whose zero value means "the defaults" (`strata.PruneOptions`, `strata.IncrementOptions`). A constructor or call that can be configured with behaviour (hooks, clocks, alternative implementations) or that will grow options over time takes `...Option` functions (`bus.Fake(t, d, opts...)`, `log.WithClock`). Do not use positional booleans or a long list of optional positional parameters, and do not mix both styles in one signature.
- **Package defaults use `SetDefault` and `Default`.** A package with process-wide state installs it with `SetDefault(v)` (as `log/slog` does) and reads it with `Default()`. `SetDefault` returns the previous value so a caller can restore it, and `SetDefault(nil)` puts the package back in its initial state: no default, or a fresh empty one where the package starts with one. `chrono.SetDefault(t, clock)` is the one exception: it is a test helper that restores the clock itself. A test fake is `Fake(t, target, opts...)`; it restores the previous state through `t.Cleanup`.
- **Hooks that tests replace are context-scoped where they can be.** A process-wide hook (`str.CreateUUIDsUsing`) forbids `t.Parallel`; offer a context value too (`str.WithUUIDs`) and have framework code read it.
- **Exported identifiers have doc comments**, and every package has a package comment (`doc.go`).
- Prefer the standard library. Use table-driven tests and `t.Parallel()` where tests are independent.

## Code generation

Golara moves work that other frameworks do with runtime reflection to build time (`golara gen`). Every generator must follow these rules:

1. Generated files start with `// Code generated by golara gen <kind>. DO NOT EDIT.`, which Go tooling recognizes.
2. Generated files are named `*_gen.go` and live next to their source.
3. Output is **deterministic**: the same input produces byte-identical output, with no timestamps, map-order dependence or absolute paths.
4. Generated files **are committed**. A build never requires running a generator. CI checks that `golara gen all` produces no diff once generators exist.
5. Generators read Go code with `go/packages` and `go/types`, never with regular expressions.
6. Generator tests are golden-file tests under `testdata/*.golden`, refreshed with `go test ./... -update`.

## Performance

- Hot-path APIs ship with a benchmark that calls `b.ReportAllocs()`.
- On hot paths: no `fmt.Sprintf` (use `strconv` / `strings.Builder`), no `any` boxing, and pre-sized slices and maps.
- Use `internal/bufpool` for temporary buffers.
- **Gated benchmarks:** benchmarks listed in `bench/gated.txt` are protected. The **Benchmarks** workflow (run by hand from the Actions tab, choosing the branch) benchmarks `main` and the branch with `-count=10` and fails if a gated benchmark becomes more than 10% slower (sec/op) or allocates more (allocs/op), with statistical significance as computed by benchstat. It is not run on every push: run it for changes to hot paths and before a release, or locally with `go run ./internal/tools/dev bench -gated` on both sides and `benchgate`. Add a benchmark to the file when it covers a performance-critical path.
- **End-to-end throughput:** `go run ./internal/tools/dev loadtest [-cores 1|4]` serves a hello world from Golara and from raw `net/http` with identical `http.Server` settings and compares them under keep-alive load. A change to the request path must keep Golara at 90% or more of raw `net/http`. For stable numbers, run it on Linux, where the servers and the load generator are pinned to separate CPUs with `taskset`, for example in a `golang:1.27` container.

## Architecture decisions

Significant design decisions are recorded as ADRs (Architecture Decision Records) in `docs/adr/NNNN-short-title.md`. Each one has a **Status** and **Date**, then **Context**, **Decision** and **Consequences** sections. To change an accepted decision, write a new ADR that supersedes it, rather than editing the old one. The planning documents (`docs/`) are currently maintained outside version control.

## Pull requests

Every PR must:
1. Pass `go run ./internal/tools/dev ci`: vet, lint (including the forbidigo and depguard rules), tests and govulncheck.
2. Pass the integration tests for any driver it touches (`docker compose up -d <service>`). The database tests run against the compose services with `GOLARA_DB_INTEGRATION=1 go test ./database/...`; `GOLARA_DB_PGSQL_URL`, `GOLARA_DB_MYSQL_URL` and `GOLARA_DB_MARIADB_URL` override the default URLs.
3. Not regress any gated benchmark (run the Benchmarks workflow when the change touches a hot path).
4. Keep coverage of new packages at 80% or higher (`go test -cover`).
5. Use a focused commit history with imperative commit subjects ("Add radix router", not "Added …").

## Releasing

1. Run the **Benchmarks** workflow on `main`, and `go run ./internal/tools/dev ci`.
2. Move the CHANGELOG.md entry from "unreleased" to the version and date.
3. Tag `main` (`git tag -a vX.Y.Z -m "Release vX.Y.Z" && git push origin main vX.Y.Z`).
4. Release the `contrib/*` modules at the same version, once the proxy serves the framework's:
   1. `go run ./internal/tools/dev contrib-version -version vX.Y.Z` makes each require framework vX.Y.Z, then tidies and builds it outside the workspace, as applications get it.
   2. Commit the `go.mod` and `go.sum` files and get the commit onto `main` (a pull request merged by rebase gets a new hash there).
   3. On `main` at that commit, `go run ./internal/tools/dev contrib-version -version vX.Y.Z -tag` creates the `contrib/<name>/vX.Y.Z` tags; push them with the command it prints.
   4. `go run ./internal/tools/dev release-check -version vX.Y.Z` must pass. `golara new --social` and `--auth=api` require contrib modules at the framework's version, so they fail until these tags exist.
5. Check the published module from a clean directory: `GOBIN=$PWD/bin go install github.com/samehelhawary/golara-framework/cmd/golara@vX.Y.Z`, then `golara new app --auth`, `golara new app2 --auth=katana --social`, `golara new app3 --auth=api`, and in each `go test ./...`, `go run ./cmd/app migrate`, and `go run ./cmd/app about`, which must show vX.Y.Z.
6. Publish the GitHub release. The **Release check** workflow then repeats the check of step 4.

By contributing, you agree that your contributions are licensed under the [MIT license](LICENSE).

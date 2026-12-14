# Framework comparison

The benchmark behind the [Benchmarks](../../site/content/reference/benchmarks.md) page: Golara against Laravel 13 (PHP-FPM and Octane), Laravel Go and Goravel, each serving the same three endpoints from the same PostgreSQL table.

| Endpoint | What it does |
|---|---|
| `/hello` | Returns `Hello, World!`, with only the global middleware |
| `/api/posts` | The first 20 rows of `posts` (1,000 rows, `seed.sql`), read with the framework's ORM, as JSON |
| `/page` | The same rows rendered by a template, through the web middleware: encrypted cookies, a session and a CSRF token |

## Running it

It needs Docker (with Bash, as Git Bash on Windows) and a machine with at least 16 CPUs, so that the server, PostgreSQL and the load generator each have CPUs of their own. On a smaller machine, set the cpusets (see below).

```sh
./run.sh build              # build the images: several minutes, Laravel's runs Composer
./run.sh setup              # start PostgreSQL and load the table
./run.sh golara laravel-go  # benchmark stacks; results go to results.tsv
./run.sh teardown           # remove the containers and the network
```

Each stack is checked (status and size of each endpoint), warmed up for 10 seconds per endpoint, then measured in `ROUNDS` rounds of `DURATION` with `wrk`. A line of `results.tsv` holds the stack, the endpoint, the requests per second, the 99th-percentile latency and any errors; a `memory` line holds the server's memory while it serves `/page`: the process's resident memory for Go, the containers' for PHP.

| Stack | What runs |
|---|---|
| `golara` | A new Golara application with the default middleware |
| `golara-mw` | The same, with `middleware.RequestID` and `middleware.SecurityHeaders` |
| `laravel-go` | A Laravel Go application (`go.laravel.com`) with its default middleware |
| `goravel` | Goravel's application skeleton |
| `goravel-pool` | The same, with a 25-connection database pool |
| `laravel-octane` | Laravel on Octane with FrankenPHP, 8 workers (`OCTANE_WORKERS`) |
| `laravel-fpm` | Laravel on PHP-FPM, 16 workers (`FPM_CHILDREN`), behind nginx |
| `laravel-fpm-persistent` | The same, with persistent database connections |

## Settings

| Variable | Default | |
|---|---|---|
| `ROUNDS`, `DURATION` | `3`, `20s` | Measured rounds per endpoint |
| `CONNS`, `THREADS` | `64`, `6` | `wrk` connections and threads |
| `ENDPOINTS` | `/hello /api/posts /page` | |
| `SERVER_CPUS`, `DB_CPUS`, `WRK_CPUS` | `2-5`, `6-9`, `10-15` | The CPUs of the server, PostgreSQL and `wrk` |
| `GOLARA_VERSION` | `v1.2.3` | The released Golara to build |
| `GOLARA=checkout` | | Build Golara from this repository's working tree instead, to measure a change |

`bench.env` is the environment of Golara and Laravel: production mode, errors only in the log, cookie sessions. Laravel Go and Goravel write theirs when the image is built, each with a new random application key.

## The applications

- `golara/`: `golara new`, then `_files/` (a `Post` model, the routes and a Katana view) and `bench.sh`, which registers the routes and the optional middleware.
- `laravel/`: `composer create-project laravel/laravel:^13`, Octane, then `files/`. OPcache on with the JIT off, an optimized autoloader, and `php artisan optimize` when the container starts.
- `laravel-go/app/`: a minimal Laravel Go application. `hello_bench_test.go` measures its kernel in-process: `cd laravel-go/app && GOWORK=off go test -run x -bench HelloWorld`. Golara's equivalent is `BenchmarkHelloWorldKernel` in `foundation`.
- `goravel/`: Goravel's skeleton at `GORAVEL_VERSION`, cloned when the image is built, then `_files/`. It keeps sessions in files, the only driver it ships.

The Go sources that are copied into a generated application live in `_files` folders, which the Go tool ignores: they belong to the applications, not to this module.

Results depend on the machine: compare stacks measured in the same session.

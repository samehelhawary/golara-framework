# Benchmarks

How fast Golara serves requests, measured against Laravel, the PHP framework it ports (under PHP-FPM and Octane) and two other Go frameworks in the same style: Laravel Go and Goravel. The measurements were taken on 2026-12-14 with Golara v1.2.3; the other versions are listed [below](#versions).

Each stack served the same three endpoints:

- **Hello world**: a route that returns `Hello, World!`, with only the global middleware.
- **JSON**: the first 20 rows of a 1,000-row `posts` table, read with the framework's ORM and returned as JSON.
- **HTML page**: the same 20 rows rendered by a template, through the web middleware: encrypted cookies, a session and a CSRF token in the page.

## Results

Requests per second, with the 99th-percentile latency in brackets:

| Stack | Hello world | JSON | HTML page | Memory |
|---|---|---|---|---|
| **Golara v1.2.3** | **66,969** (4.9 ms) | 11,028 (**15.5 ms**) | **9,301** (18.5 ms) | 51 MiB |
| Golara v1.2.3, with security headers and request IDs | 58,526 (6.3 ms) | 10,412 (17.2 ms) | 9,042 (18.9 ms) | 53 MiB |
| Laravel Go v0.3.0 | 39,247 (32.9 ms) | **11,132** (22.0 ms) | 6,681 (36.1 ms) | **42 MiB** |
| Goravel v1.18.1, with a 25-connection pool | — | 4,924 (33.7 ms) | 3,271 (36.0 ms) | 61 MiB |
| Goravel v1.18.1 | 31,849 (25.1 ms) | 3,129 (144.8 ms) | 1,756 (159.0 ms) | — |
| Laravel 13 on Octane (FrankenPHP, 8 workers) | 3,025 (38.5 ms) | 806 (110.7 ms) | 1,042 (86.4 ms) | 156 MiB |
| Laravel 13 on PHP-FPM, persistent connections | 1,426 (66.2 ms) | 609 (145.5 ms) | 688 (124.2 ms) | 114 MiB |
| Laravel 13 on PHP-FPM | 1,424 (66.2 ms) | 220 (336.5 ms) | 223 (352.1 ms) | — |

Memory is the server's while it serves the HTML page: the process's resident memory for the Go servers, and the container's for PHP, whose servers run several processes (78 MiB for PHP-FPM plus 36 MiB for nginx). A dash is a value that was not measured.

Golara compared to each stack:

| Golara is … | Hello world | JSON | HTML page |
|---|---|---|---|
| … faster than Laravel Go | 1.7× | the same | 1.4× |
| … faster than Goravel with the same pool | — | 2.2× | 2.8× |
| … faster than Goravel | 2.1× | 3.5× | 5.3× |
| … faster than Laravel on Octane | 22× | 14× | 9× |
| … faster than Laravel on PHP-FPM, persistent connections | 47× | 18× | 14× |

## Reading the results

- **The JSON endpoint is limited by the database.** PostgreSQL, on its own four CPUs, answers about 11,000 to 12,000 of these queries a second, so the fastest frameworks meet there. The other two endpoints show the framework's own cost.
- **The lead shrinks as a request does more.** A request that spends most of its time in the database, or in another service, gains less from a faster framework than these figures suggest.
- **Laravel Go gives every route a timeout.** It runs each handler in a goroutine of its own, with a cancelable context, a timer and a copy of the request's state, so that a handler that runs too long is answered with a 503. In-process, it spends about 12.9 µs on a hello-world request, against Golara's 0.28 µs; most of the difference is that goroutine. It also sends security headers and creates a request ID for every request; the second Golara row turns on Golara's [equivalents](../basics/middleware.md#security-headers-and-request-ids) for a like-for-like comparison.
- **Goravel stores sessions in files**, the only session driver it ships, so each request of the HTML page wrote one; the other stacks kept the session in a cookie. Its database pool keeps 10 idle connections by default; the row with a 25-connection pool uses Golara's pool size.
- **Laravel on PHP-FPM** opens a new database connection for each request unless the connection is persistent (`PDO::ATTR_PERSISTENT`). Octane keeps the application in memory between requests and reuses its connections.
- **Golara v1.2.1 and earlier** kept only 2 idle database connections, so under this load most queries opened a new one: about 1,300 requests a second on the JSON endpoint, and failures once the server ran out of local ports. v1.2.2 keeps up to 25; see the [connection pool](../database/queries.md#connection-pool).

## How it was measured

- **Machine**: Docker Desktop on WSL2, 16 CPUs and 32 GB. Each server ran in a container limited to 4 CPUs; PostgreSQL 17 and the load generator had 4 and 6 CPUs of their own.
- **Load**: `wrk -t6 -c64` (64 connections), a 10-second warm-up, then 3 rounds of 20 seconds per endpoint; the tables show the median round. No request failed, except where noted for Golara v1.2.1.
- **Settings**: every stack ran in production mode with debugging off, logging only errors, and with cookie sessions where the framework has them. Each used its default database pool unless a row says otherwise.
- **Laravel**: OPcache on with the JIT off (the PHP 8.5 default), an optimized Composer autoloader, and `php artisan optimize`. PHP-FPM ran 16 workers behind nginx; Octane ran 8 FrankenPHP workers. Other worker counts changed the results little.
- **Responses**: the endpoints returned the same content. The JSON differs in size by up to 5%, because the frameworks format timestamps differently.

Treat the ratios as indicative: they come from one machine, and a real application's routes do more work than these.

The applications, Dockerfiles and the script that runs them are in [`bench/compare`](https://github.com/samehelhawary/golara-framework/tree/main/bench/compare) of the repository: `./run.sh build`, `./run.sh setup`, then `./run.sh golara laravel-go` (or any of the stacks) reproduces a row. Its `GOLARA=checkout` builds Golara from a working tree, to measure a change against the others.

## Versions

| Stack | Version |
|---|---|
| Golara | v1.2.3, Go 1.27 |
| Laravel | Laravel 13.46.0, PHP 8.5.13, Octane on FrankenPHP |
| Laravel Go | `go.laravel.com` v0.3.0 |
| Goravel | `github.com/goravel/framework` v1.18.1, with the Gin HTTP driver |
| PostgreSQL | 17 |

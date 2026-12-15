# Installation

## Requirements

- Go 1.27 or later.
- A database if your application uses one: SQLite works out of the box (it is pure Go, so no C compiler is needed); PostgreSQL, MySQL and MariaDB are supported. SQL Server is available as a separate module.
- Optional services: Redis (cache, queues, locks, rate limits, sessions), an SMTP server or a mail API.

## Install the CLI

```sh
go install github.com/samehelhawary/golara-framework/cmd/golara@latest
golara version
```

The `golara` tool runs without your application: it creates projects, writes files with the `make:*` generators, runs the code generators (`golara gen ...`) and serves your application while you work.

## Create an application

<!-- starter-layout -->
```sh
golara new blog
cd blog
go run ./cmd/app migrate
golara serve --watch
```

Open <http://localhost:8000>. `golara new` accepts these flags:

| Flag | Meaning |
|---|---|
| `--module=path` | The Go module path (default: the directory name) |
| `--api` | An API-only application: no views, sessions or CSRF |
| `--auth[=stack]` | Add authentication scaffolding: registration, login, password reset and email verification, with views and tests, built with a stack: `katana` (Tailwind, the default), `react`, `vue` or `svelte` (pages on [Golara Bridge](../basics/bridge.md)), `api` (JSON with API tokens, in an API-only application) or `plain`. `--auth` alone asks which on a terminal. `golara auth:install` adds it to an existing application ([Starter kits](../security/starter-kits.md)) |
| `--dark` | Keep the dark mode classes of the auth stack |
| `--social` | With a stack that has pages: add sign-in with GitHub, Google, Microsoft or OpenID Connect ([Social login](../security/social-login.md)) |
| `--no-build` | Skip `npm install` and `npm run build` for the auth stack |
| `--no-agents` | Leave out the files for coding agents (see [below](#coding-agents)) |
| `--framework=path` | Use a local checkout of the framework (adds a `replace` directive), for working on Golara itself |

The new application has an `.env` file with a fresh `APP_KEY` and uses SQLite (`database/database.sqlite`).

## Two kinds of commands

Laravel runs every command through one script that loads the application. Go cannot load your code into a tool at run time, so Golara splits commands in two:

- **Framework tool commands** (`golara new`, `golara make:*`, `golara gen *`, `golara serve`) do not need your application to boot.
- **Application commands** (`migrate`, `db:seed`, `queue:work`, `schedule:run`, `route:list`, `about`, your own commands) are compiled into your application. Run them with `go run ./cmd/app <command>`, or with the built binary.

<!-- starter-layout -->
```sh
go run ./cmd/app route:list
go run ./cmd/app migrate:status
go build -o bin/app ./cmd/app && ./bin/app queue:work
```

## Coding agents

A new application comes with files for coding agents such as Claude Code, Codex or Cursor:

| File | Holds |
|---|---|
| `AGENTS.md` | The application's commands, layout and rules: run the generators after editing models and views, never edit `zz_*.go` files, pass the context, test every change. It describes the application's stack (Katana views, Bridge pages or a JSON API) |
| `CLAUDE.md` | Points Claude Code to `AGENTS.md` |
| `.agents/skills/*/SKILL.md` | Step-by-step guides: add a model and migration, add a route and controller, write a feature test, add a queued job, and add a Katana view or a Bridge page |

They are yours to change. `golara auth:install` updates them for the stack it installs, when the application has `AGENTS.md`: a file you changed is a conflict, as with the other files. `--no-agents` leaves them out, or alone.

`AGENTS.md` tells agents to read the framework's docs with `golara docs`, instead of guessing an API:

```sh
golara docs                          # list the pages
golara docs routing                  # print a page, by its path (basics/routing) or its last part
golara docs --search "route model binding"
```

In an application, `golara docs` reads the docs of the framework version its `go.mod` requires, from the Go module cache, so they match the code the agent writes. Elsewhere, it reads those of the `golara` version.

## Next steps

- [Docker development environment](dock.md): run the application, a database, Redis and a mail catcher in Docker with `golara dock`.
- [Directory structure](structure.md)
- [Configuration](configuration.md)
- The [tutorial](../tutorial.md) builds a blog with authentication.

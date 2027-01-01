# Docker development environment

`golara dock` runs an application and the services it uses in Docker: a container with Go and the golara tool that serves the application and rebuilds it on every change, plus a database, Redis, a mail catcher, S3 storage, a search server or a WebSocket server as you choose. It is the equivalent of Laravel's Docker development environment. You need Docker with Compose v2; you do not need Go, PostgreSQL or Redis on your machine to work on the application (installing the golara tool itself still takes Go).

The environment is for development. To run an application in production, build an image of its binary as [Deploying with Docker](../tutorials/deploying.md) shows.

## Installing

In an application:

```sh
golara dock:install                      # PostgreSQL, Redis and Mailpit
golara dock:install --with=mysql,redis   # choose the services
golara dock:install --with=              # no services: SQLite
```

Or when you create the application:

```sh
golara new blog --dock                   # PostgreSQL, Redis and Mailpit
golara new blog --dock=mariadb,mailpit
```

`dock:install` writes two files and edits two more:

| File | What |
|---|---|
| `compose.yaml` | The `app` service and the services you chose, with their health checks and data volumes |
| `docker/dev/Dockerfile` | The development image: Go, the golara tool at the version your `go.mod` requires, Node.js with npm, and the PostgreSQL (the version of the `pgsql` service), MySQL and Redis clients |
| `.env` | Points the application at the services: `DB_HOST=pgsql`, `REDIS_HOST=redis`, `MAIL_HOST=mailpit` and so on |
| `.env.example` | Gets the same values, if the file exists, so a clone of the repository works with them |

`compose.yaml` and the Dockerfile are yours: commit them and change them as you need. `dock:install` refuses to overwrite them unless you pass `--force`. `--force` rewrites both files but does not take back the values in `.env` and `.env.example` of services you no longer list.

The values are development defaults, such as the password `password`, and not secrets. Someone who clones the repository copies `.env.example` to `.env`, then runs `golara dock up -d`, `golara dock app key:generate` and `golara dock app migrate`. An application with a frontend build also needs `golara dock npm ci` and `golara dock npm run build`.

## Starting and stopping

```sh
golara dock up -d          # start in the background; the first start builds the image
golara dock app migrate    # run the migrations in the container
golara dock logs -f app    # follow the application's output
golara dock stop           # stop the containers
golara dock down           # remove them; down -v also removes the data volumes
```

The application is served on <http://localhost:8000>. The `app` container runs `golara serve ./cmd/app --watch -- serve --host=0.0.0.0` over your source, which is mounted at `/app`: change a Go file, a template or `go.mod` and the application is rebuilt and restarted within seconds ([Serving](serving.md)). It also restarts when `.env` changes. `golara dock` settings that Docker Compose reads from `.env`, such as [ports](#ports), need `golara dock up -d`. The Go module and build caches live in volumes, so rebuilds stay fast after `down` and `up`.

## Commands

`golara dock <command>` runs a command in the right container. Commands that run in a container check first that it is running.

| Command | Runs |
|---|---|
| `up`, `down`, `stop`, `restart`, `ps`, `logs`, `build`, `pull` | The `docker compose` command of the same name, with your arguments |
| `app <command>` | A console command of the application: `app migrate`, `app db:seed`, `app queue:work`, `app route:list` |
| `test [arguments]` | `go test ./...` with your arguments; name packages (`./tests/feature/...`) to test only those |
| `go <arguments>` | The go tool: `go mod tidy`, `go get example.com/pkg` |
| `golara <arguments>` | The golara tool: `golara make:model Post -m`, `golara gen models app/models` |
| `npm <arguments>`, `npx`, `node` | Node.js, for the assets of the [`katana` starter kit](../security/starter-kits.md): `npm install`, `npm run build`, `npm run dev` (Vite on `VITE_PORT`, 5173 by default) |
| `shell`, `root-shell` | A shell in the application container, as your user or as root |
| `psql`, `mysql`, `mariadb` | A database shell on the application's database, in the database container |
| `redis` | `redis-cli` in the Redis container |
| `open` | Opens the application in the browser |

Any other command goes to `docker compose` as it is, so `golara dock exec pgsql bash` and `golara dock config` work too. Arguments after the command are passed on unchanged: `golara dock psql -c "select count(*) from users"`. A command that fails returns its exit code, so `golara dock test` works in scripts and CI.

The tests use `.env.testing` (SQLite in memory) as they do outside Docker, so `golara dock test` needs no database service.

## Services

| `--with` | Service | Image | `.env` values | Ports on your machine |
|---|---|---|---|---|
| `pgsql` | PostgreSQL | `postgres:17-alpine` | `DB_CONNECTION=pgsql`, `DB_HOST=pgsql`, `DB_PORT=5432`, `DB_DATABASE`, `DB_USERNAME=golara`, `DB_PASSWORD=password` | `FORWARD_DB_PORT` (5432) |
| `mysql` | MySQL | `mysql:8.4` | The same, with `mysql` and port 3306 | `FORWARD_DB_PORT` (3306) |
| `mariadb` | MariaDB | `mariadb:11` | The same, with `mariadb` and port 3306 | `FORWARD_DB_PORT` (3306) |
| `redis` | Redis | `redis:7-alpine` | `REDIS_HOST=redis` | `FORWARD_REDIS_PORT` (6379) |
| `mailpit` | Mailpit | `axllent/mailpit:v1` | `MAIL_MAILER=smtp`, `MAIL_HOST=mailpit`, `MAIL_PORT=1025` | `FORWARD_MAILPIT_PORT` (1025), `FORWARD_MAILPIT_DASHBOARD_PORT` (8025) |
| `s3` | RustFS, S3-compatible storage | `rustfs/rustfs:1.0.7` | `AWS_ACCESS_KEY_ID=golara`, `AWS_SECRET_ACCESS_KEY=password`, `AWS_BUCKET=local`, `AWS_ENDPOINT=http://s3.localhost:9000`, `AWS_USE_PATH_STYLE_ENDPOINT=true` | `FORWARD_S3_PORT` (9000), `FORWARD_S3_CONSOLE_PORT` (9001) |
| `jaeger` | Jaeger, to view traces | `jaegertracing/jaeger:2.23.0` | `OTEL_EXPORTER_OTLP_ENDPOINT=http://jaeger:4318` | `FORWARD_JAEGER_PORT` (16686), `FORWARD_JAEGER_OTLP_PORT` (4318) |
| `ssr` | The [Bridge server-side rendering](../basics/bridge.md#server-side-rendering) server | `node:24-bookworm-slim` | `BRIDGE_SSR_ENABLED=true`, `BRIDGE_SSR_URL=http://ssr:13714` | None |
| `websockets` | The application's [WebSocket server](../deeper/websockets.md), `ws:start` | The development image | `BROADCAST_CONNECTION=pusher`, `PUSHER_APP_ID=1`, `PUSHER_APP_KEY=golara`, `PUSHER_APP_SECRET=password`, `PUSHER_HOST=websockets`, `PUSHER_PORT=8080`, `PUSHER_SCHEME=http`, `VITE_PUSHER_APP_KEY=golara`, `VITE_PUSHER_HOST=localhost`, `VITE_PUSHER_PORT=8080` | `FORWARD_WS_PORT` (8080) |
| `meilisearch` | Meilisearch | `getmeili/meilisearch:v1` | `MEILISEARCH_HOST=http://meilisearch:7700`, `MEILISEARCH_KEY=masterKey` | `FORWARD_MEILISEARCH_PORT` (7700) |

An application has one database service. `DB_DATABASE` is the application's directory name in snake case. The database containers create the database and the user from the `.env` values the first time they start, so change those values before the first `up`, or remove the data volume with `down -v` afterwards.

- **Mailpit** catches every mail the application sends; read them at <http://localhost:8025>.
- **Jaeger** receives the traces of an application that uses [contrib/otel](../deeper/tracing.md); see them at <http://localhost:16686>. `otel` is accepted as another name for this service.
- **S3**: the `s3` disk needs the [contrib/aws/s3](../deeper/filesystem.md) module in the application. `FILESYSTEM_DISK` is left as it is, so choose the disk yourself. The service creates the `AWS_BUCKET` bucket (`local`) when it starts; browse it in the console at <http://localhost:9001/rustfs/console/> (user `golara`, password `password`). [Temporary URLs](../deeper/filesystem.md#downloads-and-temporary-urls) are signed for the host in `AWS_ENDPOINT`, so it is a name that works on both sides: Compose gives it to the container, and browsers resolve `*.localhost` to your machine. They use port 9000, so they stop working in the browser if you change `FORWARD_S3_PORT`. `minio` is accepted as another name for this service: MinIO's images are no longer published for anonymous use.
- **SSR** runs `bootstrap/ssr/ssr.js`, which `npm run build` writes in a React, Vue or Svelte application: run `golara dock npm run build` first, and `golara dock restart ssr` after each build. The application does not wait for it, and renders pages in the browser while it is down. `bridge-ssr` is accepted as another name for this service.
- **WebSockets** runs `ws:start` from your application in a container of its own. Add the two modules, register the command and the `pusher` driver as the [WebSocket server quick start](../deeper/websockets.md#quick-start) shows, then start it:

  ```sh
  golara dock go get github.com/samehelhawary/golara-framework/contrib/wsserver
  golara dock go get github.com/samehelhawary/golara-framework/contrib/pusher
  golara dock up -d
  ```

  Until the command is registered the container fails and is started again, and the application runs without it. The application publishes to `websockets:8080` inside Docker; the browser cannot resolve that name and connects to `VITE_PUSHER_HOST` and `VITE_PUSHER_PORT`. If you change `FORWARD_WS_PORT`, change `VITE_PUSHER_PORT` too. The server does not restart when you change code; after changing its settings, run `golara dock restart websockets`. `ws` is accepted as another name for this service. Installing it replaces `PUSHER_*` values already in `.env`.
- **Meilisearch**: Golara has no search package. The service runs the server and sets `MEILISEARCH_HOST` and `MEILISEARCH_KEY` for the Meilisearch Go client.

## Adding a service later

```sh
golara dock:add redis mailpit
golara dock up -d
```

`dock:add` adds the service, its volume and a `depends_on` entry for `app` to `compose.yaml`, and sets its values in `.env` and `.env.example`. It edits the layout `dock:install` writes; if you changed `compose.yaml` so much that it cannot find the `services:` and `volumes:` sections, it says so and you add the service by hand.

## A queue worker and the scheduler

`compose.yaml` is yours, so add the processes your application needs. A service that extends `app` uses its image, volumes and settings; only the command differs, and the ports, which `app` already has:

```yaml
services:
  worker:
    extends: app
    command: ["golara", "serve", "./cmd/app", "--watch", "--", "queue:work"]
    ports: !reset []
    stop_grace_period: 10s

  scheduler:
    extends: app
    command: ["golara", "serve", "./cmd/app", "--watch", "--", "schedule:work"]
    ports: !reset []
    stop_grace_period: 10s
```

Put them beside `app`, under the `services:` that is there, then run `golara dock up -d`. `golara dock logs -f worker` follows the jobs. Both restart when you change the code, like the application, and `dock:add` leaves them in place.

`golara dock stop` and `restart` let a running job finish, for up to five seconds. `stop_grace_period` makes Docker wait that long: without it some installations end the container sooner. A job that takes longer is cut off and attempted again after the queue's `retry_after`, if it has [tries](../deeper/queues.md#retries-backoff-and-timeouts) left.

## Changing the database

An application has one database service, so `dock:add mysql` refuses when there is a `pgsql`. Write the environment again with the services you want:

```sh
golara dock:install --with=mysql,redis,mailpit --force
golara dock up -d --remove-orphans   # starts MySQL, removes the PostgreSQL container
golara dock app migrate
```

- `--force` replaces your own changes to `compose.yaml` and `docker/dev/Dockerfile`; commit them first. List every service you want to keep.
- The new database is empty: nothing is copied. The old one stays in its volume, and is there again when you switch back.
- `golara dock down -v` removes the volumes of the services in `compose.yaml`, so it leaves the old database's. `docker volume ls` shows it, as `<directory>_dock-pgsql`.

## Ports

Every port on your machine can be changed in `.env`, which Docker Compose reads for the `${...}` values in `compose.yaml`:

```sh
APP_PORT=8081
VITE_PORT=5174
FORWARD_DB_PORT=55432
FORWARD_REDIS_PORT=56379
```

Then run `golara dock up -d` again. The application and the services still talk to each other on the standard ports inside Docker, so `DB_PORT` stays 5432.

When you change `APP_PORT`, change `APP_URL` too, to `http://localhost:8081` here. Links made during a request use the address of that request, but a queue worker or the scheduler has no request: the links in the mail they send start with `APP_URL`.

## Upgrading the framework

The image installs the golara tool of the framework version your `go.mod` requires: `dock:install` writes it as the `GOLARA_VERSION` build argument of `compose.yaml`. After an upgrade, such as `golara dock go get -u github.com/samehelhawary/golara-framework` or a contrib module that needs a newer framework, the tool in the container is older than the framework, and the watcher stops regenerating the views until you rebuild the image:

```sh
golara dock build          # sets GOLARA_VERSION to the version in go.mod, then builds
golara dock up -d          # recreates the containers from the new image
```

`golara dock build` updates `GOLARA_VERSION` first and says so (`compose.yaml: GOLARA_VERSION v1.7.33 -> v1.7.35`). Commit the change with `go.mod`, so the next person's image matches.

## Files on Linux

On Linux the container writes into your project as your own user: `golara dock` passes your user and group ids to the image build (`DOCK_UID`, `DOCK_GID`), and the image runs as a user with those ids. If you build the image another way, set them yourself, or files the container creates (generated code, `storage/logs`) belong to user 1000. Docker Desktop on macOS and Windows maps ownership itself.

## A local framework checkout

An application made with `golara new --framework=path` replaces the framework with a directory on your machine, which the container cannot see. `dock:install` warns about it: builds in the container fail until you remove the `replace` line from `go.mod`, or mount the checkout into the container and point the `replace` at its path there.

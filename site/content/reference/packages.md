# Packages

Every package of the framework, with the guide that explains it and its API reference on pkg.go.dev. The reference lists every exported name with its documentation; the guides show how the pieces are used together.

The import path of a package is `github.com/samehelhawary/golara-framework/` followed by its name here.

| Package | What it does | Guide | Reference |
|---|---|---|---|
| `auth` | Guards, user providers, remember-me cookies and email verification | [Authentication](../security/authentication.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/auth) |
| `auth/gate` | Abilities and policies | [Authorization](../security/authorization.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/auth/gate) |
| `auth/notifications` | The password reset and email verification notices | [Resetting passwords](../security/passwords.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/auth/notifications) |
| `auth/passwords` | Password reset brokers and tokens | [Resetting passwords](../security/passwords.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/auth/passwords) |
| `broadcast` | Event broadcasting, channel authorization and the broadcast drivers | [Broadcasting](../deeper/broadcasting.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/broadcast) |
| `bus` | Dispatching jobs, chains and batches | [Jobs](../deeper/jobs.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/bus) |
| `cache` | Cache stores, typed helpers, tags and atomic locks | [Cache](../deeper/cache.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/cache) |
| `cache/ratelimit` | The rate limiter and named limiters | [Rate limiting](../deeper/rate-limiting.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/cache/ratelimit) |
| `concurrency` | Running work concurrently and deferring work until after the response | [Concurrency](../deeper/concurrency.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/concurrency) |
| `config` | The application configuration | [Configuration](../getting-started/configuration.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/config) |
| `config/env` | Environment files and environment variables | [Configuration](../getting-started/configuration.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/config/env) |
| `console` | Console commands: signatures, output, prompts and the command registry | [Console commands](../deeper/console.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/console) |
| `container` | The dependency-injection container | [Service container](../deeper/container.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/container) |
| `crypt` | Encryption with the application key | [Encryption](../security/encryption.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/crypt) |
| `ctxdata` | Request- or job-scoped data carried in a `context.Context` | [Context](../deeper/context.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/ctxdata) |
| `database` | Connections, the connection manager, read/write splitting and transactions | [Database: query builder](../database/queries.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database) |
| `database/migrate` | The migrator and the migration file creator | [Migrations](../database/migrations.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/migrate) |
| `database/query` | The fluent query builder and the SQL grammars | [Database: query builder](../database/queries.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/query) |
| `database/schema` | The schema builder: tables, columns and indexes | [Migrations](../database/migrations.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/schema) |
| `database/seed` | Database seeders | [Seeding](../database/seeding.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/seed) |
| `database/strata` | Strata, the ORM: models, typed queries, relations, casts and events | [Strata models](../strata/models.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/strata) |
| `database/strata/authprovider` | The user provider that signs in Strata models | [Authentication](../security/authentication.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/strata/authprovider) |
| `database/strata/factory` | Model factories | [Factories](../strata/factories.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/strata/factory) |
| `database/strata/genapi` | Helpers called by the code `golara gen models` writes |  | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/strata/genapi) |
| `database/strata/routebind` | Route model binding | [Routing](../basics/routing.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/database/strata/routebind) |
| `errors` | Typed errors and the error handler | [Error handling](../basics/errors.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/errors) |
| `events` | The typed event dispatcher | [Events](../deeper/events.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/events) |
| `filesystem` | Disks: local and remote file storage | [File storage](../deeper/filesystem.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/filesystem) |
| `filesystem/disktest` | The contract tests every disk driver passes |  | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/filesystem/disktest) |
| `foundation` | The application, its builder, the boot sequence and service providers | [Directory structure](../getting-started/structure.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/foundation) |
| `foundation/maintenance` | Maintenance mode | [Deployment](../getting-started/deployment.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/foundation/maintenance) |
| `hash` | Password hashing with bcrypt, Argon2i and Argon2id | [Hashing](../security/hashing.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/hash) |
| `http` | The request context (`Ctx`): input, uploads, content negotiation and responses | [Requests and input](../basics/requests.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/http) |
| `http/client` | The HTTP client: fluent requests with retries, pools and fakes | [HTTP client](../deeper/http-client.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/http/client) |
| `http/httptest` | Request builders and response assertions for testing handlers | [HTTP tests](../testing/http.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/http/httptest) |
| `http/middleware` | The built-in HTTP middleware | [Middleware](../basics/middleware.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/http/middleware) |
| `http/resource` | API resources | [API resources](../strata/resources.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/http/resource) |
| `image` | An image pipeline over pluggable drivers | [Images](../deeper/images.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/image) |
| `jsonschema` | A fluent JSON Schema builder |  | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/jsonschema) |
| `katana` | The runtime of Katana, the template engine | [Views and Katana](../basics/views.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/katana) |
| `katana/dynamic` | Katana templates rendered from a string at run time | [Rendering templates from a string](../basics/katana-runtime.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/katana/dynamic) |
| `katana/expr` | The expression language of runtime templates: parser and evaluator | [Rendering templates from a string](../basics/katana-runtime.md#expressions) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/katana/expr) |
| `log` | The log manager and its channels | [Logging](../basics/logging.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/log) |
| `mail` | Sending email | [Mail](../deeper/mail.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/mail) |
| `notify` | Sending notifications over mail, database, broadcast and other channels | [Notifications](../deeper/notifications.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/notify) |
| `pagination` | The paginators: length-aware, simple and cursor | [Pagination](../database/pagination.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/pagination) |
| `pipeline` | Sending a value through a list of stages |  | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/pipeline) |
| `process` | Running external commands | [Processes](../deeper/processes.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/process) |
| `queue` | The queue manager, the drivers, the worker and the job envelope | [Queues](../deeper/queues.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/queue) |
| `queue/middleware` | Job middleware: overlap prevention, rate limiting, exception throttling | [Jobs](../deeper/jobs.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/queue/middleware) |
| `queue/phpserial` | Reading jobs queued by an application of the source framework |  | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/queue/phpserial) |
| `redis` | The Redis connection manager | [Redis](../database/redis.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/redis) |
| `routing` | The router, route groups, resource controllers and the middleware registry | [Routing](../basics/routing.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/routing) |
| `schedule` | The task scheduler | [Task scheduling](../deeper/scheduling.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/schedule) |
| `session` | HTTP sessions and their storage handlers | [Sessions](../basics/sessions.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/session) |
| `session/cachesession` | The cache-based session driver |  | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/session/cachesession) |
| `session/dbsession` | The database session driver |  | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/session/dbsession) |
| `support` | Small helpers: retry with backoff, rescue, tap, blank and filled | [Helpers](../deeper/helpers.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support) |
| `support/arr` | Provides dot-notation access and helpers for JSON-like data | [Helpers](../deeper/helpers.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/arr) |
| `support/chrono` | A fakeable clock and calendar helpers on `time.Time` values | [Helpers](../deeper/helpers.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/chrono) |
| `support/collection` | `Collection[T]`, a fluent wrapper around a slice, and `KeyedCollection[K, V]` | [Collections and helpers](../deeper/collections.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/collection) |
| `support/fluent` | Provides Fluent, a container for dynamic JSON-like attributes with dot-notation access and typed, lenient readers | [Helpers](../deeper/helpers.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/fluent) |
| `support/inflector` | Provides the English pluralizer and singularizer |  | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/inflector) |
| `support/manager` | `Manager[T]`, a generic driver manager |  | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/manager) |
| `support/messagebag` | Provides Bag, an ordered collection of messages keyed by field |  | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/messagebag) |
| `support/number` | Formats and parses numbers for people | [Helpers](../deeper/helpers.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/number) |
| `support/omap` | Provides Map, an insertion-ordered map |  | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/omap) |
| `support/seq` | Lazy adapters over `iter.Seq` and `iter.Seq2` | [Collections and helpers](../deeper/collections.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/seq) |
| `support/str` | Provides string helpers and the fluent Stringable type | [Strings](../deeper/strings.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/str) |
| `support/timebox` | Running a function for at least a minimum duration |  | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/timebox) |
| `support/uri` | Provides an immutable, fluent URI value | [Helpers](../deeper/helpers.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/support/uri) |
| `testing` | The test application harness, HTTP test client, fakes and database helpers | [Testing](../testing/getting-started.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/testing) |
| `translation` | Translating language keys | [Localization](../deeper/localization.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/translation) |
| `validation` | Validating request input and other JSON-like data against rule sets | [Validation](../basics/validation.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/validation) |
| `validation/dbrule` | The database side of the `exists` and `unique` rules |  | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/validation/dbrule) |
| `validation/rule` | Fluent builders for validation rules | [Validation](../basics/validation.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/validation/rule) |
| `view` | The registry of compiled Katana views | [Views and Katana](../basics/views.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/view) |
| `vite` | Vite-built assets in Katana views | [Frontend assets](../basics/assets.md) | [pkg.go.dev](https://pkg.go.dev/github.com/samehelhawary/golara-framework/vite) |

## Separate modules

Drivers that pull in a large dependency live in their own modules under `contrib/`, so an application only downloads what it uses. Each is imported from `github.com/samehelhawary/golara-framework/contrib/<name>` and documented in the guide of the feature it extends.

Contrib modules are released with the framework, under tags of their own (`contrib/<name>/vX.Y.Z`), and each version requires the framework version it was released with. Add one with `go get github.com/samehelhawary/golara-framework/contrib/<name>@latest`. Go then upgrades the framework in your `go.mod` to at least that version if it is older.

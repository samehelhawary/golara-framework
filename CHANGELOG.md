# Changelog

All notable changes to Golara are listed here. Versions follow
[semantic versioning](https://semver.org/); until 1.0 a minor version may
change the API.

## v1.7.36 (2027-01-01)

### Fixed

- `golara dock build` after a framework upgrade: the image installs the
  golara tool of the `GOLARA_VERSION` build argument that `dock:install`
  wrote into `compose.yaml`, so after `go get` moved the framework to a
  newer version the rebuilt image kept the old tool, and the watcher kept
  printing `not regenerated: this golara is v1.7.33 and the application
  requires the framework at v1.7.35` although it told you to run
  `golara dock build`. `golara dock build` now sets `GOLARA_VERSION` to the
  version in `go.mod` first and prints the change. The watcher's message
  adds `golara dock up -d`, which recreates the containers from the new
  image, and the dock page has a section on upgrading the framework.

## v1.7.35 (2026-12-31)

### Fixed

- `golara lsp`: after `routes/web.go` changed on disk without a save in the
  editor (a git checkout, a script, another editor), go to definition of a
  route name went to the line the route had before, until the language
  server restarted. A route's line from `route:list` is no longer used when
  its file changed after the routes were listed: the line is read from the
  file and the routes are listed again. The server also reloads the routes
  and the types when the editor reports changed Go files
  (`workspace/didChangeWatchedFiles`); generated `zz_*` files reload only
  the types.

## v1.7.34 (2026-12-29)

### Fixed

- `route:list` showed a closure route defined in a dependency, such as the
  `storage/{path}` routes, with its full path in the Go module cache, which
  is under the user's home folder and so shows the user name. The table now
  shows it from the module path on (`github.com/…@v1.7.33/…`), as Laravel
  shows `vendor/…`; `--json` still has the full path.
- `golara new` apps now ignore `storage/framework/tinker_history` in
  `.gitignore`, so a `tinker` session no longer leaves an untracked file.

## v1.7.33 (2026-12-27)

### Fixed

- `golara new app --auth` with its input from the null device
  (`</dev/null`, `<NUL` on Windows), as scripts and CI jobs run it, took
  the input for a terminal: it asked which stack to install, read nothing
  and stopped with "aborted, no answer given". It now installs the default
  stack, as `--help` says. The null device is a character device, like a
  terminal, so a terminal is now detected by asking the operating system
  for its terminal attributes; `golara dock`, colored output and `tinker`
  use the same check.

## v1.7.32 (2026-12-27)

### Added

- `golara lsp`, a language server for Katana templates, used by the
  Golara extension for VS Code and any editor that speaks LSP. It
  reports template errors while you type, completes directives,
  components and their props, view and route names, and the Go code
  inside `{{ }}` and directive arguments from its types (fields,
  methods, package members, the names in scope). It explains a
  directive on hover, and goes to the definition of a view, a
  component or a route name. `golara lsp --directives` prints the
  directive table as JSON.
- `route:list --json` gives each route's definition: the file and line
  that registered it.
- `golara docs --json`: the pages, a page and search results, for
  editors.
- The Katana directive reference (`golara docs katana-directives`):
  every directive with an example.
- The Katana compiler reports every broken template at once instead of
  stopping at the first.

### Fixed

- `@includeIsolated` passed the parent view's data on, as `@include`
  does. It now passes only the data it is given.

## v1.7.31 (2026-12-25)

### Fixed

- A new application passes `golangci-lint run` with its default linters.
  The generated `cmd/app/main.go` dropped the errors of its
  `fmt.Fprint` calls without a word (errcheck), and `resources/views`
  reported `routeIs` unused in the stacks whose views don't call it
  (unused). Every `golara new` stack was checked.

## v1.7.30 (2026-12-21)

### Fixed

- `golara serve` no longer regenerates the views when it is older than
  the framework version the application's `go.mod` requires: it prints
  why and keeps the running application. A running `golara dock` of an
  older checkout rewrote the views of a newer one with its old compiler
  when the files were switched under it, and the next build failed
  (`undefined: __` for a view helper the newer compiler rewrites).

## v1.7.29 (2026-12-21)

### Added

- foundation: `BRIDGE_SSR_TIMEOUT` (the `bridge.ssr.timeout` setting) bounds
  how long a first visit waits for its server-side render, as `500ms` or a
  number of seconds; 3 seconds by default, as before
  (`bridge.DefaultSSRTimeout`). While the SSR server is down or
  restarting, such as during a deploy, each first visit waited the full 3
  seconds before the client rendered the page.

## v1.7.28 (2026-12-21)

### Fixed

- database: `Connection.Ping` inside a transaction of its context, or on a
  pinned connection, now pings through it. It took a connection from the
  pool, which has none free while an in-memory SQLite database's only
  connection holds a test transaction: a health check (the health-check
  recipe) in a test with `RefreshDatabase` waited until its timeout and
  answered 503.

## v1.7.27 (2026-12-21)

### Fixed

- foundation: a context that carries an application (the requests and
  `Context()` of a test application, console commands, queued jobs) now
  carries its events dispatcher, job bus and broadcast manager too, so
  `events.Dispatch`, `bus.Dispatch` and the broadcast functions reach
  that application. In tests that run in parallel they used the default
  application, which is whichever one booted last: an event dispatched
  by a request went to another test's application, past `FakeEvents`.
- translation: on Windows, a key with a character that a file name can't
  have, such as `__("What happened?")`, no longer logs a load error. The
  loader looked for a group file named after the key, and Windows answers
  "The filename, directory name, or volume label syntax is incorrect."
  instead of "not found" when the locale's folder exists. Such a name is
  now a missing file, as a colon already was.

## v1.7.26 (2026-12-21)

### Fixed

- ctxdata: `Value[T]` converts a whole number between Go's integer types
  when it fits. A queued job restores its dispatcher's context with
  numbers as `int`, so a value added as an `int64` (a tenant id, as in the
  "Scope every query to the current tenant" recipe) read back as missing
  in the job, and the job's queries found nothing.

## v1.7.25 (2026-12-21)

### Fixed

- katana: the view helpers (`__`, `trans_choice`, `route`, `config` and
  the others) work in the props given in braces to `@extends`,
  `@include` and the like, as in `@extends("layouts.site", {title:
  __("Send a ticket")})`. The build used to fail with `undefined: __`.

## v1.7.24 (2026-12-21)

### Fixed

- number: locales that CLDR writes in their own digits (`ar`, `fa`, `bn`,
  `mr`, `ne`, `my`...) are formatted in those digits, as `١٬٢٣٤٫٥` for
  `ar`. They used to get the digits 0-9 with the locale's separators, as
  `1٬234٫5`. `Parse` and `ParseInt` accept the locale's digits as well as
  0-9.

## v1.7.23 (2026-12-21)

### Fixed

- bridge: a form that names an error bag (`errorBag` in the client, the
  `X-Bridge-Error-Bag` header) now gets the default bag's errors under
  that name, as in the source framework, when the server flashed no bag
  of that name. A form request without a bag of its own flashes into the
  default bag, so its errors never reached such a form: the page got an
  empty bag.

## v1.7.22 (2026-12-21)

### Fixed

- routing: `Redirect(c).Guest(path)` on a request without a session now
  redirects, without remembering the URL, as the source framework does.
  It failed with `ErrNoSession`, so an API route behind `auth`, called
  without a token and without `Accept: application/json`, answered 500
  instead of sending the client to the login page.

## v1.7.21 (2026-12-21)

### Fixed

- queue: on SQLite, the database queue's first pop no longer waits 5
  seconds. It read the database version to choose its lock, through a
  pooled connection; in tests on an in-memory database the only
  connection is in the test's transaction, so the read waited for its
  timeout. SQLite and SQL Server take the same lock in every version,
  and their version is no longer read.

## v1.7.20 (2026-12-21)

### Fixed

- workflow: a resume could be lost, leaving its run waiting for good. A
  `Resume` that read the run while it was still advancing, and saved its
  payload just after the run suspended on that wait and looked for
  resumes, did not wake the run: it went by the status it had read
  before. It now reads the status again after saving the payload.

## v1.7.19 (2026-12-21)

### Fixed

- bus: with `gtest.FakeBus`, a batch made with the package's `NewBatch`
  inside `bus.Chain` reached `ChainedBatchWhere` without its jobs, so a
  test of `b.Jobs()` or `b.HasJobs` failed although the chain was right.
  Such a batch has no dispatcher until the chain is dispatched; it now
  takes the chain's.

## v1.7.18 (2026-12-21)

### Fixed

- http: a file input left empty is no input. Browsers send it as a part
  with an empty file name and no content, which Go's multipart reader
  made a text field "", so a `files.*` file rule refused a form sent
  without files ("The files.0 field must be a file."). Such parts are now
  dropped, as the source framework does.

## v1.7.17 (2026-12-21)

### Fixed

- contrib/vips: a chain that starts with `Cover`, `Scale` or `Resize`,
  alone or after `Orient`, is made while the image is decoded, with
  libvips' thumbnail of the encoded bytes. A JPEG was decoded in full
  first, so the vips driver was slower than the pure Go one for photos:
  a 12-megapixel phone photo to a 96-pixel avatar took 499 ms against 355
  ms; it now takes 64 ms.
- contrib/vips: `Cover`, `Scale` and `Resize` turned a photo upright by
  its EXIF orientation, without `Orient`. Like the pure driver, they now
  leave that to `Orient`.

## v1.7.16 (2026-12-21)

### Fixed

- New migrations were dated in the machine's local time, while the
  source framework dates them in the application's timezone. A migration
  made with `golara make:migration` on a computer east of UTC sorted
  after one made later inside `golara dock`, which runs in UTC, so a
  fresh database ran them in the wrong order. `make:migration`, the
  `make:*-table` commands and `golara make:migration` now use the
  application's timezone (`APP_TIMEZONE`, else UTC).

## v1.7.15 (2026-12-21)

### Fixed

- An error page of a global middleware, rendered before any route
  matched (a body over the post size limit, maintenance), fell back to
  the built-in page when its view used `route()`: the route names were
  not known yet. Views now use the application's router until a route
  matches.

## v1.7.14 (2026-12-21)

### Fixed

- A request body over the post size limit answered 413 and closed the
  connection with the body unread, so a browser still sending it, such as
  a form with large photos, showed a network error instead of the 413
  page. The body is now read and discarded first, as PHP does past
  `post_max_size`, up to `middleware.PostSizeDrain` (64 MiB) past the
  limit.

## v1.7.13 (2026-12-21)

### Fixed

- `@error("files.*")` and the error bag's `Has`, `Get` and `First` did
  not match the fields of a list (`files.0`, `files.1`): a `*` now
  matches them, as in the source framework, so one line under a multiple
  file input shows the message of any file.

## v1.7.12 (2026-12-21)

### Added

- `MiddlewareFor` and `WithoutMiddlewareFor` on resources, the source
  framework's `middlewareFor` and `withoutMiddlewareFor`: middleware for
  some actions only, such as a rate limit on `store`.

### Fixed

- `social.Fake` built the real driver of the faked service, so faking an
  OpenID Connect provider failed without `OIDC_ISSUER`. A faked service
  now needs none of its settings.

## v1.7.11 (2026-12-21)

### Fixed

- The `database` session driver left `user_id` empty: the `sessions`
  table now gets the id of the user signed in on the default guard, and
  loses it again when they sign out, as in the source framework.

## v1.7.10 (2026-12-21)

### Fixed

- Cursor pagination on a time column repeated items: a cursor wrote the
  time without its fraction of a second and its zone, so on SQLite, which
  stores times as text with a zone, every page began with the last item
  of the page before; elsewhere, items whose times had fractions were
  repeated or skipped, and a time behind a pointer made the pages never
  end. A cursor now writes a time in `pagination.CursorTimeLayout`, and
  the query binds it as a time again. Older cursors keep working.
- Route model binding: a missing model now answers 404 with the model's
  not-found error, as `FindOrFail` does, so JSON requests get
  `{"message": "No query results for model [Post] 7"}` instead of
  `{"message": "Not Found"}`, also for soft-deleted models and
  `{post:slug}` bindings; an enum binding miss gets its
  `Case [...] not found` message. The HTML 404 page is unchanged.
- `chrono.Now(c)` in a controller, in the test application's `Context()`
  and in requests made by the test client now uses the application clock
  in `app.timezone` instead of the machine's local time zone, so day
  boundaries no longer depend on the host's zone. A test's frozen or moved
  time still applies. New `chrono.HasClock` reports whether a context
  carries a clock.
- Strata: `Relation.First` and `Relation.Get` on a belongsTo relation
  whose foreign key is null return nothing without running a query, as
  eager loading already did.
- The SQL in a query error (and in `QueryExecuted.RawSQL`) shows a
  `time.Time` binding as the database sees it (`2026-12-20 21:03:11`), not
  with Go's monotonic clock reading, and a pointer binding as the value it
  points to (a nil pointer as `null`), not as a memory address.
- The Tailwind page links wrote the Previous and Next labels into
  `aria-label` with their entity escaped again, so a screen reader read
  "&laquo;" aloud.

### Documentation

- The migrations guide says that SQLite ignores `From(n)` and starts at 1.

## v1.7.9 (2026-12-21)

### Fixed

- An observer registered in a provider's `Boot` method ran once more for
  every test application of the process: each `gtest.NewApp` boots the
  providers again, and `strata.Observe` added the observer's listeners
  each time. An observer type is now registered once per model type, and
  observing the same type again replaces the earlier registration.

### Documentation

- The model events guide says that `strata.On` adds a listener on every
  call, also in the `Boot` of each test application, and recommends an
  observer for handlers registered at boot.

## v1.7.8 (2026-12-20)

### Fixed

- Strata could not assign a value to a model field whose type is a named
  type of another package, such as an enum that `golara make:enum` writes
  in `app/enums` (`Status enums.Status`). Loading rows worked, but
  `strata.Fill`, `FirstOrCreate` attributes and the defaults that
  `strata.UseDatabaseDefaults` reads back after an insert failed with
  `cannot assign string to *enums.Status`. Such fields, and pointers to
  them, are now assigned by their kind: string, integer, float or bool.
  A value of a named type, such as `enums.StatusOpen`, now also fills a
  plain `string` or integer field.

## v1.7.7 (2026-12-20)

### Fixed

- `golara dock app schema:dump` failed with PostgreSQL: the image had
  Debian's `pg_dump` 15, which refuses the version 17 server of the
  `pgsql` service. The image now installs the PostgreSQL 17 client from
  the PostgreSQL project. Existing applications: copy the first `RUN`
  step into `docker/dev/Dockerfile` from a new application (or run
  `golara dock:install --force` if you did not change these files), then
  `golara dock up -d --build`.
- A failed `schema:dump` left an empty or half-written schema file, which
  `migrate` would load into a new database. The dump is now written to a
  side file and moves into place only when it succeeds, so an older dump
  stays as it was.

### Documentation

- The URLs guide said that Katana templates have no `route()` helper.
  They have it, with `url()` and `asset()`.

## v1.7.6 (2026-12-20)

### Fixed

- `golara dock npm run dev` did not update the browser on Windows after a
  CSS or JavaScript change: Docker does not report changes in a folder
  shared from Windows. In `golara dock` the dev server now looks for
  changed files itself. Existing applications: copy the `watch` setting
  into `vite.golara.js` from a new application.

## v1.7.5 (2026-12-20)

### Fixed

- Pages lost their styles after `npm run build` until the application was
  restarted: they linked to the previous build's files, which the build
  deletes. In development the build manifest and the fonts manifest are
  now read again when they change. Production still reads them once.

## v1.7.4 (2026-12-20)

### Added

- The Bridge guide shows how to have Bridge and Katana pages in one
  application, and how to load a Katana page in full when a Bridge visit
  is redirected to it, such as the login page after the session expired.
- `go run ./internal/tools/dev release-check` and a workflow check that
  the `contrib` modules are released with the framework.

### Fixed

- `golara new --social` and `golara new --auth=api` (and
  `golara auth:install` with them) failed with "unknown revision": they
  require `contrib/social` and `contrib/apitokens` at the framework's
  version, and those modules were not released with the last versions.
  From this version on they are released together again. With an older
  version, require `contrib/social v1.5.0` or `contrib/apitokens v1.4.0`
  in `go.mod`.
- `golara dock:install` and `dock:add` also set the services' values in
  `.env.example`. A clone of the repository, which has no `.env`, got
  the SQLite settings and showed an error page. Existing applications:
  copy the values from `.env` to `.env.example`, without your secrets.
- `key:generate` works with a `.env` that has Windows line endings. It
  said "No APP_KEY variable was found", for example after copying the
  `.env.example` of a repository cloned on Windows.
- New Katana applications ignore `bootstrap/ssr` in git, the bundle that
  server-side rendering writes.

## v1.7.3 (2026-12-20)

### Added

- The `User` model of new applications has a `MailAddress` method, so
  `mail.To(user)` works. The "invalid recipient" error names the method
  to add. Existing applications: add
  `func (u *User) MailAddress() mail.Address { return mail.Addr(u.Email, u.Name) }`.

### Fixed

- `golara serve` passes `SIGTERM` on to the application and waits for
  it, up to five seconds. `golara dock stop` and `restart` killed a
  queue worker in the middle of a job, which then failed with "attempted
  too many times". Existing applications: the fix is in the golara tool
  inside the dock image. Require the new version in `go.mod`, set
  `GOLARA_VERSION` in `compose.yaml` to it, and run
  `golara dock up -d --build`.
- A queue worker that is stopped no longer reports the cache or queue
  read it was in the middle of as a "context canceled" error.

## v1.7.2 (2026-12-20)

### Changed

- A disk whose driver is in a module of its own (`s3`, `ftp`, `sftp`)
  and is not registered says which module to add and what to call,
  instead of "driver [s3] is not supported".

### Fixed

- `golara dock`: temporary URLs of the `s3` disk open in the browser.
  They pointed to `http://s3:9000`, a name that exists only inside
  Docker; `AWS_ENDPOINT` is now `http://s3.localhost:9000`, which works
  on both sides. Existing applications: in `compose.yaml` give the `s3`
  service the network alias `s3.localhost`
  (`networks: {default: {aliases: [s3.localhost]}}`), change
  `AWS_ENDPOINT` in `.env`, and run `golara dock up -d`.
- New applications turn tracing off in `.env.testing`. With the
  `contrib/otel` provider added, every test waited ten seconds for a
  collector and failed. Existing applications: add
  `OTEL_SDK_DISABLED=true` to `.env.testing`.

## v1.7.1 (2026-12-19)

### Fixed

- `golara serve --watch` restarts the application when `.env` changes.
  In `golara dock`, adding a service or changing the database wrote new
  settings that the running application did not read: after a change
  from PostgreSQL to MySQL it kept using PostgreSQL, without an error.
  Existing applications: the fix is in the golara tool inside the dock
  image. Require v1.7.1 in `go.mod`, set `GOLARA_VERSION: v1.7.1` in
  `compose.yaml`, and run `golara dock up -d --build`.
- `golara serve --watch` no longer misses a file saved while a build is
  running: it builds again when the build ends.

## v1.7.0 (2026-12-19)

### Added

- `golara dock`: a `websockets` service (`golara dock:add websockets`)
  runs the application's `ws:start` command, the `contrib/wsserver`
  WebSocket server, in a container of its own, publishes it on
  `FORWARD_WS_PORT` (8080) and sets the `PUSHER_*` values in `.env`.

## v1.6.2 (2026-12-17)

### Security

- `golara new` writes a key of its own into `.env.testing`. It used to
  copy the application's private `APP_KEY` from `.env` into
  `.env.testing`, which is committed, so publishing the repository
  published the key. Existing applications: if `.env.testing` holds the
  same `APP_KEY` as `.env`, give `.env` a new key (sessions and
  encrypted values made with the old key stop working) and keep the
  old one in `.env.testing` for tests only, or replace both.

## v1.6.1 (2026-12-17)

### Fixed

- The React starter kit's root view loads the React Refresh preamble
  (`@viteReactRefresh`): with `npm run dev` running, pages failed with
  "@vitejs/plugin-react can't detect preamble" and rendered nothing.
  Existing React applications: add `@viteReactRefresh` on the line
  before `@vite(...)` in `resources/views/app.katana.html`.

## v1.6.0 (2026-12-16)

### Added

- Package `workflow`: durable workflows on the queue workers. A
  workflow is a struct with `Handle(run *workflow.Run) error`, registered
  with `workflow.Register[W](name)`. Each advance, the queued
  `workflow.Advance` job, replays `Handle` with the recorded results of
  `workflow.Step` / `run.Do` (3 tries, 10s then 1m backoff by default;
  `Tries`, `Backoff`, `Timeout`, `Fatal`, `RetryAfter`, `RetryAt`;
  `CurrentStep` gives an idempotency key), `run.Sleep`, `run.SleepUntil`
  and `run.Now`; a run whose history does not match its code fails with
  `ErrNondeterministic`. `workflow.Start`, `workflow.StartOnce` (a key
  held by one unfinished run; queued at commit inside a transaction),
  `workflow.Find`; leases keep advances of a run apart and a time
  budget hands long runs over. Database store (`make:workflow-tables`,
  `WORKFLOW_STORE`, `DB_WORKFLOW_CONNECTION`, `DB_WORKFLOW_PREFIX`) and
  memory store (the default when `APP_ENV=testing`);
  `WORKFLOW_QUEUE_CONNECTION`, `WORKFLOW_QUEUE`. A queue connection that
  runs jobs at once, such as sync, cannot hold a sleeping run:
  `ErrQueueCannotDelay`.
- Workflow waits: `workflow.WaitFor[T](run, name, workflow.Within(d))`
  and `run.Wait` suspend a run until `workflow.Resume(ctx, runID, name,
  payload)` delivers a payload (a resume that comes first is kept for
  the wait; the first resume wins) or the timeout gives `ErrTimedOut`.
  `run.NewToken(name)` with `workflow.ResumeToken` and
  `workflow.ResumeURL`, the URL of the route `workflow.resume`
  (`POST /_workflow/resume/{token}`, a JSON body; registered for an
  application with workflows; `WORKFLOW_ROUTES`, `WORKFLOW_PATH`). Queued advances carry their wake time, so a run has
  one timer at a time and an advance that finds the run held by a dead
  worker comes back when its lease ends.
- Workflow operations: `workflow.Cancel` (the run stops before its next
  step), `workflow.Retry` (a failed run replays; its failed steps get new
  tries; a `StartOnce` run takes its key again or gets `ErrKeyTaken`),
  the `Failed(ctx, info, err)` hook (`workflow.Failer`), attributes
  (`workflow.Attribute` at start, `run.SetAttribute`), `workflow.List`,
  `workflow.PurgeWhenCompleted`, `(*workflow.Manager).Prune` and
  `ResumeStalled`. Events `RunStarted`, `StepTrySucceeded`,
  `StepTryFailed`, `RunSuspended`, `RunCompleted`, `RunFailed`,
  `RunCancelled` on the application's dispatcher. Commands
  `workflow:list`, `workflow:show`, `workflow:retry`, `workflow:cancel`,
  `workflow:resume`, `workflow:prune`, `workflow:resume-stalled`
  (scheduled every minute in an application with workflows;
  `WORKFLOW_RESUME_STALLED`) and `make:workflow`.
- Workflow parallel steps and versioning: `workflow.Go(run, name, fn)`
  runs a step in its own goroutine and returns a `*workflow.Future[T]`
  (`Wait`); futures must be waited for before a sleep, a wait or the end
  of `Handle` (`ErrUnwaited`). `run.Changed(name)` is true for runs that
  reach it after a deploy and false for runs that passed the point
  before; a replay passes over a marker the code no longer asks for.
- Package `workflow/workflowtest`: `Start` runs a workflow in a test on a
  memory store and a fake clock, replaying `Handle` on every advance;
  `Travel`, `TravelTo`, `Resume`, `ResumeToken`, `Token`, `Cancel`,
  `Retry`, `MockStep`, and assertions (`AssertCompleted`, `AssertFailed`,
  `AssertWaiting`, `AssertSleepingUntil`, `AssertOutput`,
  `AssertStepRan`, `AssertStepTries`, ...). `Fake` records starts:
  `AssertStarted`, `AssertStartedTimes`, `AssertNotStarted`,
  `AssertNothingStarted`. `workflow.InterceptSteps` and
  `workflow.InterceptStarts` are their hooks.
- Docs: the Workflows guide and the tutorial "A durable workflow".
- `(*queue.Connection).RunsAtOnce`.
- Server-side rendering of Bridge pages. With `BRIDGE_SSR_ENABLED=true`,
  the first visit of a page posts it to a Node server, and the root view
  prints the HTML and title it renders (the props `ssrHead` and
  `ssrBody`), which the browser hydrates. A server that is down, slow or
  failing leaves the page to the browser, and the error is reported.
  `bridge.Config.SSR`, `bridge.SSR`, `bridge.WithoutSSR`,
  `(*bridge.Bridge).Config`; `BRIDGE_SSR_URL` and `BRIDGE_SSR_BUNDLE`.
  The commands `bridge:start-ssr` and `bridge:stop-ssr`, and the `ssr`
  service of `golara dock`.
- The React, Vue and Svelte starter kits build the server's bundle
  (`npm run build` runs `vite build --ssr` too, into `bootstrap/ssr`),
  hydrate a server-rendered page, and read the application name of the
  titles from `VITE_APP_NAME`. Their `.env` gets `VITE_APP_NAME` and
  `BRIDGE_SSR_ENABLED=false`. The Vue kit's `Modal` teleports its dialog
  once mounted, so a rendered page hydrates without a mismatch. The kits
  need the 0.2.0 versions of the `@golara/bridge` packages.
- `@golara/bridge` 0.2.0: `createServer` in `@golara/bridge/server`, and
  `titleHead`, `escapeHtml`. `@golara/bridge-react`, `-vue` and `-svelte`
  0.2.0: `createBridgeApp` renders a page on the server when given the
  page and a render function, and `Head` gives the server the title;
  their `/server` entry points export `createServer`. Svelte's
  `createBridgeApp` hydrates a server-rendered page. Vue's `usePage` and
  `$page` belong to their application, so concurrent server renders keep
  their pages apart.

## v1.5.0 (2026-12-15)

### Added

- Files for coding agents in new applications: `AGENTS.md` (the
  application's commands, layout and rules, for its stack), a `CLAUDE.md`
  that points to it, and skills in `.agents/skills` (add a model and
  migration, a route and controller, a feature test, a queued job, a
  Katana view or a Bridge page). `golara auth:install` updates them for
  the stack it installs, and removes the skills of the previous stack
  when they are unchanged. `--no-agents` on `golara new` and
  `golara auth:install` leaves them out, or alone.
- `golara docs`: the framework's documentation in the terminal: the list
  of pages, one page (`golara docs routing`), or a search
  (`golara docs --search "route model binding"`). In an application it
  reads the docs of the framework version `go.mod` requires, from the
  module cache.
- `(*vite.Vite).IsFake`.
- `contrib/otel`: OpenTelemetry tracing. `otel.Provider{}` traces each
  HTTP request (named after its route, continuing a caller's
  `traceparent`), the database queries, outgoing HTTP requests and queued
  jobs it causes (the trace travels to the worker in the job's payload),
  and adds `trace_id` and `span_id` to log records. It is configured with
  the standard `OTEL_*` variables, which may be in `.env`, and exports
  over OTLP/HTTP.
- `contrib/social`: social login. `social.Redirect` and `social.Callback`
  run the OAuth 2.0 flow, with `state` and PKCE kept in the session, for
  GitHub, Google, Microsoft and any OpenID Connect provider (found through
  its discovery document); `social.WithDriver` adds others. Services are
  configured from `GITHUB_CLIENT_ID` and the like, or the `social` config
  section. `social.Fake` returns a given user in tests.
- `--social` on `golara new` and `golara auth:install`, for the stacks
  with pages: buttons for the configured services under the login and
  register forms, the routes and a controller that signs in the linked
  user, links an account whose email address the service verified, or
  creates a user, and a `social_accounts` table.
- Package `feature`: feature flags. Define a feature with a resolver
  (`feature.Func` over the user, `Unscoped`, `Static`, `Lottery`); its
  value for each user, team or other scope is decided on the first
  check and stored, so it stays the same. `feature.Active`, `Value`,
  `ValueAs[T]` (variants), `For(scope)`, `Activate`, `Deactivate`,
  `Forget`, `ActivateForEveryone`, `Purge`; the array store (default) or
  the database store (`FEATURE_STORE=database`, `make:features-table`);
  values read once per request. The `features:name,...` middleware,
  `@feature` and `@featureany` in views, `feature.Prop` for Bridge
  pages, the `feature:purge` command, events, and `feature.Fake` for
  tests.
- `golara dock:add jaeger`: a Jaeger service to view the traces.
- `(*foundation.App).WrapHandler`: net/http middleware around the HTTP
  kernel, which sees every request and its final response.
- `(*queue.Manager).WrapJobs`: code around each job attempt, which can
  give the job a context of its own.
- `(*log.Manager).ShareContextFunc`: attributes computed from each
  record's context, on every channel.

### Fixed

- `vite.Fake(t)` called before the application boots (`gtest.NewApp`)
  did nothing: booting installed the application's own Vite over the
  fake, so pages answered 500 "Vite manifest not found". An application
  booted while a fake is installed now keeps the fake as its Vite.

## v1.4.0 (2026-12-15)

### Added

- `golara auth:install` adds the authentication scaffolding of `golara new
  --auth` (registration, login, password reset, email verification,
  password confirmation and profile pages, with their tests) to an
  existing web application. Files that already match are left alone, the
  starter's own `routes/web.go` is replaced, and any other file that
  exists with other contents stops it before it writes anything, unless
  `--force` is given.
- Starter kit stacks: `golara new --auth[=stack]` and
  `golara auth:install [stack]` build the pages with `katana` (the new
  default: Katana components styled with Tailwind CSS, Alpine.js and Vite,
  with a dropdown navigation and a profile page with a delete-account
  dialog) or `plain` (the plain-CSS views, no Node needed). Without a
  stack, both ask which one on a terminal, then whether to keep dark mode;
  `--dark` keeps the `dark:` classes, and `--no-build` skips
  `npm install` and `npm run build`.
- The `api` starter kit stack: `golara new shop --auth=api` (or
  `--api --auth`) makes an API-only application with JSON endpoints for
  registration, token login and logout, the current user, password reset
  and email verification, using `contrib/apitokens`; the mail links lead
  to `FRONTEND_URL`. `golara auth:install` in an API-only application
  installs it.
- `golara dock`: the development image has Node.js, `app` publishes
  `VITE_PORT` (5173), and `golara dock npm`, `npx` and `node` run in it.
- The `react`, `vue` and `svelte` starter kit stacks: single-page
  applications on Golara Bridge. The controllers render React, Vue or
  Svelte pages with `bridge.Render`; the pages, layouts and components
  are Tailwind CSS ports of the `katana` stack's, with `useForm` forms,
  error bags for the password and delete-account forms, and a
  `HandleBridgeRequests` middleware that shares `auth.user` and the
  flashed `status`. The feature tests assert the pages with
  `AssertBridge`.
- The `bridge` package, Golara Bridge: single-page applications with
  React, Vue or Svelte on server-side routes and controllers.
  `bridge.Render(c, "Posts/Show", props)` sends a page, the component
  and its props, as the root view on a first visit and as JSON to the
  client's visits (`X-Bridge`). `bridge.Middleware` reloads clients with
  old assets (409 with `X-Bridge-Location`) and turns a 302 after `PUT`,
  `PATCH` or `DELETE` into a 303. Pages get an `errors` prop with the
  flashed validation errors; props may be functions, computed only when
  sent, and partial reloads ask for some props only (`bridge.Optional`,
  `bridge.Always`). `bridge.Share`, `bridge.Location`.
- `testing`: `AssertBridge`, `AssertBridgeMissing` and `BridgePage` for
  Bridge pages.
- The Bridge clients, npm packages in `js/`: `@golara/bridge` (the
  router: visits, history, partial reloads, file uploads, the
  asset-version reload, the progress bar) and `@golara/bridge-react`,
  `@golara/bridge-vue` and `@golara/bridge-svelte` (`createBridgeApp`,
  `Link`, `useForm`, `usePage`, `Head`, persistent layouts). CI runs
  their type checks, tests and builds.
- `http.ResponseWriter.SetStatus` replaces the status from a
  `BeforeWriteHeader` hook.

### Changed

- `golara new --auth` without a stack asks which one on a terminal, and
  uses `katana` without one; `--auth=plain` gives the views of earlier
  versions.

### Fixed

- Starter kit: a wrong current password on the profile page showed
  `validation.current_password` instead of its translated message.
- `@golara/bridge-svelte` 0.1.1: `Head` sets the document's title instead
  of adding a second `<title>`, which the browser ignored when the root
  view had one.

## v1.3.1 (2026-12-15)

### Fixed

- `golara version` no longer prints "commit unknown, built unknown" for a
  tool installed with `go install ...@version`, whose build has no VCS
  data: it leaves out what it does not know, as in
  `golara v1.3.0 (darwin/arm64, go1.27.5)`.

## v1.3.0 (2026-12-15)

### Added

- `golara dock`: a Docker development environment for an application.
  `golara dock:install --with=pgsql,redis,mailpit` (or `golara new
  --dock`) writes `compose.yaml` and a development image with Go and the
  golara tool, which serves the application with `golara serve --watch`,
  and points `.env` at the services: `pgsql`, `mysql`, `mariadb`,
  `redis`, `mailpit`, `s3` (RustFS) and `meilisearch`. `golara dock:add`
  adds services later. `golara dock up`, `app <command>`, `test`, `go`,
  `golara`, `shell`, `psql`, `mysql`, `mariadb` and `redis` run in the
  containers; other commands go to `docker compose`.

### Documentation

- `getting-started/dock`: the Docker development environment.

## v1.2.4 (2026-12-14)

### Documentation

- `reference/benchmarks`: requests per second, latency and memory of
  Golara, Laravel 13 (PHP-FPM and Octane), Laravel Go and Goravel on the
  same three endpoints, with how they were measured.
- `bench/compare`: the benchmark kit behind that page: an application for
  each stack, its Dockerfile, and `run.sh`, which builds, runs and
  measures them.

## v1.2.3 (2026-12-14)

### Added

- `middleware.SecurityHeaders` sets browser security headers on every
  response; `DefaultSecurityHeaders()` sends `X-Content-Type-Options:
  nosniff`, `X-Frame-Options: SAMEORIGIN`, a referrer policy and a
  cross-origin opener policy. Content-Security-Policy, Permissions-Policy
  and Strict-Transport-Security (HTTPS only) are opt-in fields.
- `middleware.RequestID` gives each request an ID: it reuses a
  reasonable `X-Request-Id` from the request or makes one, adds it to the
  context data (`request_id`) so logs and queued jobs carry it, and returns
  it in the response. `middleware.RequestIDFrom(ctx)` reads it.
- Neither is in the default middleware stack.

### Documentation

- `basics/middleware`: security headers and request IDs; the deployment
  checklist points to them.

## v1.2.2 (2026-12-14)

### Fixed

- A database connection kept only 2 idle sessions (the database/sql
  default), so under concurrent load most queries opened and closed a
  connection. On PostgreSQL with 64 concurrent requests that cut a
  20-row JSON endpoint from about 11,900 to about 1,300 requests a
  second, and at that rate the process ran out of local ports and queries
  failed ("cannot assign requested address"). A pool now opens up to 25
  sessions and keeps them open between queries (`database.DefaultMaxOpen`).
  A `max_open` of 0 now means that default; a negative one is unlimited.

### Added

- `DB_MAX_OPEN` and `DB_MAX_IDLE` size the connection pool from `.env`.

### Documentation

- `database/queries`: the connection pool, its keys and how to size it.

## v1.2.1 (2026-12-14)

### Changed

- The `contrib/*` modules require a released framework version
  (v1.2.0) instead of a placeholder replaced by the local checkout, and
  are tagged at each release (`contrib/<name>/vX.Y.Z`). `go get` of a
  contrib module now resolves to a release instead of a pseudo-version of
  the latest commit, works in a module that does not require the
  framework yet, and upgrades the framework to the version the module
  needs. In this repository the `dev` tasks build them against the
  checkout through a temporary Go workspace; `dev work` writes one for
  editors, and `dev contrib-version` pins and tags the modules at a
  release.

### Documentation

- Documented APIs added in v1.1 and v1.2 that had no guide: reading
  standard input and `console.ConfirmToProceed` (console commands),
  `Router.ResolveMiddleware` (middleware), `routing.WithErrorStacks` for a
  router outside an application (errors), and how contrib modules are
  versioned and added (packages).
- A new tutorial, a chat room over WebSockets: Golara's own WebSocket
  server with a presence channel, broadcast messages, a typing indicator
  made of client events, and tests that run the server in-process. It is
  replayed like the others; a replayed `go get` of a contrib module now
  builds the checkout's copy of it.

## v1.2.0 (2026-12-14)

### Fixed

- On PostgreSQL a time written to a `timestamp` (without time zone)
  column kept its clock reading and lost its zone, and was read back as
  UTC: on a server or with an `app.timezone` that is not UTC, saved times
  came back hours off (10:00+05:00 was read as 10:00 UTC). The connection
  now writes such times in UTC, as the MySQL driver already did, so a
  time keeps its instant. Rows written before the fix keep the shifted
  value.
- Strata wrote a model's times in their own zone; only query bindings
  were converted to the `app.timezone` zone. On SQLite, which stores
  times as text, a time set from the local clock (a factory's
  `time.Now()`) and a timestamp Strata set were stored in two zones and
  compared wrongly as text. Inserted and updated values are now converted
  too.
- SQLite read a misspelled double-quoted column as a string, so a where
  clause on it compared the column's name as text: no rows, or every row
  when the value equalled the name, which an update or delete would then
  change. SQLite connections now turn that reading off, and the query
  fails with "no such column". Raw SQL must quote strings with single
  quotes; the connection option `double_quoted_strings: true` restores
  the old reading.
- A query run with the request's `*http.Ctx` as its context raced with
  the end of the request: database/sql watches a query's rows and a
  transaction in a goroutine that can run after the pooled Ctx was
  reset (found by the race detector). The database layer now hands
  database/sql the request's own context.
- Katana rejected one-letter component tags such as `<x-a>` as
  malformed namespaced names.
- `filesystem.Fake(t, m, disk)` gives each call a temporary directory of
  its own, so tests with their own managers can fake the same disk in
  parallel; before, they shared `storage/framework/testing/disks/<disk>`
  and one test's cleanup deleted the other's files.

### Added

- The `tinker` command: an interactive console over the booted
  application that evaluates the template expression language (not Go).
  Session variables and `_`, multi-line input, script mode and
  `--execute`, functions for configuration, SQL and table queries, schema
  listing, routes and the cache, application functions through
  `tinker.WithFunc` / `WithFuncs`, and a confirmation in production.
- `errors.WithStack` and `*errors.StackError` record the stack where an
  error was created; the debug page shows it as the error's stack and the
  debug JSON lists it in `trace`. The wrapper is transparent to
  `Is`/`As`, the error handler's type rules, the logged `error_type` and
  throttle keys.
- Debug page: a "Returned to the framework at" section shows the route
  handler that returned the error (with `app.debug` only; handlers are not
  wrapped otherwise), or where the error reached the renderer.
  `routing.WithErrorStacks` and `Router.SetErrorStacks` turn the
  recording on.
- `strata.Models` and `strata.ModelByName` look up registered models by
  name or morph alias, without reflection; `ModelInfo` reads them
  (`Find`, `Rows`, `Count`) in their serialized JSON form, with global
  scopes applied. Ambiguous names are reported as
  `strata.ErrAmbiguousModel`.
- tinker: `models()`, `model_find`, `model_rows` and `model_count` read
  Strata models by name in their serialized form, so hidden fields stay
  hidden; line editing in a terminal (cursor and word movement, deletion
  keys; a line wider than the terminal scrolls sideways), Up/Down
  history in `storage/framework/tinker_history`, Tab
  completion, and Ctrl+C to drop the current input.
- `routing.Router.ResolveMiddleware` turns middleware names and groups
  into one middleware, sorted and deduplicated as a route's are.
- `console.IO.Stdin` and `console.ConfirmToProceed` (the production
  confirmation `migrate` and the other commands use).
- `contrib/apitokens`: personal access tokens for APIs. Several named
  tokens per user with abilities (`*` wildcard), optional expiry,
  last-used tracking and an optional secret prefix; a `tokens` auth guard
  with a session fallback for first-party single-page apps; a `stateful`
  middleware that gives only first-party requests a session and a CSRF
  check on API routes; `abilities`/`ability` middleware; `apitokens.ActingAs` for tests; the
  `tokens:prune-expired` and `make:tokens-table` commands.
- `contrib/wsserver`: a WebSocket server speaking the Pusher Channels
  protocol, so an application can run its own real-time server. Public,
  private, presence and encrypted channels, client events, the signed
  HTTP API (events, batch events, channels, users, terminate
  connections), a `ws:start` command, and optional Redis pub/sub across
  processes. The `pusher` broadcaster and pusher-js clients work against
  it unchanged. With scaling enabled, presence members and the HTTP API's
  channel counts are shared through Redis (`RedisPresenceStore`,
  `WithPresenceStore`): a user connected through several nodes is one
  member, `member_added`/`member_removed` follow its first and last
  connection cluster-wide, and `/channels`, `/channels/{name}` and
  `/channels/{name}/users` answer for the whole cluster. Nodes keep a
  heartbeat (`WithHeartbeat`, 10s with a 30s TTL); the members of a node
  that died are removed by the others.
- `contrib/mercure`: a Mercure broadcaster (driver `mercure`). It
  publishes to a Mercure hub with HS256 publisher JWTs and answers
  `/broadcasting/auth` with a subscriber JWT, set as the
  `mercureAuthorization` cookie, for `EventSource` clients. The default
  broadcasting configuration gains a `mercure` connection read from the
  `MERCURE_*` variables.
- `katana/dynamic`: render Katana templates from a string at run time
  (stored e-mail templates, CMS snippets), with the escaping and output of
  compiled views. Includes and layouts go through a loader; output size,
  loop iterations, include depth and template size are limited; errors
  carry name:line:col. `view.RenderInline` and `http.RenderTemplate` use
  it. Runtime templates also render components (`<x-alert
  :message="msg">`, props converted by their `@props` types, attribute
  bag and slot methods, named slots, `@aware`, `<x-dynamic-component>`)
  through the loader, components written in Go
  (`dynamic.WithComponents`), and `@pushOnce`, `@prependOnce`,
  `@pushIf`, `@fragment` (`Template.ExecuteFragment`) and `@while`, with
  output identical to compiled views.
- `katana/expr`: the Katana expression language as a standalone,
  reflection-free parser and evaluator, with built-in functions and a
  pluggable environment. `katana.RuntimeValue`, `katana.ToData` and
  `(*katana.Loop).KatanaField` give runtime templates their data.
- A rich debug error page for HTML responses when `app.debug` is on: the
  error chain, stack frames with source snippets (application frames
  open), the request with sensitive headers, query and body fields
  masked, the route and user id, runtime information, the query log and a
  "Copy as Markdown" button. `APP_EDITOR` (`app.editor`) turns frames into
  editor links. New `http.RenderOptions` fields `AppName`,
  `Environment`, `Version`, `Editor`, `User` and `Queries`, and the
  `http.DebugQuery` type. An error with a `Callers() []uintptr` method
  shows its own stack.

### Documentation

- `database/queries`: how times are written to and read from columns
  without a time zone.
- `deeper/queues`: a job that fails on the `sync` connection is not
  written to the failed-job store; as in the source framework, only the
  worker stores failed jobs (now pinned by a test).
- The JSON API tutorial's `curl` requests are replayed, with the
  statuses the page shows; the tutorial runner gained `status=N` and
  `set=NAME=field` on its step markers, and expands `$NAME`. Docker steps
  run under a compose project of their own and are taken down with their
  volumes when the page ends, failed or not.

## v1.1.0 (2026-12-13)

### Fixed

- `App.Defer` and `concurrency.Defer` now wait for the unit of work, as
  documented: work deferred in a request runs after the response has been
  sent, and work deferred in a console command when it returns (after each
  job in `queue:work` and each pass in `schedule:work`). It is dropped when
  the response status is 400 or more or the command failed, unless
  deferred with `DeferAlways`. `DeferName` and `ForgetDeferred` now have
  an effect. Before, the work was always queued at once. A deferred
  function no longer sees values stored on the `http.Ctx` with `Set`.
- The application builds a translator at boot, over the framework's lines
  and the `lang` directory, in `app.locale` with `app.fallback_locale`,
  and makes it the default. Before, `__()` returned keys and `APP_LOCALE`
  had no effect until the application set one up itself.
- The application builds its Vite at boot from the public path and
  `app.asset_url`, and makes it the default. Before, `@vite` looked in
  `public` under the working directory and ignored the asset URL.
- A seeder marked `seed.WithoutModelEvents` now runs without model events;
  the marker had no effect.
- A Strata user model wrapped by `authprovider` (one without its own
  `Authenticatable` methods) can reset its password: the wrapper
  implements `passwords.CanResetPassword` with the `email` column, or the
  model's own `EmailForPasswordReset`. Before, the broker returned
  `ErrCannotReset`.
- The error for a mail transport that comes from a contrib module
  (`ses`, `postmark`, `resend`, `mailgun`, `cloudflare`) says which module
  registers it.
- `queue:work` and `schedule:work` stop gracefully on the first Ctrl+C or
  `SIGTERM`: jobs and scheduled runs in flight finish first. A second
  signal ends the process at once. Before, the signal killed the process
  mid-job.
- `gtest.DatabaseTruncation` migrates an in-memory SQLite database for
  every test. Before, only the first test application of the process was
  migrated and later ones failed with "no such table".
- A request that fails authentication is answered as JSON when the
  application's `ShouldRenderJSONWhen` callback says so, like every other
  error. Before, only the `Accept` header counted, so an API request
  without it was redirected to a `login` route (a 500 when there is none).
- A new `--api` application renders every error as JSON, whatever the
  `Accept` header: its `bootstrap/app.go` sets `ShouldRenderJSONWhen`.
  Before, a request without `Accept: application/json` got HTML errors.
- A translation key that is not a valid file name (a colon, on Windows)
  is a missing line, not a load error.
- `queue:failed` no longer prints a stray `</>` after the job id.
- Form method spoofing works: a `POST` form with a `_method` field of
  `PUT`, `PATCH` or `DELETE` (the `@method` directive), or an
  `X-HTTP-Method-Override` header, reaches that route when no `POST`
  route matches the path. It was documented but never implemented, so
  such forms answered 405 in a browser; the starter's profile forms were
  among them.
- `@can`, `@cannot` and `@canany` see the signed-in user in views
  rendered from a handler. Before, they always denied.
- `@auth` and `@guest` are right on pages without auth middleware.
  Before, a signed-in user was shown as a guest there.
- Renderers registered with `http.Render` run before an error's own
  `Render` method, so an application can replace the response of failed
  validation, unauthenticated requests and `http.AbortWith`. A renderer
  that returns nil without writing falls through to the error's own
  `Render`. A catch-all renderer for `error` now receives these errors
  too and should return nil for the ones it does not replace.
- Model timestamps are set in the application timezone (`app.timezone`)
  and the times of loaded models are converted to it, without changing
  their instants. Before, they were in the machine's zone.
- The notification fake matches a model notifiable by its type and key,
  so an assertion accepts a copy of the row that was loaded again.
- `gtest.FakeStorage` keeps each fake disk in a temporary directory of
  its own and removes it when the test ends, so parallel tests may fake
  the same disk.
- `gtest.DatabaseTransactions(gtest.Seed())` runs the seeder inside the
  test transaction. Before, the option was ignored.
- Under `concurrency.WithSync`, the tasks of one `concurrency.Defer` call
  inside an application run in order as one deferred callback. Before,
  they ran concurrently.
- `golara gen views` reports a compile error when a branch or closer of
  the open block is glued to a word (`@if(ok)yes@else no@endif`). Before,
  it was printed as text and the branch was lost without a message.
  E-mail addresses such as `joe@else.com` are still text.
- `make:mail` writes the `mail.Register` line a queued mailable needs.
- `make:event` no longer generates a `BroadcastOn` method, which made
  every generated event broadcast; `make:event --broadcast` generates
  one.
- `make:policy --guard=name` types the policy's user as the user model of
  that guard. Before, the flag was ignored. An undefined guard is
  refused.
- A new application's `serve` binds the port before printing "Server
  running", so an address in use is reported as an error. Existing
  applications can copy the change into `cmd/app/main.go`.
- `queue:restart`, `queue:pause` and `queue:resume` warn when the default
  cache store uses the `array` or `null` driver, because the signal
  cannot reach workers in other processes.
- Generated applications no longer name the source framework's starter
  kit or console script in comments.
- `mimes:docx` (and `xlsx`, `pptx`, `odt`, `ods`, `odp`, `epub`) accepts
  real files of that type: `UploadedFile.MimeType` looks inside a zip
  archive for the document format it holds. Before, every such file was
  `application/zip` and failed the rule.
- A cache store factory may resolve another store of its manager. Before,
  `Manager.Store` held its lock while the factory ran, and the call never
  returned.
- Channel authorization denies access (403) when a channel parameter is
  bound to a model that does not exist through the router's model
  binding. Before, it answered 404.
- `down --render=<view>` renders the view when the application goes down
  and serves that page. Before, the page was the view's name. The view
  receives the props `status`, `message` and `retryAfter`; a missing view
  is an error and the application stays up.
- The `--auth` starter's layout shows "Log in" and "Register" to guests,
  instead of the signed-in links and a "Log Out" button.
- Parallel tests no longer share a database. Strata models, seeders and
  the `exists` and `unique` validation rules use the database of the
  application in their context (`database.WithManager`, set by
  `foundation.WithApp` and the testing package). Before, they used the
  application that booted last, so parallel `gtest.NewApp` tests wrote
  to each other's databases.
- With `strata.SetLocation` (or `app.timezone`), `time.Time` bindings of
  Strata queries are converted to that zone, so on SQLite they compare
  with the stored times by instant.
- A nil pointer to a custom cast (`Discount *Money`) is NULL: it
  serializes as `null` and is saved and compared without calling the
  cast's value-receiver methods, which panicked. `Fill` assigns to such a
  field through the new `Meta.Assign`, which `golara gen models` writes
  for these fields, without reflection (run the generator again).
- `Has(factory.Children(rel, f))` no longer creates an extra parent when
  `f` has its own parent for the same relation.
- A stubbed error in an HTTP client fake (`client.FakeMap{"*":
  context.DeadlineExceeded}`) is returned as itself, wrapped in the
  `ConnectionError`, instead of a new error with its message, so
  `errors.Is` recognises a faked timeout.
- `migrate:fresh` drops the tables of a connection that has tables but no
  migrations table, such as those of migrations pinned to it while
  another connection was migrated. Before, it skipped the drop and the
  migrations failed with "table already exists".
- Stale package comments in `bus`, `mail`, `notify`, `queue`, `redis`, `session`, `database/schema`,
  `auth` and `foundation/maintenance`.

### Added

- `httptest.Response` gained `AssertOk` and `AssertJSONPath(path, want)`,
  the names the `testing` package's response uses, so the same assertion
  chain works on both. `AssertJSONPath` also takes a `func(v any) bool`.
  `AssertOK` and `AssertJSON(path, want)` keep working.
- `App.Translator()` and `App.Vite()`.
- `http.FromContext(ctx)` returns the `*http.Ctx` a context is or derives
  from.
- `strata.EventsDisabled(ctx)` reports whether a context was made with
  `strata.WithoutEvents`.
- The `ASSET_URL` environment variable sets `app.asset_url`.
- `middleware.SetLocale(middleware.LocaleOptions{...})` sets the locale
  of each request from a callback or the `Accept-Language` header,
  restricted to a list of supported locales. Handlers, views and
  validation messages translate into it.
- `strata.UseDatabaseDefaults[T](columns...)` names columns that are left
  to their database default when a model is inserted with the zero value
  in them; the stored value is read back into the model.
- `strata.SetLocation` and `strata.Location`: the time zone of model
  timestamps outside an application.
- `strata.SameModel(a, b)` compares two models held as interfaces by
  type and key.
- `foundation.Builder.WithConsoleMode` marks console mode for a custom
  `main`.
- The `golara` CLI has the `make:cache-table`, `make:session-table`,
  `make:notifications-table`, `make:queue-table`,
  `make:queue-failed-table` and `make:queue-batches-table` commands of
  the application binary; `--table=name` names a renamed table.
- `database.WithManager`, `database.ManagerFrom` and `database.ManagerIn`
  carry a database manager in a context.
- `strata.AddGlobalScopeContext`: a global scope that receives the
  context the query runs with, for filters such as the current tenant.
  `WhereHas` and `WithCount` subqueries pass on the outer query's context.
- A `logging` configuration section built from `LOG_CHANNEL`, `LOG_STACK`,
  `LOG_LEVEL`, `LOG_FORMAT` and the other `LOG_*` variables, as the
  source framework's `config/logging.php`. The default channel stays
  `stderr`; the starter's `.env` lists the variables.
- `DB_REDACT_BINDINGS` (the connection option `redact_bindings`): query
  error messages show the SQL's placeholders instead of the values,
  which may be secrets, so they stay out of logs. `QueryError.Redacted`.
- `strata.Meta.Assign` and `genapi.AssignPointer`, the generated setter
  for nullable custom-cast fields.
- `query.Builder.MapBindings` maps the bindings of a query as they are
  added.

### Documentation

- New guides: mail, notifications, jobs and batches, model factories,
  seeding, API resources, query scopes and soft deletes, model events,
  localization, frontend assets, Redis, images, concurrency, helpers,
  password reset and email verification. The authentication guide gains
  Registration and Starter sections.
- Rewritten in depth: queues, migrations, authorization, serialization,
  CSRF and the whole testing section, with a new database testing guide.
- Three new tutorials, each built and run end to end: a JSON API,
  authentication and roles, and background work. The blog tutorial's test
  listing is corrected (it did not compile).
- The four tutorials are replayed from their own pages on every change:
  `go run ./internal/tools/docsite tutorial` creates each application
  from the page's commands and listings, builds it and runs its tests.
  The background-work tutorial ran a command two steps before creating
  it; that is corrected.
- `docsite check` also checks the API names in prose against the
  packages' exported names.
- The sidebar is grouped into Tutorials, Guides and Reference, with a new
  page listing every package, its guide and its API reference.
- Four more tutorials, replayed like the others: testing the blog,
  deploying it (with a Dockerfile and a compose file), file uploads, and
  live updates with server-sent events.
- Fifteen recipes: custom validation rules, casts and cache drivers, a
  second database, tenant scoping, CSV downloads, middleware parameters,
  error pages, signed links, login throttling, health checks, a console
  command with a progress bar, a daily digest, a custom notification
  channel and faking an external API.
- The filesystem guide says how to serve the `public` disk from the
  application.
- Stated where behaviour is deliberate: `queue:work --stop-when-empty`
  leaves delayed jobs queued; the `sync` connection runs a job once; a
  connection without `retry_after` uses 60 seconds; `auth` runs before
  `throttle`; encrypted casts serialize decrypted; `strata.Observe` skips
  methods with another signature; SQLite migrations run without a
  transaction; `make:request` generates an `Authorize` that refuses.

## v1.0.0 (2026-12-13)

### Upgrading to 1.0

1.0 removes the 71 names deprecated in v0.10.0. Upgrade to v0.10.1 first
and run `golangci-lint` (or `staticcheck`): every remaining use of a
deprecated name is reported (SA1019) with its replacement. Then:

- Run `golara gen models` in every package with models. Generated models
  from any earlier version use `Meta.State` and `StrataState()`, and
  those from before v0.10.0 also call `strata.AppendJSON*`; none of these
  exist any more. The compile errors point at `zz_generated_models.go`.
- Change every form request's `Authorize(c *http.Ctx) bool` to return
  `error`: `nil` to allow, `validation.ErrUnauthorized` to refuse. A
  request that still has the bool form is refused with an error that
  names the method (a 500), never let through.

The compatibility promise from 1.0 on covers the exported API with one
exception: the surface that only generated code calls, which is the
package `database/strata/genapi` and the accessor fields of `strata.Meta`
(`AppendJSON`, `Ptr`, `Value`, `Model`, `New`, `Copy`, `NewN`). A minor
release may change it together with the generator, so run `golara gen
models` again after every framework upgrade.

### Fixed

- Strata models that implement `strata.BroadcastsEvents` never broadcast:
  nothing delivered their events. The application now sends them through
  its broadcast manager, and the broadcasting docs cover model events.
- `redis.ConnectionConfig.MaxRetries` set in code was ignored; only a
  parsed `max_retries` applied. The field now means the same in both
  cases: 0 keeps the client's default and a negative value disables
  retries. A configured `max_retries` of 0 still disables them (it parses
  to -1).
- `http.DefaultMaxBodyBytes` and `DefaultMaxMemory` were variables read
  on every request, so changing them while serving was a data race. They
  are constants now; change the process default with
  `http.SetDefaultMaxBodyBytes` and `http.SetDefaultMaxMemory`, which are
  safe at any time. Replace an assignment with the setter.
- `image.Image.String()` is removed: printing an image with `%v`, a
  logger or a template ran the whole pipeline, including the download of
  a `FromURL` image, and hid its error. Call `ToDataURI(ctx)`.
- `str.CreateUUIDsUsingSequence`, `CreateULIDsUsingSequence` and
  `CreateRandomStringsUsingSequence` could hand the same entry to two
  concurrent callers, and with a `whenMissing` function never moved past
  a gap in the sequence.
- Error messages of `bus`, `mail` and `notify` named the removed `Use`
  functions; they name `SetDefault`.
- Docs: `query.Scan` and `ScanOne` need a `ScanRecord` method you write
  (the docs said `golara gen models` writes it); the package examples of
  `strata` and `strata/factory` now compile; and doc comments no longer
  name removed or missing functions.

### Changed

- `strata.WasRecentlyCreated` also reads a model held as an interface
  (`any`), and is false for a nil pointer or a value that is not a model.

One rule for package defaults: every `SetDefault` returns the previous
value (`auth`, `gate`, `broadcast`, `bus`, `events`, `filesystem`, `image`,
`log`, `mail`, `notify`, `translation` and `vite` returned nothing before).
Code that ignores the result is unaffected.

Renamed for consistency:

- The hooks that install something are `Set…`, not `Use…`:
  `gate.Gate.SetEvents`, `bus.Dispatcher.SetBatchRepository`,
  `concurrency.SetDeferrer`, `errors.Handler.SetRateLimiter`,
  `events.SetAfterCommit`, `events.Dispatcher.SetQueue` and `SetBroadcast`,
  `queue.SetAfterCommit` and `SetModels`, `queue/middleware.SetRedis`,
  `image.Manager.SetDisks`, `mail.SetMarkdownExtensions`, and katana's
  `SetURLs`, `SetConfig`, `SetAuth`, `SetEnvironment` and `SetResolver`.
  The builder methods and options that keep `Use…` are unchanged
  (`UseIndex`, `UseWriteConnection`, `UseCurrent`, `foundation.UseBasePath`
  and the other path options, `pagination.UseTailwind`/`UseBootstrap…`,
  `number.UseLocale`/`UseCurrency`, `CacheMutex.UseStore`,
  `Schedule.UseCache`, `vite.UseCSPNonce`).
- `IsNotFilled` is `Blank` and `AnyFilled` is `FilledAny` on
  `fluent.Fluent`, `katana.Attributes` and `console.Input`, as on
  `http.Ctx`.
- `katana.Js` is `katana.JSFrom`; the `Jser` interface is `JSer` and its
  method `ToJS`.
- `resource.SetMaxRelationshipDepth(n)` sets the depth and
  `resource.MaxRelationshipDepth()` reads it (they were
  `MaxRelationshipDepth(n)` and `RelationshipDepth()`).
- `resource.ForceWrapping` is `resource.ForceWrap`, as the method is.
- `vite.FromContext` is `vite.From`.

Test fakes share one shape, `Fake(t, target, opts...)`, where a nil
target is the package default:

- `mail.Fake(t, nil)` and `notify.Fake(t, nil)` replace `NewFake(t)`.
- `events.Only` and `events.Except` are `events.FakeOnly` and
  `events.FakeExcept`, as in `bus` and `queue`.
- `queue.Fake(t, nil)` fails the test with a message instead of
  panicking (the package has no default manager).
- `vite.Fake(t)` installs the fake as the default until the test ends;
  the constructor that only returns one is `vite.NewFake()`.
- New `filesystem.Fake(t, m, name, cfg...)` fakes a disk until the test
  ends, then restores it and removes the fake's directory.
  `Manager.Fake` is unchanged.
- `bus.TB`, `errors.TB`, `events.TB`, `mail.TB`, `notify.TB` and
  `queue.TB` are aliases of `support.TB`.

Options are named `With…`:

- `translation`: `WithFallback`, `WithMissingKeyHandler`,
  `WithLocaleResolver` and `WithLoadErrorHandler` (they were `Fallback`,
  `HandleMissingKeysUsing`, `DetermineLocalesUsing` and `OnLoadError`;
  the `Translator` methods keep their names).
- `broadcast.ReportTo` is `broadcast.WithReporter`.
- `schedule.WithEvents(func)` is `schedule.WithEventsResolver(func)`.
- `queue.WithClock` takes a `chrono.Clock`, as `log` and `schedule` do.

`factory.Factory.AfterMaking` takes `func(ctx, m) error`, as
`AfterCreating` does; an error stops `Make` or `Create`.

Exported fields and getters that exposed state:

- `client.Batch`: `TotalRequests`, `PendingRequests` and `FailedRequests`
  are methods, not writable fields.
- `filesystem.Adapter.Config()` and `Manager.DiskConfig(name)` return
  copies.
- `fluent.Fluent`: `All()`, `ToArray()` and `Array()` return copies;
  `Attributes()` is the one accessor that returns the underlying map.
- `schema.ColumnDefinition`: the fields `UseCurrentOnUpd` and
  `IndexFlagValue` are `UseCurrentOnUpdateValue` and `IndexFlag`.
  `query.Clauses`: `HasUnionLim` and `HasUnionOff` are `HasUnionLimit`
  and `HasUnionOffset`. Only a custom grammar reads these.

Signatures that could not grow after 1.0:

- `pagination.NewLengthAware`, `NewSimple` and `NewCursorPaginator` take
  `ctx` as their first argument; `Options.Context` is removed.
- Bare `true`/`false` arguments are replaced:
  - `migrate.Migrator.Reset(ctx, migrate.ResetOptions{Paths, Pretend})`.
  - `migrate.Creator.Create(name, dir, migrate.CreateOptions{Table, Create})`.
  - `database.Manager.AddConnection(cfg)` refuses a name that is already
    resolved and `ReplaceConnection(cfg)` replaces it;
    `ConnectUsing(name, raw, database.Replace())`.
  - `session.Store.Regenerate()` and `Migrate()` keep the old record;
    `RegenerateAndDestroy()` and `MigrateAndDestroy()` remove it. The
    `http.Session` interface changes with them.
  - `schedule.Schedule.RunDue(ctx, io, schedule.RunDueOptions{Whisper})`.
  - `middleware.ValidateSignature(v, opts...)` takes
    `routing.SignatureOption`s (`routing.Relative()`, `routing.Ignore`).
  - `middleware.HostPattern(appURL)` and
    `HostPatternWithSubdomains(appURL)`.
  - `contrib/pusher`: `New(client, pusher.JSONP())`.
- `mail.Matching(f, queued *bool, ...)` is replaced by `mail.Sent[T](f,
  pred...)` and `mail.Queued[T](f, pred...)`.

Exported package variables that any code could reassign or modify for the
whole process are now functions. Add `()` to each use:

- Slices and maps, now returning a copy: `routing.DefaultPriority()`,
  `errors.DefaultDontFlash()`, `middleware.DefaultTrimExcept()`,
  `console.GlobalOptions()`, `gate.DefaultResourceAbilities()`,
  `cachesession.Drivers()`, `mail.DefaultComponentPaths()`.
- Values: `filesystem.DefaultPermissions()`, `chrono.System()`,
  `translation.DefaultLang()`, `migrate.Default()`.
- Options: `container.Lazy()` and `container.IfMissing()`.
- `queue.Restartable` and `queue.Pausable` were `atomic.Bool` variables.
  Read them with `queue.Restartable()` and `queue.Pausable()`, and change
  them with `queue.SetRestartable(on)` and `queue.SetPausable(on)`, which
  return the previous setting.

### Removed

- `auth/gate`, `broadcast`, `bus`, `events`, `filesystem`, `mail`,
  `notify`: `Use` (use `SetDefault`).
- `support`: `Option[T]` with `Some`, `None`, `OptionOf`, `FromPtr` and
  `MapOption` (return `(T, bool)`), and `Once` and `OnceErr` (use
  `sync.OnceValue` and `sync.OnceValues`; `Memo` stays).
- `inflector`: `UseLanguage` and `ErrUnsupportedLanguage`. Only English
  was ever accepted, so the call did nothing.
- `strata`: `RelSelect(rel, cols...)` (use `rel.With().Select(cols...)`).
- `query`: `Builder.RawBindings()`, whose array return type would change
  with every new binding type (use `BindingsOf(t)`).
- `str`: `ParseCallback` (it parsed PHP's `Class@method`) and
  `StudlyNormalize`, with their `Stringable` methods.
- `number`: `WithLocale` and `WithCurrency`, which swapped the
  process-wide default while a function ran. Pass the `Locale` or `In`
  option to the call instead.
- `messagebag`: `ViewErrorBag` and `NewViewErrorBag`. Named error bags
  are `middleware.ErrorBags`.
- Helpers that only their own package used are no longer exported:
  - `database/schema`: `QuoteString`, `QuoteStrings`, `EscapeString`,
    `PrefixArray`, `Unsupported`, `AddModifiers`, `CompareVersions`,
    `VersionLess`, `NewSQLiteState` and the types `SQLiteState`,
    `MySQLSchemaState`, `PostgresSchemaState` and `SQLiteSchemaState`.
  - `database/query`: `QuoteString`, `WrapSegments`,
    `RemoveLeadingBoolean`, `WrapJSONPath`, `CleanBindings`, `MapRow`.
  - `contrib/sqlserver`: `QuoteString`, `QuoteStrings`, `Placeholders`.
  - `broadcast`: `Render`, `NewJob`, `Payload`, `EventName`,
    `MatchesPattern`, `Names`, `WriteResponse`, `AuthUser`.
  - `redis`: `ParseConnectionConfig`, `ParseClusterConfig`, `HasHashTag`.
  - `crypt`: `PHPSerializeString`, `PHPUnserializeString`.
  - `database/seed`: `FormatMillis`, `NameOf`.
  - `view`: `Normalize`, `HasComposers`.
  - `auth.NormalizeID`, `notify.TypeName`, `katana.ParentPlaceholder`,
    `middleware.ParseSize`, `broadcast.IsBroadcast`, and the interface
    names `katana.Lener` and `dbsession.RequestInfo` (values with those
    methods still work).
- Plumbing between framework packages moved to internal packages:
  `session.Hooks`, `WithHooks`, `HooksFrom`, `ApplyStart` and
  `ApplySaved` (the test client's session hooks), `http.ViewErrorsKey`
  and `http.ViewErrors`, and `middleware.ParseErrorBags`. Read the shared
  error bags with `middleware.Errors(c)` or `c.ErrorBag(name)`.
- `strata`: the `StrataState()` method, which every model had through
  the embedded `Model`, and the `State` type with its `Exists`,
  `WasRecentlyCreated` and `Changes` methods. Use `strata.Exists(m)`,
  `strata.WasRecentlyCreated(m)` and `strata.Changes(m)`.
  `Meta.State` is replaced by `Meta.Model`, which generated code sets.
- `queue`: the plumbing only the bus used, now reached through an
  internal package: `WithPayloadEdit`, `ApplyPayloadEdit`, `Emit`,
  `JobHooks`, `UniqueLock`, `WithUniqueLock`, `SameJob`, and the
  `Manager` methods `UseJobHooks`, `JobHooks`, `EncodeCommand`,
  `DecodeCommand`, `AcquireUniqueLock` and `ReleaseUniqueLock`.
  `Manager.Report` stays: job middleware uses it.
- The framework's own generated views are internal packages now:
  `mail/views`, `notify/views` and `pagination/views`. Applications
  render and override them by view name (`mail::message`,
  `pagination::tailwind`, `components.mail.html.button`), as before.
  `mail.App` names the type `mail.ManagerApp` and `MarkdownOptions.App`
  take; `pagination.PageURL` and `pagination.Element` are unchanged.
- The code generators are internal packages now; run them through the
  `golara` command (`golara gen ...`, `golara make:...`), as before.
  Moved under `internal/`: `katana/compiler`, `katana/convert`,
  `foundation/scaffold`, and the `gen` packages of `container`,
  `auth/gate`, `events`, `validation`, `jsonschema` and
  `database/strata`. `database/strata/genapi`, which generated models
  import, stays public.
- `mail`, `notify`: `FakeOn` (use `Fake`).
- `queue`: `JobReleasedAfterException` (use `JobReleasedAfterError`).
- `foundation`: `BasePath` (use `UseBasePath`), `Middleware.Web` and
  `Middleware.API` (use `WebAppend`/`WebPrepend` and
  `APIAppend`/`APIPrepend`).
- `http`: `Ctx.QueryValue`, `AnyFilled`, `IsNotFilled`, `SessionValue`,
  `OldInput`, `Bind` and `WantsJSON` (use `LookupQuery`, `FilledAny`,
  `Blank`, `LookupSession`, `LookupOld`, `BindJSON` and `ErrorWantsJSON`).
- `routing`: `Bind` (use `RegisterBinding`), the `Name` group option (use
  `As`), `Is` and `CurrentRouteName` (use `c.RouteIs` and
  `c.Route().Name()`), `Route.WhereUuid`/`WhereUlid` (use
  `WhereUUID`/`WhereULID`), `Router.Redirect`/`PermanentRedirect` (use
  `RedirectRoute`/`PermanentRedirectRoute`), `URLGenerator.GetDefaults`
  (use `DefaultValues`), and the `HasValidSignature*`,
  `HasCorrectSignature*` and `SignatureHasNotExpired` methods (use
  `VerifySignature` with `Relative`, `Ignore` or `IgnoreFunc`).
- `routing`: `ResourceOption` and the option functions `Only`, `Except`,
  `Names`, `Parameters`, `Shallow`, `Creatable` and `Destroyable`. Call
  the methods of the `PendingResource` that `Resource` returns:
  `r.Resource("photos", c).Only("index", "show")`. `Resources` and
  `APIResources` now return the registered resources in name order, to
  configure each one.
- `strata`: `FreshModels`, `QueueableIDs`, `MarshalJSONSlice` and `ToMaps`
  (use `FreshMany`, `QueueableIDMany`, `MarshalJSONMany` and
  `ToMapMany`); `AssociateMorph`, `DissociateMorph` and `MorphQuery` (use
  the `Rel` forms); `GetDirty`, `GetOriginal` and `GetChanges` (use
  `Dirty`, `Original` and `Changes`); `RelMorphWith`,
  `RelMorphConstrain`, `RelMorphWithCount` and the `MorphWith`,
  `MorphConstrain` and `MorphWithCount` methods (use `RelMorph` with a
  `MorphTypes`); `AppendJSONString`, `AppendJSONTime`, `AppendJSONBytes`,
  `AppendJSONFloat` and `AppendJSONValue` (generated code uses `genapi`).
- `validation`: `RuleFunc` (use `StringRuleFunc`), `Result.Errors` and
  `Error.Errors` (use `Bag` and `Messages`), `WithMessagesError` (use
  `NewError`), `AuthorizerErr` (use `Authorizer`),
  `PassedValidationHook`/`FailedValidationHook` (use
  `PassedValidator`/`FailedValidator`) and `SetResolver` (use
  `SetDNSResolver`).

## v0.10.1 (2026-12-12)

### Fixed

- On Windows, a nil pointer used as a relation key (a nil
  `driver.Valuer`) or a nil model passed to an API resource could abort
  the process with "exception dispatched below goroutine stack bottom".
  Both were handled by calling a method on the nil pointer and recovering
  the panic, but a nil dereference is a hardware fault, which Windows
  handles on the goroutine's stack. Strata and `http/resource` now check
  for nil first. This was also the cause of the intermittent Windows CI
  crash in the `database/strata` tests.

## v0.10.0 (2026-12-12)

The API changes accepted in the review before 1.0. Renamed identifiers keep
a deprecated alias until 1.0 where Go allows one.

### Changed (breaking)

- `foundation.Provider.Register` takes the context the application is
  created with: `Register(ctx context.Context, app *foundation.App) error`.
  `App.Register(ctx, p)` and `ProviderFunc` change the same way. Add a
  `ctx context.Context` parameter to your providers'
  `Register` methods (in a new app, `app/providers/app_service_provider.go`).
- `App.Booting` returns an error, `ErrBooted`, once the application has
  booted.
- `foundation.Version` is renamed `VersionOverride`. Builds that set it with
  `-ldflags "-X ...foundation.Version=..."` must use
  `foundation.VersionOverride`. Code that shows the version calls
  `foundation.FrameworkVersion()`.
- The `foundation.ShutdownTimeout` variable is removed. Use
  `Builder.WithShutdownTimeout(d)`; the default is now 10 seconds for
  console commands as well as `Serve`.
- `foundation.DeferAlways` is a function: write `DeferAlways()`.
- Kernel internals are unexported: `foundation.SetDefault`,
  `App.SetRunningInConsole`, `Builder.InConsole`, `App.WithDeferred`,
  `App.Flush` and `Deferred`. To drop a named deferred callback, call
  `App.ForgetDeferred(ctx, name)`.
- Request plumbing is no longer exported by `http`: `AcquireCtx`,
  `ReleaseCtx`, `Finish`, `RunAfterResponse` and `Ctx.AddParam`,
  `ResetParams`, `SetRoute`, `SetSession`, `SetTrustedProxy`,
  `SetCookieEncoder` and `SetCookieDecoder`. The router, middleware and
  kernel reach them internally. Tests that built a `Ctx` by hand use
  `httptest.NewCtx(t, w, r, opts...)` from `http/httptest`, with
  `httptest.WithParam` and `httptest.WithSession`.
- `katana.Request` (implemented by `*http.Ctx`) names its methods
  `LookupSession` and `LookupOld`. Only custom implementations, such as
  test fakes, need renaming.
- `middleware.SignatureChecker` has one method,
  `VerifySignature(c, opts...) error`, which `*routing.URLGenerator`
  implements. Custom checkers must implement it instead of
  `HasValidSignature`.
- An expired signed URL fails with the new `routing.ErrSignatureExpired`
  instead of `routing.ErrInvalidSignature`. Both render as the same 403;
  code that matched expired URLs with `errors.Is(err,
  routing.ErrInvalidSignature)` must also check `ErrSignatureExpired`.
- `routing.WithErrorHandler` and `Router.SetErrorHandler` take an
  `http.ErrorWriter`. Function literals and functions keep working; only a
  variable declared with the plain func type needs a conversion.
- `strata.NotFoundError` is no longer generic: write `*strata.NotFoundError`
  instead of `*strata.NotFoundError[*Post]` with `errors.As`.
- `strata.Q` loses `Skip`, `Take` and `WithoutGlobalScope`: use `Offset`,
  `Limit` and `WithoutGlobalScopes(names...)`. `UseWritePDO` is renamed
  `UseWriteConnection`. These are not kept as aliases because every method
  of `Q` is compiled once per model.
- `State.Exists`, `WasRecentlyCreated` and `Changes` are methods instead
  of fields; the runtime owns the state. `strata.Exists(m)`,
  `WasRecentlyCreated(m)` and `Changes(m)` are unchanged.
- `strata.Prune[T](ctx, chunk, progress)` takes a `strata.PruneOptions`
  (`Chunk`, `Progress`), and `PrunableModel.Prune` likewise.
- `Q.IncrementOrCreate(ctx, attrs, column, def, step, extra)` takes
  `attrs` and a `strata.IncrementOptions` (`Column`, `Default`, `Step`,
  `Extra`); the zero value increments `count` by 1.
- `Q.WithTrashed` takes no argument: use `WithoutTrashed` for
  `WithTrashed(false)`. `WithAttributes(attrs, false)` is
  `WithPendingAttributes(attrs)`.
- `Meta.KeyType` is a `strata.KeyKind` and `Meta.UniqueIDs` a
  `strata.UniqueIDKind`; `ModelBroadcast.Event` is a `strata.Event`;
  `WithAggregate`, `LoadAggregate` and `LoadAggregateMany` take a
  `strata.AggregateFunc` (`AggSum`, `AggAvg`, ...). String literals still
  compile; string variables need a conversion.
- Generated model code calls `database/strata/genapi` for its JSON
  helpers and names the key and unique-ID constants. Run
  `golara gen models` to regenerate; code generated by v0.9 still compiles.
- `validation.Authorizer` is the error form, `Authorize(c) error`; return
  `validation.ErrUnauthorized` for the default 403. A `bool` Authorize
  method still works until 1.0 (deprecated), so no request is left
  unauthorized by the change. `golara make:request` writes the error form.
- `validation.SetUncompromisedVerifier` returns the previous verifier,
  like `SetPresenceVerifier`.
- The engine's registry and helpers are internal: `Register`, `RuleDef`,
  `LookupRule`, `NormalizeRuleName`, `CompilePCRE`, `CountExisting`,
  `CountUnique`, `QueryColumn`, `UniqueID`, `ParseTable` and `FormatDate`.
  Register custom rules with `Extend`, `ExtendImplicit` and
  `RegisterReplacer`.
- `mail.Fake` and `notify.Fake` are now functions, `Fake(t, manager)`,
  like `bus.Fake`, `events.Fake` and `queue.Fake`. The fake types are
  renamed `mail.MailFake` and `notify.NotificationFake`; change
  `*mail.Fake` to `*mail.MailFake` and `*notify.Fake` to
  `*notify.NotificationFake` where a test names the type. `NewFake(t)`
  (the default manager) is unchanged.

### Deprecated

- `foundation.BasePath`: use `foundation.UseBasePath`.
- `Middleware.Web` and `Middleware.API`: use `WebAppend`, `WebPrepend`,
  `APIAppend` and `APIPrepend`.
- `http`: `Ctx.QueryValue`, `SessionValue` and `OldInput`: use
  `LookupQuery`, `LookupSession` and `LookupOld` (or `Old` for a value with
  a default). `Ctx.AnyFilled` and `IsNotFilled`: use `FilledAny` and
  `Blank`. `http.Bind`: use `http.BindJSON`. `http.WantsJSON(c, err)`: use
  `http.ErrorWantsJSON`, which no longer reads like `Ctx.WantsJSON()`.
- `routing`: the resource option functions (`routing.Only`, `Except`,
  `Names`, `Parameters`, `Shallow`, `Creatable`, `Destroyable`) and the
  `ResourceOption` parameters of `Resource`, `APIResource`, `Resources`,
  `Singleton` and the rest: call the same methods on the returned
  resource, as in `r.Resource("photos", c).Only("index", "show")`.
- `routing.Is` and `routing.CurrentRouteName`: use `c.RouteIs(...)` and
  `c.Route().Name()`.
- `routing.Name` (group option): use `routing.As`, like `Route.As`.
- `routing.Bind`: use `routing.RegisterBinding`.
- `URLGenerator.HasValidSignature`, `HasValidSignatureFunc`,
  `HasCorrectSignature`, `HasCorrectSignatureFunc` and
  `SignatureHasNotExpired`: use `VerifySignature(c, opts...)`, which
  returns why a URL failed, with `routing.Relative()`,
  `routing.Ignore(...)` and `routing.IgnoreFunc(fn)`.
- `URLGenerator.GetDefaults`: use `DefaultValues`.
- `Route.WhereUuid` and `WhereUlid`: use `WhereUUID` and `WhereULID`.
- `Router.Redirect` and `PermanentRedirect`: use `RedirectRoute` and
  `PermanentRedirectRoute`; `routing.Redirect(c)` builds a redirect
  response.
- `strata.ToMaps`, `MarshalJSONSlice`, `FreshModels` and `QueueableIDs`:
  use `ToMapMany`, `MarshalJSONMany`, `FreshMany` and `QueueableIDMany`.
- `strata.AssociateMorph`, `DissociateMorph` and `MorphQuery`: use
  `RelAssociateMorph`, `RelDissociateMorph` and `RelMorphQuery`.
- `strata.RelMorphWith`, `RelMorphConstrain`, `RelMorphWithCount` and the
  `MorphEagerLoad` methods `MorphWith`, `MorphConstrain` and
  `MorphWithCount`: use `strata.RelMorph(rel, strata.MorphTypes{With:
  ..., Constrain: ..., Count: ...})`.
- `strata.GetChanges`, `GetDirty` and `GetOriginal`: use `Changes`,
  `Dirty` and `Original`.
- `strata.AppendJSONString`, `AppendJSONTime`, `AppendJSONBytes`,
  `AppendJSONFloat` and `AppendJSONValue`: generated code now calls
  `database/strata/genapi`.
- `validation.AuthorizerErr`: use `Authorizer`. `PassedValidationHook`
  and `FailedValidationHook`: use `PassedValidator` and `FailedValidator`.
- `validation.RuleFunc`: use `StringRuleFunc` (unlike `RuleFn`, a
  closure used as a rule value).
- `Result.Errors()` (a bag) and `Error.Errors()` (a map): use `Bag()` and
  `Messages()`, which both types now have.
- `validation.SetResolver`: use `SetDNSResolver`.
- `validation.WithMessagesError`: use `validation.NewError`.
- `Use` in `auth/gate`, `broadcast`, `bus`, `events`, `filesystem`, `mail`
  and `notify`: use `SetDefault`, as in `log`, `database`, `translation`
  and `log/slog`.
- `mail.FakeOn` and `notify.FakeOn`: use `mail.Fake` and `notify.Fake`.
- `queue.JobReleasedAfterException`: use `JobReleasedAfterError`. The old
  name is an alias, so existing listeners still receive the event.

### Added

- `Builder.WithShutdownTimeout`, `App.ForgetDeferred`,
  `foundation.UseBasePath`, `Middleware.WebAppend`/`WebPrepend`/
  `APIAppend`/`APIPrepend`.
- `Builder.WithBindings`, `WithConfig`, `WithExceptions`, `WithSchedule`,
  `Booting` and `Booted` accept several hooks, and `ProhibitSeeding` and
  `ProhibitSchemaDump` can be called without an argument, like the other
  `Prohibit*` functions.
- `http`: `Ctx.Request()` and `Ctx.Response()` (the `R` and `W` fields),
  `http.NewCookie(name, value, minutes)` with the source framework's
  defaults, and `httptest.NewCtx` for unit tests of handlers.
- `routing`: `URL.VerifySignature`, so a handler can check a signed URL
  with `routing.URLFor(c).VerifySignature()`.
- `validation`: the four shapes of a form request's `Rules` method are
  named interfaces, `RulesProvider`, `RuleListProvider`,
  `RequestRulesProvider` and `RequestRuleListProvider`, so a request can be
  checked at compile time with `var _ validation.RulesProvider =
  (*StorePostRequest)(nil)`.
- `support/str`: context-scoped generators. `WithUUIDs`, `WithULIDs` and
  `WithRandomStrings` put a factory in a context; `UUIDFor`, `UUID7For`,
  `OrderedUUIDFor`, `ULIDFor` and `RandomFor` use it. Model unique IDs,
  queued job UUIDs, batch IDs and notification IDs follow the context.
- `testing`: `App.FreezeUUIDs` and `App.FreezeULIDs` freeze those IDs on
  one test's contexts, so tests that use them can call `t.Parallel()`.
- `CONTRIBUTING.md` states the API rules the review settled: an options
  struct for data and functional options for behaviour, `SetDefault` and
  `Default` for package defaults, `Fake(t, target, opts...)` for fakes,
  and context-scoped hooks for tests.

### Fixed

- The web starter's welcome page showed "Golara vv0.9.1": the template
  printed a "v" before the version, which already starts with one. In an
  application created with v0.9.1, change `Golara v{{ version() }}` to
  `Golara {{ version() }}` in `resources/views/welcome.katana.html`.

## v0.9.1 (2026-12-12)

### Fixed

- Applications created by `golara new` showed an empty framework version
  (the API starter's `/` route and the web starter's welcome page). They
  read `foundation.Version`, which is only the `-ldflags` override. The
  new `foundation.FrameworkVersion()` returns the version as
  `App.Version()` does, and the starter templates use it. In an
  application created with v0.9.0, replace `foundation.Version` with
  `foundation.FrameworkVersion()` in `routes/web.go` (API starter) or
  `resources/views/views.go` (web starter).

## v0.9.0 (2026-12-12)

The first tagged release: a release candidate for 1.0. The API may still
change before 1.0, which freezes it.

### Included

- **Core:** the type-keyed container, providers, config and `.env`
  loading, `log/slog` logging, the console, maintenance mode.
- **HTTP:** the radix router (named and signed routes, model binding,
  resource controllers), middleware, sessions, CSRF, encrypted cookies,
  CORS, rate limiting, API resources, pagination, Vite and the HTTP client.
- **Validation:** compiled rule sets, typed form requests, rules from
  struct tags.
- **Database:** query and schema builders for PostgreSQL, MySQL, MariaDB,
  SQLite and SQL Server; migrations, seeders, read/write connections and
  transactions in `context.Context`.
- **Strata ORM:** generic queries (`strata.Query[*Post]`), generated
  scanners, relations including polymorphic and pivot relations, eager
  loading, casts, soft deletes, observers and factories.
- **Katana:** templates compiled to Go at build time, components,
  layouts, fragments and a converter from the source framework's syntax.
- **Async:** queues (database, Redis, SQS, Beanstalkd), failed-job
  stores, events, the job bus with chains and batches, the scheduler,
  process and concurrency helpers.
- **Services:** cache, Redis, filesystem disks, images, mail,
  notifications, broadcasting, auth with gates and policies, hashing and
  encryption compatible with PHP, translation, JSON Schema.
- **Testing:** the `testing` package (`gtest`) with in-process HTTP
  tests, fluent assertions, time travel and fakes.
- **CLI:** `golara new` (web, `--api`, `--auth`), code generation,
  `make:*` generators, `serve --watch` and the application commands.
- **Docs:** 51 pages including a migration guide.

### Changed since the repository was published

- Strata model type arguments are pointers: `strata.Query[*Post]`,
  `Relation[*User, *Post]`, factories returning `*Post`, many-relation
  fields `[]*Post`. Builds with many models are about ten times cheaper
  (100 models: 213 s / 16.7 GB before, about 22 s / 2.4 GB now), and a CI
  check keeps them so.
- Rarely used query and relation methods became functions and `Clause`
  values for `q.Apply` (for example `strata.RelToggle`).
- `foundation.Version` defaults to the framework module version from the
  application's build info.

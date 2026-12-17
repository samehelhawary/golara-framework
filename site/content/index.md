# Golara

Golara is a batteries-included Go web framework modelled on Laravel: generics instead of reflection, templates compiled to Go, one fast binary. It keeps Laravel's shape: routing, middleware, controllers, validation, sessions, queues, mail, notifications, an ORM and a template engine. It moves the work that Laravel does at run time with reflection to build time, with generics and generated code.

- **Strata** is the ORM. Models are plain structs. `golara gen models` generates their metadata, so queries never use reflection.
- **Katana** is the template engine. Its syntax follows Laravel's templates, and `golara gen views` compiles templates to Go functions.
- **`golara`** is the command-line tool. It creates applications, runs the generators and serves the app while you work. The commands that need your application (migrations, queues, the scheduler, your own commands) are compiled into your application's binary.

## Quick start

```sh
go install github.com/samehelhawary/golara-framework/cmd/golara@latest
golara new blog --auth=react   # or --auth=katana, vue, svelte, api; plain golara new for none
cd blog
go run ./cmd/app migrate
golara serve --watch           # http://localhost:8000, rebuilt on every change
```

[Installation](getting-started/installation.md) covers the requirements and `golara dock`, which runs the same in Docker.

## What you get

<div class="features">
<a href="basics/routing.html"><strong>Routing and HTTP</strong><span>A zero-allocation router, middleware, sessions, CSRF, rate limiting, on net/http.</span></a>
<a href="strata/models.html"><strong>Strata ORM</strong><span>Typed generic queries, relations, eager loading, factories; generated scanners, no reflection.</span></a>
<a href="basics/views.html"><strong>Katana templates</strong><span>Laravel's template syntax compiled to Go: a template error is a build error.</span></a>
<a href="basics/bridge.html"><strong>Bridge</strong><span>React, Vue or Svelte pages from server-side controllers, rendered on the server when you want.</span></a>
<a href="security/starter-kits.html"><strong>Starter kits</strong><span>Registration, login, password reset and profile as code you own; social login with --social.</span></a>
<a href="deeper/queues.html"><strong>Queues and jobs</strong><span>Database, Redis, SQS and Beanstalkd workers, chains, batches, the scheduler.</span></a>
<a href="deeper/workflows.html"><strong>Durable workflows</strong><span>Steps, sleeps and waits that survive restarts, on the same workers; tested on a fake clock.</span></a>
<a href="deeper/tracing.html"><strong>Tracing</strong><span>OpenTelemetry spans from the request to its queries and the jobs it queued.</span></a>
<a href="deeper/feature-flags.html"><strong>Feature flags</strong><span>Rollouts, A/B variants and kill switches per user or team.</span></a>
<a href="testing/getting-started.html"><strong>Testing</strong><span>An app per test, in-process HTTP, fakes for mail, queues, events and time.</span></a>
<a href="getting-started/dock.html"><strong>golara dock</strong><span>A Docker environment with a database, Redis and Mailpit in one command.</span></a>
<a href="reference/benchmarks.html"><strong>Benchmarks</strong><span>Reproducible comparisons with Laravel, Laravel Go and Goravel.</span></a>
</div>

## Where to start

- Comparing frameworks? [Why Golara](why-golara.md) says where it fits, and where others fit better.
- New to Golara? Read [Installation](getting-started/installation.md), then build a blog in the [tutorial](tutorial.md).
- Coming from Laravel? The [migration guide](migration-guide.md) maps its concepts to Golara's.
- Looking for one topic? Use the sidebar.

## Design in one paragraph

An application is configured once and then booted. Boot loads `.env`, builds the configuration, registers and boots the service providers, and seals the dependency container. After that, nothing is rebuilt per request: routes are compiled into a tree, middleware into one handler per route, templates into Go functions. Handlers have the signature `func(c *http.Ctx) error`; an error returned by a handler is reported and rendered by one central error handler. Everything that takes a `context.Context` accepts the request's `*http.Ctx`.

```go
func show(c *http.Ctx) error {
	post, err := strata.FindOrFail[*Post](c, c.Param("post"))
	if err != nil {
		return err // a missing post renders 404
	}
	return c.JSON(200, post)
}

type Post struct {
	strata.IDModel
	Title string
}
```

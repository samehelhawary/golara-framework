# Generators

The `golara` CLI writes code: new files from stubs (`make:*`), and generated Go code from your declarations (`gen *`). Generated files are ordinary Go, committed with your code, so a build needs only `go build`.

## make commands

Run them in the application root. Each writes a file into the conventional directory of a new application, with Laravel's names and options:

| Command | Creates |
|---|---|
| `make:model Post -mfsc -r --policy` | A model, plus migration (`-m`), factory (`-f`), seeder (`-s`), controller (`-c`, resource with `-r`), policy; `-a` for all |
| `make:controller PostController --resource` | A controller (`--api`, `--invokable`, `--model=Post`, `--requests`) |
| `make:migration create_posts_table` | A migration in `database/migrations` |
| `make:request StorePostRequest` | A form request |
| `make:middleware EnsureTokenIsValid` | A middleware |
| `make:policy PostPolicy --model=Post` | A policy (`--guard=admin` for the user model of another guard) |
| `make:event`, `make:listener --event=E` | An event (`--broadcast` for one that is broadcast), a listener |
| `make:job ProcessPodcast` | A queued job (`--sync` for a synchronous one) |
| `make:command SendEmails` | A console command |
| `make:mail`, `make:notification` | A mailable (registered for queueing), a notification |
| `make:cache-table`, `make:features-table`, `make:session-table`, `make:notifications-table`, `make:queue-table`, `make:queue-failed-table`, `make:queue-batches-table` | The migration of a table that a database driver of the framework uses |
| `make:factory`, `make:seeder` | A model factory, a seeder |
| `make:rule Uppercase` | A validation rule |
| `make:provider`, `make:resource`, `make:observer`, `make:scope`, `make:cast`, `make:channel`, `make:enum`, `make:exception`, `make:view`, `make:component`, `make:test`, `make:config`, `make:class`, `make:interface`, `make:trait`, `make:job-middleware` | The other building blocks |

`golara help make:model` lists a command's options. The `make:*-table` commands are also commands of the application binary (`go run ./cmd/app make:session-table`). The binary reads the names of the queue and session tables from the application's configuration; `golara` does not boot the application, so it uses the default names (`jobs`, `failed_jobs`, `job_batches`, `sessions`) and takes `--table=name` for a table the configuration renames.

### Customizing stubs

```sh
golara stub:publish
```

copies the stubs into `stubs/`; the `make` commands use your edited copies.

## gen commands

| Command | Reads | Writes |
|---|---|---|
| `golara gen models [dir]` | `//golara:model` structs | `zz_generated_models.go`: columns, relations, JSON ([Models](strata/models.md)) |
| `golara gen views [dir]` | `*.katana.html` | `zz_<view>.katana.go` per template ([Views](basics/views.md)) |
| `golara gen policies [dir]` | `*Policy` types | `zz_policies.go` with `RegisterPolicies` ([Authorization](security/authorization.md)) |
| `golara gen events [dir]` | Types with `Handle(ctx, E) error` | `zz_events.go` with `RegisterListeners` ([Events](deeper/events.md)) |
| `golara gen rules [dir]` | `validate:` and `each:` struct tags | `zz_generated_rules.go` ([Validation](basics/validation.md#rules-from-struct-tags)) |
| `golara gen di [dir]` | `//golara:inject` and lifetime directives | `wire_gen.go` with `RegisterDI` ([Container](deeper/container.md)) |
| `golara gen schemas [dir]` | `//golara:schema` structs | `zz_schemas.go`, JSON Schemas |

Run a generator again after changing what it reads. `gen views`, `events`, `policies`, `di` and `schemas` take `--check`, which fails when the output is out of date, for CI. `golara serve` regenerates the views itself.

## Generated code and upgrades

The files `golara gen models` writes call into the framework through a small surface that exists only for them: the package `database/strata/genapi` and the accessor fields of `strata.Meta` (`AppendJSON`, `Ptr`, `Value`, `Model`, `New`, `Copy`, `NewN`). That surface is not covered by the compatibility promise of the rest of the API: a minor release may change it together with the generator that writes the calls. The rule for applications is short:

- Do not call that surface from hand-written code. Read a model's description through `strata.MetaOf` and its exported data fields (table, key, columns).
- After upgrading the framework, run `golara gen models` again and commit the result. A generated file from an older release may not compile against a newer one; a regenerated file does.

Everything else that is exported keeps working across 1.x releases.

There is no single command that runs every generator: list them in a `go:generate` line or a Makefile:

```go ignore
//go:generate golara gen models ./app/models
//go:generate golara gen views ./resources/views
```

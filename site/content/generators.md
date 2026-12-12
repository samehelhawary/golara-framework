# Generators

The `golara` CLI writes code: new files from stubs (`make:*`), and generated Go code from your declarations (`gen *`). Generated files are ordinary Go, committed with your code, so a build needs only `go build`.

## make commands

Run them in the application root. Each writes a file into the conventional directory of a new application, with the source framework's names and options:

| Command | Creates |
|---|---|
| `make:model Post -mfsc -r --policy` | A model, plus migration (`-m`), factory (`-f`), seeder (`-s`), controller (`-c`, resource with `-r`), policy; `-a` for all |
| `make:controller PostController --resource` | A controller (`--api`, `--invokable`, `--model=Post`, `--requests`) |
| `make:migration create_posts_table` | A migration in `database/migrations` |
| `make:request StorePostRequest` | A form request |
| `make:middleware EnsureTokenIsValid` | A middleware |
| `make:policy PostPolicy --model=Post` | A policy |
| `make:event`, `make:listener --event=E` | An event, a listener |
| `make:job ProcessPodcast` | A queued job (`--sync` for a synchronous one) |
| `make:command SendEmails` | A console command |
| `make:mail`, `make:notification` | A mailable, a notification |
| `make:factory`, `make:seeder` | A model factory, a seeder |
| `make:rule Uppercase` | A validation rule |
| `make:provider`, `make:resource`, `make:observer`, `make:scope`, `make:cast`, `make:channel`, `make:enum`, `make:exception`, `make:view`, `make:component`, `make:test`, `make:config`, `make:class`, `make:interface`, `make:trait`, `make:job-middleware` | The other building blocks |

`golara help make:model` lists a command's options. The application binary has its own `make:*-table` commands (`go run ./cmd/app make:session-table`, `make:cache-table`, `make:queue-table`), which need the application's configuration.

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

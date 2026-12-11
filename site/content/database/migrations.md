# Migrations

Migrations are Go code compiled into the binary. Each registers itself from an `init` function, with a name that follows the source framework's file naming, so the order and the `migrations` table stay compatible.

```sh
golara make:migration create_posts_table
```

```go
func init() {
	migrate.Register("2026_12_09_000000_create_posts_table",
		func(ctx context.Context, s *schema.Builder) error {
			return s.Create(ctx, "posts", func(t *schema.Blueprint) {
				t.ID()
				t.ForeignID("user_id").Constrained().CascadeOnDelete()
				t.String("title")
				t.Text("body")
				t.Timestamps()
			})
		},
		func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists(ctx, "posts")
		})
}
```

The application imports its migrations package for these side effects (`import _ "example.com/blog/database/migrations"`). SQL files work too: `migrate.RegisterSQL`, or `migrate.FS` for a directory of `<name>.up.sql` / `<name>.down.sql` files.

## Running migrations

```sh
go run ./cmd/app migrate
go run ./cmd/app migrate:status
go run ./cmd/app migrate:rollback
go run ./cmd/app migrate:fresh --seed
```

In production `migrate` asks for confirmation unless `--force` is given.

## Columns

The blueprint has the source framework's column types and modifiers: `ID`, `String`, `Text`, `Integer`, `BigInteger`, `Boolean`, `Decimal`, `Date`, `DateTime`, `Timestamp`, `Timestamps`, `SoftDeletes`, `JSON`, `UUID`, `ForeignID`, `Enum`, and modifiers such as `Nullable()`, `Default(v)`, `Unique()`, `Index()`. Indexes and foreign keys: `t.Index(...)`, `t.Unique(...)`, `t.Foreign("user_id").References("id").On("users")`.

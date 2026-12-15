---
name: add-a-model-and-migration
description: Add a database table and its Strata model, with a factory for tests. Use when a feature needs to store new data.
---

# Add a model and its migration

1. Generate the files: `golara make:model Post -mf` writes `app/models/post.go`, a migration in `database/migrations` and `database/factories/post_factory.go`. Add `-c` for a controller and `--policy` for a policy.
2. Describe the table in the migration's up function, and drop it in the down function:

   ```go
   return s.Create(ctx, "posts", func(t *schema.Blueprint) {
   	t.ID()
   	t.ForeignID("user_id").Constrained().CascadeOnDelete()
   	t.String("title")
   	t.Text("body")
   	t.Timestamps()
   })
   ```

3. Give the model a field per column. `db` names the column, `fillable` allows mass assignment, and `rel` declares a relationship:

   ```go
   //golara:model
   type Post struct {
   	strata.IDModel
   	UserID int64  `db:"user_id"`
   	Title  string `db:"title" fillable:""`
   	Body   string `db:"body" fillable:""`
   	User   *User  `rel:"belongsTo"`
   }
   ```

4. Run `golara gen models app/models`, then `go run ./cmd/app migrate`.
5. Fill in the factory, so tests can create rows: `factories.PostFactory.CreateOne(ctx)`.
6. `go build ./...` and `go test ./...`.

Query with `strata.Query[*models.Post](ctx)`; save with `strata.Save(ctx, post)` and delete with `strata.Delete(ctx, post)`.

Read more: `golara docs database/migrations`, `golara docs strata/models`, `golara docs strata/relationships`, `golara docs strata/factories`.

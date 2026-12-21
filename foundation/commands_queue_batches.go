package foundation

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/database/migrate"
)

func batchQueueCommands(a *App) []console.Command {
	return []console.Command{
		&makeQueueBatchesTableCommand{app: a},
		&queuePruneBatchesCommand{app: a},
		&queueRetryBatchCommand{app: a},
	}
}

// batchRepository builds the batch repository from queue.batching: the
// "database" driver stores batches in the source framework's job_batches
// table; the default "memory" driver keeps them in the process, which
// serves the sync, background and deferred connections until the
// application skeleton ships the table (the source defaults to database).
// Drivers registered with bus.ExtendBatches, such as contrib/aws's
// dynamodb, are selected by name.
func (a *App) batchRepository() bus.BatchRepository {
	driver, _ := a.config.String("queue.batching.driver")
	if f, ok := bus.BatchDriver(driver); ok {
		opts, _ := a.config.Map("queue.batching")
		r, err := f(context.Background(), bus.BatchConfig{
			Driver:      driver,
			Application: config.Get[string](a.config, "app.name"),
			Options:     opts,
		})
		if err != nil {
			return bus.BatchRepositoryError{Err: err}
		}
		return r
	}
	switch driver {
	case "database":
		conn := config.Get[string](a.config, "queue.batching.database")
		table := config.Get[string](a.config, "queue.batching.table")
		if table == "" {
			table = "job_batches"
		}
		return bus.NewDatabaseBatchRepository(a.db, conn, table).WithClock(a.clock.Now)
	default:
		return bus.NewMemoryBatchRepository().WithClock(a.clock.Now)
	}
}

// batchesTableStub is the source framework's job_batches migration stub,
// as a Go migration (bus.BatchesColumns builds the same table).
const batchesTableStub = `package migrations

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/database/schema"
)

func init() {
	migrate.Register("{{ migration }}",
		// Run the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.Create(ctx, "{{ table }}", func(t *schema.Blueprint) {
				t.String("id").Primary()
				t.String("name")
				t.Integer("total_jobs")
				t.Integer("pending_jobs")
				t.Integer("failed_jobs")
				t.LongText("failed_job_ids")
				t.MediumText("options").Nullable()
				t.Integer("cancelled_at").Nullable()
				t.Integer("created_at")
				t.Integer("finished_at").Nullable()
			})
		},
		// Reverse the migrations.
		func(ctx context.Context, s *schema.Builder) error {
			return s.DropIfExists(ctx, "{{ table }}")
		},
	)
}
`

// makeQueueBatchesTableCommand is the source framework's
// make:queue-batches-table (alias queue:batches-table).
type makeQueueBatchesTableCommand struct{ app *App }

func (*makeQueueBatchesTableCommand) Signature() string { return "make:queue-batches-table" }

func (*makeQueueBatchesTableCommand) Description() string {
	return "Create a migration for the batches database table"
}

func (*makeQueueBatchesTableCommand) Aliases() []string { return []string{"queue:batches-table"} }

func (c *makeQueueBatchesTableCommand) Handle(_ context.Context, io *console.IO) error {
	table := config.Get[string](c.app.config, "queue.batching.table")
	if table == "" {
		table = "job_batches"
	}
	dir := c.app.DatabasePath("migrations")
	patterns := []string{filepath.Join(dir, "*_*_*_*_create_"+table+"_table.go")}
	if table == "job_batches" {
		patterns = append(patterns, filepath.Join(dir, "0001_01_01_000002_create_jobs_table.go"))
	}
	for _, p := range patterns {
		if matches, _ := filepath.Glob(p); len(matches) > 0 {
			io.Components().Error("Migration already exists.")
			return console.Exit(1)
		}
	}
	stubs, err := os.MkdirTemp("", "golara-batches-stub")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stubs)
	if err := os.WriteFile(filepath.Join(stubs, "migration.create.stub"), []byte(batchesTableStub), 0o600); err != nil {
		return err
	}
	creator := &migrate.Creator{CustomStubPath: stubs, Now: c.app.migrationNow}
	if _, err := creator.Create("create_"+table+"_table", dir, migrate.CreateOptions{Table: table, Create: true}); err != nil {
		return console.Fail("%s", err.Error())
	}
	io.Components().Info("Migration created successfully.")
	return nil
}

// queuePruneBatchesCommand is the source framework's queue:prune-batches.
type queuePruneBatchesCommand struct{ app *App }

func (*queuePruneBatchesCommand) Signature() string {
	return `queue:prune-batches
		{--hours=24 : The number of hours to retain batch data}
		{--unfinished= : The number of hours to retain unfinished batch data }
		{--cancelled= : The number of hours to retain cancelled batch data }`
}

func (*queuePruneBatchesCommand) Description() string {
	return "Prune stale entries from the batches database"
}

func (c *queuePruneBatchesCommand) Handle(ctx context.Context, io *console.IO) error {
	repo, _ := c.app.bus.BatchRepository().(bus.PrunableBatchRepository)
	now := c.app.clock.Now()
	ago := func(hours int) time.Time { return now.Add(-time.Duration(hours) * time.Hour) }
	hours, err := queueIntOption(io, "hours")
	if err != nil {
		return err
	}
	var n int64
	if repo != nil {
		if n, err = repo.Prune(ctx, ago(hours)); err != nil {
			return err
		}
	}
	io.Components().Info(fmt.Sprintf("%d entries deleted.", n))
	for _, o := range []struct {
		name  string
		prune func(context.Context, time.Time) (int64, error)
	}{
		{"unfinished", func(ctx context.Context, t time.Time) (int64, error) { return repo.PruneUnfinished(ctx, t) }},
		{"cancelled", func(ctx context.Context, t time.Time) (int64, error) { return repo.PruneCancelled(ctx, t) }},
	} {
		if io.Option(o.name) == "" {
			continue
		}
		h, err := queueIntOption(io, o.name)
		if err != nil {
			return err
		}
		n = 0
		if repo != nil {
			if n, err = o.prune(ctx, ago(h)); err != nil {
				return err
			}
		}
		io.Components().Info(fmt.Sprintf("%d %s entries deleted.", n, o.name))
	}
	return nil
}

// queueRetryBatchCommand is the source framework's queue:retry-batch: it
// retries the failed jobs of batches through queue:retry.
type queueRetryBatchCommand struct{ app *App }

func (*queueRetryBatchCommand) Signature() string {
	return `queue:retry-batch
		{id?* : The ID of the batch whose failed jobs should be retried}`
}

func (*queueRetryBatchCommand) Description() string { return "Retry the failed jobs for a batch" }

// Isolation isolates runs per set of batch ids.
func (*queueRetryBatchCommand) Isolation() console.Isolation { return console.Isolation{} }

func batchIDs(io *console.IO) []string {
	var ids []string
	for _, id := range io.ArgumentArray("id") {
		if id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

func (c *queueRetryBatchCommand) Handle(ctx context.Context, io *console.IO) error {
	ids := batchIDs(io)
	if len(ids) > 0 {
		io.Components().Info("Pushing failed batch jobs back onto the queue.")
	}
	failed := false
	for _, id := range ids {
		b, err := c.app.bus.FindBatch(ctx, id)
		if err != nil {
			return err
		}
		if b == nil {
			io.Components().Error(fmt.Sprintf("Unable to find a batch with ID [%s].", id))
			failed = true
			continue
		}
		if len(b.FailedJobIDs) == 0 {
			io.Components().Error(fmt.Sprintf("The batch with ID [%s] does not contain any failed jobs.", id))
			failed = true
			continue
		}
		io.Components().Info(fmt.Sprintf("Pushing failed queue jobs of the batch [%s] back onto the queue.", id))
		for _, jobID := range b.FailedJobIDs {
			_ = io.Components().Task(jobID, func() error {
				code, err := io.CallSilently(ctx, "queue:retry", jobID)
				if err != nil {
					return err
				}
				if code != 0 {
					return console.Exit(code)
				}
				return nil
			})
		}
		io.NewLine()
	}
	if failed {
		return console.Exit(1)
	}
	return nil
}

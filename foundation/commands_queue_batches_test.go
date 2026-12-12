package foundation

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/database/schema"
)

// Source: Queue\Console\BatchesTableCommand (make:queue-batches-table,
// alias queue:batches-table).
func TestMakeQueueBatchesTable(t *testing.T) {
	a := consoleApp(t)
	out, code := call(t, a, "make:queue-batches-table")
	if code != 0 {
		t.Fatalf("code = %d\n%s", code, out)
	}
	wantContains(t, out, "Migration created successfully.")
	files, _ := filepath.Glob(filepath.Join(a.DatabasePath("migrations"), "*_create_job_batches_table.go"))
	if len(files) != 1 {
		t.Fatalf("files = %v", files)
	}
	got, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	name := strings.TrimSuffix(filepath.Base(files[0]), ".go")
	want := strings.ReplaceAll(strings.ReplaceAll(batchesTableStub, "{{ migration }}", name), "{{ table }}", "job_batches")
	if string(got) != want {
		t.Errorf("migration =\n%s\nwant\n%s", got, want)
	}
	out, code = call(t, a, "queue:batches-table")
	if code != 1 {
		t.Errorf("second run code = %d", code)
	}
	wantContains(t, out, "Migration already exists.")
}

// The stub's table is the one bus.BatchesColumns builds.
func TestBatchesTableStubMatchesColumns(t *testing.T) {
	bp := &schema.Blueprint{}
	bus.BatchesColumns(bp)
	for _, c := range bp.Columns() {
		if !strings.Contains(batchesTableStub, `("`+c.Name+`")`) {
			t.Errorf("stub lacks column %s", c.Name)
		}
	}
}

// batchesApp is a console app on the memory queue whose batches are in
// the job_batches table of a SQLite database.
func batchesApp(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	db := filepath.Join(dir, "database.sqlite")
	if err := os.WriteFile(db, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	b := Configure(UseBasePath(dir)).WithEnvLookup(lookupOf(map[string]string{
		"DB_DATABASE": db, "QUEUE_BATCHING_DRIVER": "database",
	})).inConsole()
	withMemoryQueue(b)
	app := mustCreate(t, b)
	t.Cleanup(func() { _ = app.DB().Close() })
	conn, err := app.DB().Connection()
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.For(conn).Create(context.Background(), "job_batches", bus.BatchesColumns); err != nil {
		t.Fatal(err)
	}
	return app
}

func TestBatchRepositorySelection(t *testing.T) {
	if _, ok := consoleApp(t).Bus().BatchRepository().(*bus.MemoryBatchRepository); !ok {
		t.Error("the default repository is not the memory one")
	}
	if _, ok := batchesApp(t).Bus().BatchRepository().(*bus.DatabaseBatchRepository); !ok {
		t.Error("queue.batching.driver=database is not the database repository")
	}
}

// Source: PruneBatchesCommandTest::testAllowPruningAllUnfinishedBatches,
// testAllowPruningAllCancelledBatches; RetryBatchCommandTest::testItFailsWhenTheBatchCannotBeFound,
// testItFailsWhenTheBatchHasNoFailedJobs.
func TestQueueBatchCommands(t *testing.T) {
	takeAppJobs()
	app := batchesApp(t)
	ctx := context.Background()
	b, err := app.Bus().Batch(appJob{"fail"}, appJob{"ok"}).AllowFailures().Dispatch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if out, code := call(t, app, "queue:work --stop-when-empty --sleep=0 --tries=1"); code != 0 {
		t.Fatalf("queue:work: %d %s", code, out)
	}
	b, _ = b.Fresh(ctx)
	if b.FailedJobs != 1 || len(b.FailedJobIDs) != 1 {
		t.Fatalf("batch = %+v", b)
	}

	out, code := call(t, app, "queue:retry-batch "+b.ID+" missing")
	if code != 1 {
		t.Errorf("code = %d", code)
	}
	wantContains(t, out, "Pushing failed batch jobs back onto the queue.",
		"Pushing failed queue jobs of the batch ["+b.ID+"] back onto the queue.",
		b.FailedJobIDs[0], "Unable to find a batch with ID [missing].")
	if _, code := call(t, app, "queue:work --stop-when-empty --sleep=0 --tries=1"); code != 0 {
		t.Fatal("queue:work")
	}
	// The retried job ran in its batch, and failed again.
	if b, _ = b.Fresh(ctx); b.FailedJobs != 2 || b.PendingJobs != 1 {
		t.Fatalf("after retry = %+v", b)
	}

	ok, _ := app.Bus().Batch(appJob{"ok"}).Dispatch(ctx)
	call(t, app, "queue:work --stop-when-empty --sleep=0")
	out, code = call(t, app, "queue:retry-batch "+ok.ID)
	if code != 1 || !strings.Contains(out, "does not contain any failed jobs.") {
		t.Errorf("no failed jobs: %d %s", code, out)
	}
	if out, code := call(t, app, "queue:retry-batch"); code != 0 || strings.Contains(out, "Pushing") {
		t.Errorf("no ids: %d %s", code, out)
	}

	if _, err := app.Bus().Batch(appJob{"pending"}).Dispatch(ctx); err != nil {
		t.Fatal(err)
	}
	cancelled, _ := app.Bus().Batch(appJob{"c"}).Dispatch(ctx)
	if err := cancelled.Cancel(ctx, nil); err != nil {
		t.Fatal(err)
	}
	out, code = call(t, app, "queue:prune-batches")
	if code != 0 || !strings.Contains(out, "0 entries deleted.") || strings.Contains(out, "unfinished") {
		t.Errorf("prune: %d %s", code, out)
	}
	out, code = call(t, app, "queue:prune-batches --hours=-1 --unfinished=-1 --cancelled=-1")
	if code != 0 {
		t.Fatalf("prune: %d %s", code, out)
	}
	// The finished and cancelled batches, then the retried one and the
	// pending one.
	wantContains(t, out, "2 entries deleted.", "2 unfinished entries deleted.", "0 cancelled entries deleted.")
	for _, line := range []string{"queue:prune-batches --hours=x", "queue:prune-batches --unfinished=x"} {
		if _, code := call(t, app, line); code == 0 {
			t.Errorf("%s accepted", line)
		}
	}
	takeAppJobs()

	// The memory repository prunes finished batches only.
	mem := consoleApp(t, withMemoryQueue)
	out, code = call(t, mem, "queue:prune-batches --unfinished=1 --cancelled=1")
	if code != 0 {
		t.Fatalf("memory prune: %d %s", code, out)
	}
	wantContains(t, out, "0 entries deleted.", "0 unfinished entries deleted.", "0 cancelled entries deleted.")
}

package foundation

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/queue"
)

// failJobs runs the worker over jobs that fail, so the failed-job store
// holds them.
func failJobs(t *testing.T, app *App, n int) {
	t.Helper()
	texts := make([]string, n)
	for i := range texts {
		texts[i] = "fail"
	}
	pushJobs(t, app, texts...)
	if out, code := call(t, app, "queue:work --stop-when-empty --sleep=0 --tries=1"); code != 0 {
		t.Fatalf("queue:work: %d %s", code, out)
	}
}

func failedIDs(t *testing.T, app *App) []string {
	t.Helper()
	repo, err := app.failedJobRepository()
	if err != nil {
		t.Fatal(err)
	}
	ids, err := repo.IDs(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

// The file store is the default; failed jobs land in storage.
func TestFailedJobsDefaultStore(t *testing.T) {
	takeAppJobs()
	app := consoleApp(t, withMemoryQueue)
	if _, ok := app.Queue().Failer().(*queue.FileFailedJobProvider); !ok {
		t.Fatalf("failer %T", app.Queue().Failer())
	}
	failJobs(t, app, 1)
	if _, err := os.Stat(app.StoragePath("framework", "cache", "failed-jobs.json")); err != nil {
		t.Errorf("no failed-jobs file: %v", err)
	}
	if ids := failedIDs(t, app); len(ids) != 1 {
		t.Errorf("ids %v", ids)
	}
}

// Source: QueueListFailedCommandTest, ListFailedCommandTest
func TestQueueFailedCommand(t *testing.T) {
	takeAppJobs()
	app := consoleApp(t, withMemoryQueue)
	out, code := call(t, app, "queue:failed")
	if code != 0 || !strings.Contains(out, "No failed jobs found.") {
		t.Errorf("empty: %d %s", code, out)
	}
	if out, _ := call(t, app, "queue:failed --json"); strings.TrimSpace(out) != "[]" {
		t.Errorf("empty json %q", out)
	}
	failJobs(t, app, 2)
	id := failedIDs(t, app)[0]
	out, code = call(t, app, "queue:failed")
	if code != 0 {
		t.Fatal(out)
	}
	wantContains(t, out, id, "memory@default", "Foundation.AppJob")
	out, _ = call(t, app, "queue:failed --json --queue=default")
	var rows []map[string]string
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 2 || rows[0]["id"] != id ||
		rows[0]["class"] != "Foundation.AppJob" || rows[0]["connection"] != "memory" || rows[0]["failed_at"] == "" {
		t.Errorf("json %q %v", out, err)
	}
	if out, _ := call(t, app, "queue:failed --queue=other"); !strings.Contains(out, "No failed jobs found.") {
		t.Errorf("other queue: %s", out)
	}
}

// Source: QueueRetryCommandTest
func TestQueueRetryCommand(t *testing.T) {
	takeAppJobs()
	app := consoleApp(t, withMemoryQueue)
	var requested []string
	events.Listen(app.Events(), func(_ context.Context, e queue.JobRetryRequested) error {
		requested = append(requested, e.Job.ID)
		return nil
	})
	out, code := call(t, app, "queue:retry")
	if code != 0 || !strings.Contains(out, "No retryable jobs found.") {
		t.Errorf("no ids: %d %s", code, out)
	}
	failJobs(t, app, 3)
	ids := failedIDs(t, app)

	out, code = call(t, app, "queue:retry "+ids[0]+" missing-id")
	if code != 0 {
		t.Fatal(out)
	}
	wantContains(t, out, "Pushing failed queue jobs back onto the queue.", ids[0], "Unable to find failed job with ID [missing-id].")
	if got := failedIDs(t, app); len(got) != 2 || len(requested) != 1 || requested[0] != ids[0] {
		t.Errorf("after retry: %v requested %v", got, requested)
	}
	c, _ := app.Queue().Connection("memory")
	if n, _ := c.Size(context.Background(), "default"); n != 1 {
		t.Errorf("queue size %d after retry", n)
	}
	// The retried job runs again with its attempts reset.
	j, err := c.Pop(context.Background(), "default")
	if err != nil || j == nil {
		t.Fatal(err)
	}
	if p, err := j.Payload(); err != nil || p.Attempts != nil && *p.Attempts != 0 {
		t.Errorf("payload %+v %v", p, err)
	}
	_ = j.Delete(context.Background())

	out, _ = call(t, app, "queue:retry --queue=other")
	if !strings.Contains(out, "Unable to find failed jobs for queue [other].") {
		t.Errorf("--queue other: %s", out)
	}
	out, code = call(t, app, "queue:retry --queue=default")
	if code != 0 || len(failedIDs(t, app)) != 0 {
		t.Errorf("--queue: %d %s", code, out)
	}
	failJobs(t, app, 1)
	if out, code := call(t, app, "queue:retry all"); code != 0 || len(failedIDs(t, app)) != 0 {
		t.Errorf("all: %d %s", code, out)
	}

	// A job of a connection that is gone fails the command and stays.
	repo, _ := app.failedJobRepository()
	id, _ := repo.Log(context.Background(), "gone", "default", []byte(`{"uuid":"gone-1","job":"golara","data":{"commandName":"Foundation.AppJob","command":{"text":"x"}}}`), errors.New("x"))
	if _, code := call(t, app, "queue:retry "+id); code == 0 {
		t.Error("retry onto a missing connection succeeded")
	}
	if len(failedIDs(t, app)) != 1 {
		t.Error("a job that could not be retried was forgotten")
	}
}

// Ranges are expanded as PHP's range does; ids are deduplicated.
// Source: QueueRetryCommandTest (getJobIdsByRanges)
func TestQueueRetryRanges(t *testing.T) {
	got := expandRetryIDs([]string{"2", "", "0"}, []string{"1-3", "5-4", "x-1", "0-0", "9", "1-999999999999999999999"})
	if strings.Join(got, ",") != "2,1,3,5,4" {
		t.Errorf("ids %v", got)
	}
}

// Source: QueueForgetFailedCommandTest
func TestQueueForgetCommand(t *testing.T) {
	takeAppJobs()
	app := consoleApp(t, withMemoryQueue)
	failJobs(t, app, 1)
	id := failedIDs(t, app)[0]
	out, code := call(t, app, "queue:forget "+id)
	if code != 0 || !strings.Contains(out, "Failed job ["+id+"] deleted successfully.") {
		t.Errorf("%d %s", code, out)
	}
	out, code = call(t, app, "queue:forget "+id)
	if code != 1 || !strings.Contains(out, "No failed job matches the ID ["+id+"].") {
		t.Errorf("%d %s", code, out)
	}
}

func TestQueueFlushAndPruneCommands(t *testing.T) {
	takeAppJobs()
	app := consoleApp(t, withMemoryQueue)
	for line, want := range map[string]string{
		"queue:flush":                     "All failed jobs deleted successfully.",
		"queue:flush --hours=2":           "All jobs that failed more than 2 hours ago have been deleted successfully.",
		"queue:flush --queue=q":           "All failed jobs on the [q] queue have been deleted successfully.",
		"queue:flush --queue=q --hours=3": "All jobs on the [q] queue that failed more than 3 hours ago have been deleted successfully.",
		"queue:prune-failed":              "0 entries deleted.",
		"queue:prune-failed --hours=0":    "entries deleted.",
	} {
		failJobs(t, app, 1)
		out, code := call(t, app, line)
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("%s: %d %s", line, code, out)
		}
	}
	if _, code := call(t, app, "queue:flush --hours=x"); code == 0 {
		t.Error("bad --hours accepted")
	}
	if _, code := call(t, app, "queue:prune-failed --hours=x"); code == 0 {
		t.Error("bad --hours accepted")
	}

	// Prohibited, queue:flush does nothing.
	ProhibitDestructiveQueueCommands()
	t.Cleanup(func() { ProhibitDestructiveQueueCommands(false) })
	failJobs(t, app, 1)
	before := len(failedIDs(t, app))
	out, code := call(t, app, "queue:flush")
	if code != 0 || !strings.Contains(out, "prohibited") || len(failedIDs(t, app)) != before {
		t.Errorf("prohibited flush: %d %s", code, out)
	}
}

// Stores that cannot list or prune are refused by the commands.
// Source: PruneFailedJobsCommand (driver does not support pruning)
func TestFailedCommandsUnsupportedStore(t *testing.T) {
	app := consoleApp(t, withMemoryQueue, func(b *Builder) {
		b.WithConfig(func(r *config.Repository) error { return r.Set("queue.failed.driver", "null") })
	})
	if _, ok := app.Queue().Failer().(queue.NullFailedJobProvider); !ok {
		t.Fatalf("failer %T", app.Queue().Failer())
	}
	out, code := call(t, app, "queue:prune-failed")
	if code != 1 || !strings.Contains(out, "The [queue.NullFailedJobProvider] failed job storage driver does not support pruning.") {
		t.Errorf("%d %s", code, out)
	}
	app.queue = queue.NewManager(queue.Config{Default: "memory", Connections: map[string]map[string]any{"memory": {"driver": "memory"}}},
		queue.WithFailer(logOnly{}))
	for _, line := range []string{"queue:failed", "queue:retry all", "queue:forget 1", "queue:flush"} {
		if out, code := call(t, app, line); code == 0 || !strings.Contains(out, "does not support listing jobs") {
			t.Errorf("%s: %d %s", line, code, out)
		}
	}

	bad := consoleApp(t, func(b *Builder) {
		b.WithConfig(func(r *config.Repository) error { return r.Set("queue.failed.driver", "dynamodb") })
	})
	if out, code := call(t, bad, "queue:failed"); code == 0 || !strings.Contains(out, "dynamodb") {
		t.Errorf("dynamodb: %d %s", code, out)
	}
}

type logOnly struct{}

func (logOnly) Log(context.Context, string, string, []byte, error) (string, error) { return "", nil }

// The database store is selected by configuration.
func TestFailedJobsDatabaseStore(t *testing.T) {
	app := consoleApp(t, func(b *Builder) {
		b.WithConfig(func(r *config.Repository) error { return r.Set("queue.failed.driver", "database-uuids") })
	})
	if _, ok := app.Queue().Failer().(*queue.DatabaseFailedJobProvider); !ok {
		t.Errorf("failer %T", app.Queue().Failer())
	}
}

// Source: QueueClearCommandTest
func TestQueueClearCommand(t *testing.T) {
	takeAppJobs()
	app := consoleApp(t, withMemoryQueue, func(b *Builder) {
		b.WithEnvLookup(lookupOf(map[string]string{"APP_ENV": "local"}))
	})
	pushJobs(t, app, "a", "b")
	c, _ := app.Queue().Connection("memory")
	if _, err := c.Push(context.Background(), appJob{"c"}, "other"); err != nil {
		t.Fatal(err)
	}
	out, code := call(t, app, "queue:clear")
	if code != 0 || !strings.Contains(out, "Cleared 2 jobs from the [default] queue") {
		t.Errorf("%d %s", code, out)
	}
	pushJobs(t, app, "a")
	out, code = call(t, app, "queue:clear memory --queue=default,other,default")
	if code != 0 || !strings.Contains(out, "Cleared 2 jobs from the [default, other] queues") {
		t.Errorf("%d %s", code, out)
	}
	out, code = call(t, app, "queue:clear sync")
	if code != 1 || !strings.Contains(out, "Clearing queues is not supported on [syncDriver]") {
		t.Errorf("sync: %d %s", code, out)
	}
	if _, code := call(t, app, "queue:clear missing"); code == 0 {
		t.Error("missing connection cleared")
	}

	// In production it asks first; without interaction the answer is no.
	prod := consoleApp(t, withMemoryQueue) // production without APP_ENV, as in the source
	pushJobs(t, prod, "a")
	if out, code := call(t, prod, "queue:clear --no-interaction"); code != 1 || !strings.Contains(out, "Command cancelled.") {
		t.Errorf("production: %d %s", code, out)
	}
	if out, code := call(t, prod, "queue:clear --force"); code != 0 || !strings.Contains(out, "Cleared 1 job from the [default] queue") {
		t.Errorf("--force: %d %s", code, out)
	}
	ProhibitDestructiveQueueCommands()
	t.Cleanup(func() { ProhibitDestructiveQueueCommands(false) })
	if out, code := call(t, app, "queue:clear"); code != 1 || !strings.Contains(out, "prohibited") {
		t.Errorf("prohibited: %d %s", code, out)
	}
}

// Source: MonitorCommand
func TestQueueMonitorCommand(t *testing.T) {
	takeAppJobs()
	app := consoleApp(t, withMemoryQueue)
	var busy []queue.QueueBusy
	events.Listen(app.Events(), func(_ context.Context, e queue.QueueBusy) error {
		busy = append(busy, e)
		return nil
	})
	pushJobs(t, app, "a", "b", "c")
	out, code := call(t, app, "queue:monitor default,memory:other,sync:default --max=2")
	if code != 0 {
		t.Fatal(out)
	}
	wantContains(t, out, "Queue name", "[memory] default", "[3] ALERT", "[memory] other", "[0] OK",
		"Pending jobs", "3", "Delayed jobs", "Reserved jobs", "Oldest pending job", "ago", "[sync] default", "N/A")
	if len(busy) != 1 || busy[0].Connection != "memory" || busy[0].Queue != "default" || busy[0].Size != 3 {
		t.Errorf("busy events %+v", busy)
	}
	out, _ = call(t, app, "queue:monitor default --json")
	var rows []map[string]any
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 1 || rows[0]["status"] != "OK" ||
		rows[0]["size"] != float64(3) || rows[0]["pending"] != float64(3) {
		t.Errorf("json %q %v", out, err)
	}
	for _, line := range []string{"queue:monitor default --max=x", "queue:monitor missing:default"} {
		if _, code := call(t, app, line); code == 0 {
			t.Errorf("%s succeeded", line)
		}
	}
}

// Source: FailedTableCommand
func TestMakeQueueFailedTableCommand(t *testing.T) {
	app := consoleApp(t)
	out, code := call(t, app, "make:queue-failed-table")
	if code != 0 || !strings.Contains(out, "Migration created successfully.") {
		t.Fatalf("%d %s", code, out)
	}
	matches, _ := filepath.Glob(filepath.Join(app.DatabasePath("migrations"), "*_create_failed_jobs_table.go"))
	if len(matches) != 1 {
		t.Fatalf("migrations %v", matches)
	}
	b, _ := os.ReadFile(matches[0])
	wantContains(t, string(b), `s.Create(ctx, "failed_jobs"`, `t.String("uuid").Unique()`, `t.Index([]string{"connection", "queue", "failed_at"})`)
	if out, code := call(t, app, "queue:failed-table"); code != 1 || !strings.Contains(out, "Migration already exists.") {
		t.Errorf("again: %d %s", code, out)
	}

	// The skeleton's jobs migration counts for the default table.
	skeleton := consoleApp(t)
	dir := skeleton.DatabasePath("migrations")
	_ = os.MkdirAll(dir, 0o750)
	_ = os.WriteFile(filepath.Join(dir, "0001_01_01_000002_create_jobs_table.go"), []byte("package migrations\n"), 0o600)
	if out, code := call(t, skeleton, "make:queue-failed-table"); code != 1 || !strings.Contains(out, "Migration already exists.") {
		t.Errorf("skeleton: %d %s", code, out)
	}
	// Another table name is generated even then.
	custom := consoleApp(t, func(b *Builder) {
		b.WithConfig(func(r *config.Repository) error { return r.Set("queue.failed.table", "broken_jobs") })
	})
	dir = custom.DatabasePath("migrations")
	_ = os.MkdirAll(dir, 0o750)
	_ = os.WriteFile(filepath.Join(dir, "0001_01_01_000002_create_jobs_table.go"), []byte("package migrations\n"), 0o600)
	if out, code := call(t, custom, "make:queue-failed-table"); code != 0 {
		t.Errorf("custom table: %d %s", code, out)
	}
	_ = time.Second
}

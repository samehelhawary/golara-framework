package foundation

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/queue"
)

type appJob struct {
	Text string `json:"text"`
}

var (
	appJobsMu sync.Mutex
	appJobs   []string
)

func (j appJob) Handle(ctx context.Context) error {
	if j.Text == "fail" {
		return errors.New("job failed")
	}
	// Dependencies come from the container scope in ctx.
	if _, err := container.Make[*App](container.FromContext(ctx)); err != nil {
		return err
	}
	appJobsMu.Lock()
	appJobs = append(appJobs, j.Text)
	appJobsMu.Unlock()
	return nil
}

func takeAppJobs() []string {
	appJobsMu.Lock()
	defer appJobsMu.Unlock()
	j := appJobs
	appJobs = nil
	return j
}

func init() { queue.Register[appJob]("Foundation.AppJob") }

func withMemoryQueue(b *Builder) {
	b.WithConfig(func(r *config.Repository) error {
		if err := r.Set("queue.connections.memory", map[string]any{"driver": "memory"}); err != nil {
			return err
		}
		return r.Set("queue.default", "memory")
	})
}

func TestQueueWiring(t *testing.T) {
	takeAppJobs()
	app := mustCreate(t, newBuilder(t).WithEnvLookup(lookupOf(map[string]string{"DB_DATABASE": ":memory:"})))
	if app.Queue() == nil || app.Bus() == nil || bus.Default() != app.Bus() {
		t.Fatal("queue and bus not wired")
	}
	if got, err := container.Make[*queue.Manager](app.Container()); err != nil || got != app.Queue() {
		t.Fatalf("container: %v", err)
	}
	if got, err := container.Make[*bus.Dispatcher](app.Container()); err != nil || got != app.Bus() {
		t.Fatalf("container: %v", err)
	}
	// The default connection is sync until the database driver lands.
	ctx := container.WithContainer(context.Background(), app.Container())
	if app.Queue().DefaultConnection() != "sync" {
		t.Errorf("default = %q", app.Queue().DefaultConnection())
	}
	if err := bus.Dispatch(ctx, appJob{"now"}); err != nil || strings.Join(takeAppJobs(), ",") != "now" {
		t.Fatalf("sync dispatch: %v", err)
	}
	// Queue events go through the app's dispatcher.
	processed := 0
	events.Listen(app.Events(), func(context.Context, queue.JobProcessed) error { processed++; return nil })
	_ = bus.Dispatch(ctx, appJob{"again"})
	if processed != 1 {
		t.Errorf("processed events %d", processed)
	}
	// After-commit jobs wait for the app's database transactions.
	conn, err := app.DB().Connection("")
	if err != nil {
		t.Fatal(err)
	}
	takeAppJobs()
	_ = conn.Transaction(context.Background(), func(txCtx context.Context) error {
		_ = bus.Dispatch(container.WithContainer(txCtx, app.Container()), appJob{"tx"}, bus.AfterCommit())
		if len(takeAppJobs()) != 0 {
			t.Error("ran inside the transaction")
		}
		return errors.New("rollback")
	})
	if len(takeAppJobs()) != 0 {
		t.Error("ran after a rollback")
	}
	// Failed sync jobs are reported through the error, not swallowed.
	if err := bus.Dispatch(ctx, appJob{"fail"}); err == nil {
		t.Error("sync failure hidden")
	}
	if err := app.Shutdown(context.Background()); err != nil {
		t.Error(err)
	}
}

func TestQueueConfigDefaults(t *testing.T) {
	app := consoleApp(t)
	for key, want := range map[string]any{
		"queue.connections.database.table":        "jobs",
		"queue.connections.redis.retry_after":     90,
		"queue.connections.background.driver":     "background",
		"queue.failed.driver":                     "file",
		"queue.batching.table":                    "job_batches",
		"queue.connections.database.after_commit": false,
	} {
		if got := app.Config().Get(key); got != want {
			t.Errorf("%s = %v, want %v", key, got, want)
		}
	}
	env := consoleApp(t, func(b *Builder) { b.WithEnvLookup(lookupOf(map[string]string{"QUEUE_CONNECTION": "background"})) })
	if env.Queue().DefaultConnection() != "background" {
		t.Error("QUEUE_CONNECTION")
	}
}

func pushJobs(t *testing.T, app *App, texts ...string) {
	t.Helper()
	c, err := app.Queue().Connection("memory")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range texts {
		if _, err := c.Push(context.Background(), appJob{s}, ""); err != nil {
			t.Fatal(err)
		}
	}
}

func TestQueueWorkCommand(t *testing.T) {
	takeAppJobs()
	app := consoleApp(t, withMemoryQueue)
	pushJobs(t, app, "one", "fail", "two")
	out, code := call(t, app, "queue:work --stop-when-empty --sleep=0 --tries=1")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	wantContains(t, out, "Processing jobs from the [default] queue.", "Foundation.AppJob", "RUNNING", "DONE", "FAIL")
	if got := strings.Join(takeAppJobs(), ","); got != "one,two" {
		t.Errorf("ran %s", got)
	}
	// --once runs one job; queue:listen is an alias; -v shows ids.
	pushJobs(t, app, "a", "b")
	out, code = call(t, app, "queue:listen memory --once -v")
	if code != 0 || len(takeAppJobs()) != 1 || !strings.Contains(out, " memory default") {
		t.Errorf("--once: %d %s", code, out)
	}
	// --json writes one object per line.
	out, _ = call(t, app, "queue:work --stop-when-empty --json --queue=default,other")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	var first map[string]any
	if len(lines) != 2 || json.Unmarshal([]byte(lines[0]), &first) != nil || first["status"] != "starting" || first["job"] != "Foundation.AppJob" {
		t.Errorf("json output %q", out)
	}
	takeAppJobs()
	// Bad options fail.
	for _, line := range []string{"queue:work --sleep=x", "queue:work --tries=x", "queue:work --backoff=x", "queue:work missing --once"} {
		if _, code := call(t, app, line); code == 0 {
			t.Errorf("%s succeeded", line)
		}
	}
	// Max jobs, backoff, timeout and the quiet flag.
	pushJobs(t, app, "x", "y")
	out, code = call(t, app, "queue:work --max-jobs=1 --backoff=2 --timeout=0 --memory=0 --rest=0 --max-time=0 -q")
	if code != 0 || out != "" || len(takeAppJobs()) != 1 {
		t.Errorf("max-jobs: %d %q", code, out)
	}
	// In maintenance mode --once sleeps without running a job.
	if _, code := call(t, app, "down"); code != 0 {
		t.Fatal("down failed")
	}
	if _, code := call(t, app, "queue:work --once --sleep=0"); code != 0 || len(takeAppJobs()) != 0 {
		t.Error("ran a job in maintenance mode")
	}
	if _, code := call(t, app, "queue:work --once --force"); code != 0 || len(takeAppJobs()) != 1 {
		t.Error("--force did not run the job")
	}
}

func TestRunTimeForHumans(t *testing.T) {
	if runTimeForHumans(1500*time.Microsecond) != "1.50ms" || runTimeForHumans(2500*time.Millisecond) != "2.50s" {
		t.Error(runTimeForHumans(1500*time.Microsecond), runTimeForHumans(2500*time.Millisecond))
	}
}

// The default configuration sets retry_after to 90 seconds for the
// database and redis connections, as the source framework's does. A
// connection defined without the key gets the drivers' fallback of 60
// (queue's TestRetryAfterFallback).
func TestQueueRetryAfterDefaults(t *testing.T) {
	app := consoleApp(t)
	for _, key := range []string{"queue.connections.database.retry_after", "queue.connections.redis.retry_after"} {
		if got := app.Config().Get(key); got != 90 {
			t.Errorf("%s = %v, want 90", key, got)
		}
	}
	env := lookupOf(map[string]string{"DB_QUEUE_RETRY_AFTER": "120", "REDIS_QUEUE_RETRY_AFTER": "30"})
	app = mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(env).inConsole())
	if db, rd := app.Config().Get("queue.connections.database.retry_after"), app.Config().Get("queue.connections.redis.retry_after"); db != 120 || rd != 30 {
		t.Errorf("from the environment: database %v, redis %v", db, rd)
	}
}

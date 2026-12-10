package foundation

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/crypt"
	"github.com/samehelhawary/golara-framework/queue"
)

type secretAppJob struct {
	Text string `json:"text"`
}

func (secretAppJob) ShouldBeEncrypted()                 {}
func (j secretAppJob) Handle(ctx context.Context) error { return appJob(j).Handle(ctx) }

func init() { queue.Register[secretAppJob]("Foundation.SecretAppJob") }

func TestQueueRestartCommand(t *testing.T) {
	// Source: QueueRestartCommandTest / RestartCommand::handle
	app := consoleApp(t, withMemoryQueue)
	out, code := call(t, app, "queue:restart")
	if code != 0 || !strings.Contains(out, "Broadcasting queue restart signal.") {
		t.Fatalf("exit %d: %s", code, out)
	}
	store, err := app.Cache().Store()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.Get(context.Background(), queue.RestartKey); !ok {
		t.Error("no restart signal")
	}
	queue.Restartable.Store(false)
	t.Cleanup(func() { queue.Restartable.Store(true) })
	out, code = call(t, app, "queue:restart")
	if code != 1 || !strings.Contains(out, "Queue restarting is currently disabled.") {
		t.Errorf("disabled: %d %s", code, out)
	}
}

func TestQueuePauseAndResumeCommands(t *testing.T) {
	// Source: PauseCommand / ResumeCommand (queue:continue alias)
	app := consoleApp(t, withMemoryQueue)
	ctx := context.Background()
	out, code := call(t, app, "queue:pause memory:emails")
	if code != 0 || !strings.Contains(out, "Job processing on queue [memory:emails] has been paused.") {
		t.Fatalf("exit %d: %s", code, out)
	}
	if ok, _ := app.Queue().IsPaused(ctx, "memory", "emails"); !ok {
		t.Fatal("not paused")
	}
	// A bare name is a queue of the default connection; ":" alone is its default queue.
	if _, code := call(t, app, "queue:pause reports"); code != 0 {
		t.Fatal(code)
	}
	if ok, _ := app.Queue().IsPaused(ctx, "memory", "reports"); !ok {
		t.Error("bare queue name")
	}
	if _, code := call(t, app, "queue:pause memory:"); code != 0 {
		t.Fatal(code)
	}
	if ok, _ := app.Queue().IsPaused(ctx, "memory", "default"); !ok {
		t.Error("empty queue name")
	}
	out, code = call(t, app, "queue:continue memory:emails")
	if code != 0 || !strings.Contains(out, "Job processing on queue [memory:emails] has been resumed.") {
		t.Fatalf("exit %d: %s", code, out)
	}
	if ok, _ := app.Queue().IsPaused(ctx, "memory", "emails"); ok {
		t.Error("still paused")
	}
	out, code = call(t, app, "queue:pause --all")
	if code != 0 || !strings.Contains(out, "all queues across all connections has been paused") {
		t.Fatalf("--all: %d %s", code, out)
	}
	out, code = call(t, app, "queue:resume --all")
	if code != 0 || !strings.Contains(out, "all queues across all connections has been resumed") {
		t.Fatalf("resume --all: %d %s", code, out)
	}
	for _, cmd := range []string{"queue:pause", "queue:resume"} {
		out, code = call(t, app, cmd)
		if code != 1 || !strings.Contains(out, "A queue name is required unless the --all option is used.") {
			t.Errorf("%s without a queue: %d %s", cmd, code, out)
		}
	}
	queue.Pausable.Store(false)
	t.Cleanup(func() { queue.Pausable.Store(true) })
	if out, code = call(t, app, "queue:pause x"); code != 1 || !strings.Contains(out, "Queue pausing is currently disabled.") {
		t.Errorf("disabled: %d %s", code, out)
	}
}

func TestQueueSignalCommandsReportStoreErrors(t *testing.T) {
	app := consoleApp(t, withMemoryQueue, func(b *Builder) {
		b.WithConfig(func(r *config.Repository) error {
			if err := r.Set("cache.stores.broken", map[string]any{"driver": "no-such-driver"}); err != nil {
				return err
			}
			return r.Set("cache.default", "broken")
		})
	})
	for _, cmd := range []string{"queue:restart", "queue:pause x", "queue:pause --all", "queue:resume x", "queue:resume --all"} {
		if _, code := call(t, app, cmd); code == 0 {
			t.Errorf("%s succeeded without a store", cmd)
		}
	}
}

func TestQueueUsesAppCacheAndEncrypter(t *testing.T) {
	takeAppJobs()
	ctx := context.Background()
	// Without an app key, encrypted jobs cannot be pushed.
	app := consoleApp(t, withMemoryQueue)
	if _, err := app.Queue().Cache(); err != nil {
		t.Fatalf("queue cache: %v", err)
	}
	c, _ := app.Queue().Connection("memory")
	if _, err := c.Push(ctx, secretAppJob{Text: "x"}, ""); !errors.Is(err, ErrMissingAppKey) {
		t.Errorf("pushed without a key: %v", err)
	}
	key := "base64:" + base64.StdEncoding.EncodeToString(crypt.GenerateKey("aes-256-cbc"))
	app = consoleApp(t, withMemoryQueue, func(b *Builder) {
		b.WithEnvLookup(lookupOf(map[string]string{"APP_KEY": key}))
	})
	c, _ = app.Queue().Connection("memory")
	raw, err := c.CreatePayload(ctx, secretAppJob{Text: "classified"}, "", 0)
	if err != nil || strings.Contains(string(raw), "classified") {
		t.Fatalf("payload %s %v", raw, err)
	}
	_, _ = c.Push(ctx, secretAppJob{Text: "classified"}, "")
	w := queue.NewWorker(app.Queue(), queue.WorkerOptions{Connection: "memory", Sleep: time.Nanosecond})
	if err := w.RunNextJob(ctx); err != nil {
		t.Fatal(err)
	}
	if got := takeAppJobs(); len(got) != 1 || got[0] != "classified" {
		t.Errorf("ran %v", got)
	}
}

func TestQueueCacheWithoutCacheManager(t *testing.T) {
	a := &App{}
	if _, err := a.queueCache(); !errors.Is(err, queue.ErrNoCache) {
		t.Errorf("err %v", err)
	}
}

package foundation

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/ctxdata"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/queue"
)

type appShipped struct {
	ID int `json:"id"`
}

var (
	appListenedMu sync.Mutex
	appListened   []string
)

type appQueuedListener struct{}

func (appQueuedListener) ShouldQueue() {}
func (appQueuedListener) Handle(ctx context.Context, e appShipped) error {
	trace, _ := ctxdata.Get(ctx, "trace")
	appListenedMu.Lock()
	appListened = append(appListened, trace.(string))
	appListenedMu.Unlock()
	return nil
}

func init() {
	queue.RegisterListener[appQueuedListener, appShipped]("Foundation.QueuedListener", func() appQueuedListener { return appQueuedListener{} })
}

// Source: QueuedEventsTest and ContextIntegrationTest through the
// application: ShouldQueue listeners go to the app's queue, and the
// dispatching context travels with them.
func TestQueuedListenersWiring(t *testing.T) {
	appListenedMu.Lock()
	appListened = nil
	appListenedMu.Unlock()
	b := newBuilder(t).WithEnvLookup(lookupOf(map[string]string{"DB_DATABASE": ":memory:"}))
	withMemoryQueue(b)
	app := mustCreate(t, b)
	events.ListenHandler[appShipped](app.Events(), appQueuedListener{})
	ctx := ctxdata.Add(context.Background(), "trace", "t-1")
	if err := events.DispatchTo(ctx, app.Events(), appShipped{ID: 1}); err != nil {
		t.Fatal(err)
	}
	c, err := app.Queue().Connection("memory")
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := c.Size(ctx, ""); n != 1 {
		t.Fatalf("queued %d", n)
	}
	w := queue.NewWorker(app.Queue(), queue.WorkerOptions{Connection: "memory", Sleep: time.Nanosecond, MaxTries: queue.Unlimited})
	if err := w.RunNextJob(context.Background()); err != nil {
		t.Fatal(err)
	}
	appListenedMu.Lock()
	defer appListenedMu.Unlock()
	if len(appListened) != 1 || appListened[0] != "t-1" {
		t.Errorf("listened %v", appListened)
	}
	if err := app.Shutdown(context.Background()); err != nil {
		t.Error(err)
	}
}

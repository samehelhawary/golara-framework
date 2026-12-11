package mail

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/queue"
)

// QueuedOrder is a mailable queued when sent (MailableQueuedTest).
type QueuedOrder struct {
	OrderShipped
	failed *error
}

func (QueuedOrder) ShouldQueue() {}

func (QueuedOrder) Options() queue.Options { return queue.Options{Queue: "mail", Tries: 3} }

func (q QueuedOrder) Failed(_ context.Context, err error) {
	if q.failed != nil {
		*q.failed = err
	}
}

// AfterCommitOrder is queued after the transaction commits.
type AfterCommitOrder struct{ OrderShipped }

func (AfterCommitOrder) ShouldQueueAfterCommit() {}

func init() {
	Register[QueuedOrder]("tests.QueuedOrder")
	Register[*AfterCommitOrder]("tests.AfterCommitOrder")
	Register[OrderShipped]("tests.OrderShipped")
}

func queueSetup(t *testing.T) (*Manager, *ArrayTransport, *queue.Manager) {
	t.Helper()
	qm := queue.NewManager(queue.Config{Default: "memory", Connections: map[string]map[string]any{
		"sync":   {"driver": "sync"},
		"memory": {"driver": "memory"},
	}}, queue.WithEvents(events.New()))
	m := NewManager(testConfig(map[string]any{"array": map[string]any{"transport": "array"}}), ManagerBus(bus.New(qm)))
	prev := def.Swap(m)
	t.Cleanup(func() { def.Store(prev) })
	return m, m.MustMailer().Transport().(*ArrayTransport), qm
}

func size(t *testing.T, qm *queue.Manager, q string) int64 {
	t.Helper()
	c, err := qm.Connection("memory")
	if err != nil {
		t.Fatal(err)
	}
	n, _ := c.Size(context.Background(), q)
	return n
}

// SendingQueuedMailTest: a ShouldQueue mailable goes to the queue with
// its options; the worker sends it to the recipients given before.
func TestQueueMailable(t *testing.T) {
	m, tr, qm := queueSetup(t)
	ctx := context.Background()
	s, err := m.To("a@example.com").Locale("es").Send(ctx, QueuedOrder{OrderShipped: OrderShipped{Name: "Q"}})
	if err != nil || s != nil {
		t.Fatal(s, err)
	}
	if size(t, qm, "mail") != 1 || len(tr.Messages()) != 0 {
		t.Fatalf("queued size = %d", size(t, qm, "mail"))
	}
	// Run it through the sync connection: encoded, decoded and handled.
	if err := m.To("b@example.com").Cc("c@example.com").Queue(ctx, QueuedOrder{OrderShipped: OrderShipped{Name: "Sync"}}, bus.OnConnection("sync")); err != nil {
		t.Fatal(err)
	}
	msgs := tr.Messages()
	if len(msgs) != 1 || msgs[0].Message.To[0].Address != "b@example.com" || len(msgs[0].Message.Cc) != 2 {
		t.Fatalf("sent = %+v", msgs)
	}
	if err := m.Later(ctx, time.Minute, QueuedOrder{}); err != nil || size(t, qm, "mail") != 2 {
		t.Errorf("Later: %v", err)
	}
	if err := Queue(ctx, QueuedOrder{}); err != nil || size(t, qm, "mail") != 3 {
		t.Errorf("Queue: %v", err)
	}
	if err := Later(ctx, time.Second, QueuedOrder{}); err != nil || size(t, qm, "mail") != 4 {
		t.Errorf("package Later: %v", err)
	}
	mm := m.MustMailer()
	mm.SetQueue("memory", "emails")
	if err := mm.Later(ctx, time.Second, OrderShipped{}); err != nil || size(t, qm, "emails") != 1 {
		t.Errorf("mailer queue: %v", err)
	}
	if err := m.Queue(ctx, &AfterCommitOrder{}); err != nil {
		t.Errorf("after commit: %v", err)
	}
	if err := m.Queue(ctx, New().HTML("x")); !errors.Is(err, ErrNotQueueable) {
		t.Errorf("built mail: %v", err)
	}
	if err := m.Queue(ctx, WelcomeMail{}); !errors.Is(err, ErrNotQueueable) {
		t.Errorf("unregistered: %v", err)
	}
	standalone, _ := arrayMailer()
	if err := standalone.Queue(ctx, OrderShipped{}); !errors.Is(err, bus.ErrNoDispatcher) {
		t.Errorf("no bus: %v", err)
	}
	if err := standalone.Queue(bus.WithDispatcher(ctx, bus.New(qm)), OrderShipped{}); err != nil {
		t.Errorf("ctx bus: %v", err)
	}
}

func TestQueuedMailableJob(t *testing.T) {
	var failed error
	j := SendQueuedMailable{Mailable: QueuedOrder{OrderShipped: OrderShipped{Name: "J"}, failed: &failed}, To: []Address{Addr("a@example.com")}, Locale: "fr", Mailer: "array"}
	b, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	var back SendQueuedMailable
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Mailable.(QueuedOrder).Name != "J" || back.Locale != "fr" || back.To[0].Address != "a@example.com" || back.Mailer != "array" {
		t.Errorf("round trip = %+v (%s)", back, b)
	}
	if j.Options().Tries != 3 || j.DisplayName() != "tests.QueuedOrder" || (SendQueuedMailable{Mailable: WelcomeMail{}}).DisplayName() != "mail.WelcomeMail" {
		t.Error("Options/DisplayName")
	}
	if (SendQueuedMailable{Mailable: WelcomeMail{}}).Options().Tries != 0 {
		t.Error("no options")
	}
	boom := errors.New("boom")
	j.Failed(context.Background(), boom)
	SendQueuedMailable{Mailable: WelcomeMail{}}.Failed(context.Background(), boom)
	if !errors.Is(failed, boom) {
		t.Error("Failed")
	}
	if _, err := json.Marshal(SendQueuedMailable{Mailable: WelcomeMail{}}); !errors.Is(err, ErrNotQueueable) {
		t.Errorf("marshal unregistered: %v", err)
	}
	for _, bad := range []string{`{"mailable":"nope","data":{}}`, `{"mailable":"tests.OrderShipped","data":1}`, `[`} {
		var j SendQueuedMailable
		if err := json.Unmarshal([]byte(bad), &j); err == nil {
			t.Errorf("Unmarshal(%s) ok", bad)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("registering twice panics")
		}
	}()
	Register[OrderShipped]("tests.OrderShipped")
}

func TestQueuedMailableHandleErrors(t *testing.T) {
	m, _, _ := queueSetup(t)
	_ = m
	if err := (SendQueuedMailable{Mailable: OrderShipped{}, Mailer: "missing"}).Handle(context.Background()); !errors.Is(err, ErrUnknownMailer) {
		t.Errorf("missing mailer: %v", err)
	}
}

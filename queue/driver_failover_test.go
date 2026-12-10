package queue

import (
	"context"
	"errors"
	"testing"
	"time"
)

// downDriver fails every operation.
type downDriver struct{}

var errDown = errors.New("connection refused")

func (downDriver) Push(context.Context, string, []byte, time.Duration) (string, error) {
	return "", errDown
}
func (downDriver) Pop(context.Context, string) (RawJob, error) { return nil, errDown }
func (downDriver) Size(context.Context, string) (int64, error) { return 0, errDown }

func failoverManager(t *testing.T, conns ...any) (*Manager, *Connection, func() []FailedOver) {
	t.Helper()
	m, d := newTestManager(t)
	m.Extend("down", func(DriverConfig) (Driver, error) { return downDriver{}, nil })
	m.cfg.Connections["down"] = map[string]any{"driver": "down"}
	m.cfg.Connections["down2"] = map[string]any{"driver": "down"}
	m.cfg.Connections["failover"] = map[string]any{"driver": "failover", "connections": conns}
	c, err := m.Connection("failover")
	if err != nil {
		t.Fatal(err)
	}
	return m, c, record[FailedOver](d)
}

// Source: FailoverQueue::attemptOnAllConnections; tests/Integration/Queue/FailoverQueueTest? (push fails over,
// FailedOver once per failing connection).
func TestFailoverPush(t *testing.T) {
	ctx := context.Background()
	m, c, failed := failoverManager(t, "down", "memory")
	id, err := c.Push(ctx, recordJob{Value: "a"}, "")
	if err != nil || id == "" {
		t.Fatalf("push: %q %v", id, err)
	}
	mem, _ := m.Connection("memory")
	wantSize(t, mem, "", 1)
	if ev := failed(); len(ev) != 1 || ev[0].ConnectionName != "down" || !errors.Is(ev[0].Err, errDown) || ev[0].Job.(recordJob).Value != "a" {
		t.Errorf("events = %+v", ev)
	}
	// The connection is known to fail: no second event.
	if _, err := c.Later(ctx, time.Minute, recordJob{Value: "b"}, ""); err != nil {
		t.Fatal(err)
	}
	if ev := failed(); len(ev) != 1 {
		t.Errorf("events = %d, want 1", len(ev))
	}
	if n, _ := mem.driver.(Monitorable).DelayedSize(ctx, "default"); n != 1 {
		t.Errorf("delayed on memory = %d", n)
	}
	// Raw pushes fail over too, without events.
	if _, err := c.PushRaw(ctx, []byte(`{}`), "", 0); err != nil {
		t.Fatal(err)
	}
	wantSize(t, mem, "", 3)
}

// The next connection may run jobs instead of storing them.
func TestFailoverToSync(t *testing.T) {
	_, c, failed := failoverManager(t, "down", "sync")
	if _, err := c.Push(context.Background(), recordJob{Value: "now"}, ""); err != nil {
		t.Fatal(err)
	}
	if h := takeHandled(); len(h) != 1 || h[0] != "now" {
		t.Errorf("handled %v", h)
	}
	if len(failed()) != 1 {
		t.Error("no failover event")
	}
}

func TestFailoverAllFail(t *testing.T) {
	ctx := context.Background()
	_, c, failed := failoverManager(t, "down", "down2", "missing")
	if _, err := c.Push(ctx, recordJob{}, ""); err == nil || !errors.Is(err, ErrNotConfigured) {
		t.Errorf("err = %v, want the last connection's", err)
	}
	if ev := failed(); len(ev) != 3 {
		t.Errorf("events = %d", len(ev))
	}
	// Reads use the first connection.
	if _, err := c.Pop(ctx, ""); !errors.Is(err, errDown) {
		t.Errorf("pop: %v", err)
	}
	if _, err := c.Size(ctx, ""); !errors.Is(err, errDown) {
		t.Errorf("size: %v", err)
	}
	if _, err := c.driver.(Clearer).Clear(ctx, ""); err == nil {
		t.Error("clear on a driver that cannot")
	}
	if _, err := c.driver.(Monitorable).PendingSize(ctx, ""); err == nil {
		t.Error("sizes on a driver that cannot")
	}
}

// Pops, sizes and clears go to the first connection.
func TestFailoverReadsFirst(t *testing.T) {
	ctx := context.Background()
	m, c, _ := failoverManager(t, "memory", "down")
	push(t, c, recordJob{Value: "1"}, recordJob{Value: "2"})
	wantSize(t, c, "", 2)
	j := mustPop(t, c, "")
	if jobValue(t, j) != "1" {
		t.Error("order")
	}
	mon := c.driver.(Monitorable)
	if n, _ := mon.ReservedSize(ctx, "default"); n != 1 {
		t.Errorf("reserved = %d", n)
	}
	if n, _ := mon.PendingSize(ctx, "default"); n != 1 {
		t.Errorf("pending = %d", n)
	}
	if n, _ := mon.DelayedSize(ctx, "default"); n != 0 {
		t.Errorf("delayed = %d", n)
	}
	if _, ok, err := mon.OldestPending(ctx, "default"); !ok || err != nil {
		t.Errorf("oldest: %v %v", ok, err)
	}
	if n, err := c.driver.(Clearer).Clear(ctx, "default"); n != 2 || err != nil {
		t.Errorf("clear = %d %v", n, err)
	}
	mem, _ := m.Connection("memory")
	wantSize(t, mem, "", 0)
}

func TestFailoverConfig(t *testing.T) {
	m, _ := newTestManager(t)
	for name, conns := range map[string]any{
		"empty": nil, "self": []any{"self", "memory"}, "bad": []any{1}, "strings": []string{"memory"},
	} {
		m.cfg.Connections[name] = map[string]any{"driver": "failover", "connections": conns}
		_, err := m.Connection(name)
		if (err == nil) != (name == "strings") {
			t.Errorf("%s: %v", name, err)
		}
	}
	m.cfg.Connections["first-missing"] = map[string]any{"driver": "failover", "connections": []any{"nope"}}
	c, err := m.Connection("first-missing")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := c.Pop(ctx, ""); err == nil {
		t.Error("pop from a missing connection")
	}
	if _, err := c.Size(ctx, ""); err == nil {
		t.Error("size from a missing connection")
	}
	if _, err := c.driver.(Clearer).Clear(ctx, ""); err == nil {
		t.Error("clear on a missing connection")
	}
	if _, _, err := c.driver.(Monitorable).OldestPending(ctx, ""); err == nil {
		t.Error("monitor on a missing connection")
	}
}

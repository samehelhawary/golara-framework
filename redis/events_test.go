package redis

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/samehelhawary/golara-framework/events"
)

// unreachable returns a manager whose "default" connection fails fast.
func unreachable(t *testing.T) *Manager {
	t.Helper()
	m := NewManager(Config{Connections: map[string]ConnectionConfig{"default": {Name: "default"}}})
	m.SetConnector(func(ConnectionConfig) (goredis.UniversalClient, error) {
		return goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:1", MaxRetries: -1, DialTimeout: 200 * time.Millisecond}), nil
	})
	t.Cleanup(func() { _ = m.Close() })
	return m
}

// Source: RedisEventsTest::testCommandFailedEventIsDispatched,
// testCommandExecutedEventIsNotDispatchedWhenCommandFails,
// testCommandFailedEventContainsConnectionName,
// testListenForFailuresRegistersCallback.
func TestCommandFailedEvent(t *testing.T) {
	m := unreachable(t)
	d := events.New()
	m.EnableEvents(d)
	var (
		failed   []CommandFailed
		executed int
	)
	events.Listen(d, func(_ context.Context, e CommandFailed) error { failed = append(failed, e); return nil })
	events.Listen(d, func(context.Context, CommandExecuted) error { executed++; return nil })
	c, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Get(context.Background(), "k").Err(); err == nil {
		t.Fatal("command to an unreachable server succeeded")
	}
	if len(failed) != 1 || executed != 0 {
		t.Fatalf("failed = %+v, executed = %d", failed, executed)
	}
	f := failed[0]
	if f.Command != "get" || len(f.Parameters) != 1 || f.Parameters[0] != "k" || f.ConnectionName != "default" || f.Err == nil {
		t.Errorf("event = %+v", f)
	}

	// ListenForFailures enables events on the default dispatcher.
	m2 := unreachable(t)
	prev := events.Default()
	events.SetDefault(events.New())
	t.Cleanup(func() { events.SetDefault(prev) })
	var got []string
	m2.ListenForFailures(func(_ context.Context, e CommandFailed) error { got = append(got, e.Command); return nil })
	c2, _ := m2.Connection()
	_ = c2.Ping(context.Background()).Err()
	if len(got) != 1 || got[0] != "ping" {
		t.Errorf("ListenForFailures got %v", got)
	}

	// Disabled: nothing is dispatched.
	m.DisableEvents()
	_ = c.Get(context.Background(), "k").Err()
	if len(failed) != 1 {
		t.Error("event dispatched after DisableEvents")
	}
}

// integration opens a connection on GOLARA_REDIS_URL with a prefix of its
// own, removing its keys afterwards.
func integration(t *testing.T) (*Manager, *Conn) {
	t.Helper()
	url := os.Getenv("GOLARA_REDIS_URL")
	if url == "" {
		t.Skip("set GOLARA_REDIS_URL to run against redis")
	}
	prefix := fmt.Sprintf("golara-test-%s-%d:", t.Name(), time.Now().UnixNano())
	cfg, err := ParseConfig(map[string]any{"options": map[string]any{"prefix": prefix}, "default": url})
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(cfg)
	c, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx := context.Background()
		keys, _ := c.Keys(ctx, prefix+"*").Result()
		if len(keys) > 0 {
			_ = c.Del(ctx, keys...).Err()
		}
		_ = m.Close()
	})
	return m, c
}

// Source: RedisConnectionTest::testItDispatchesQueryEvent, testItRunsTransactions: executed commands and
// pipelines dispatch CommandExecuted with their arguments and timing.
func TestCommandExecutedEvent(t *testing.T) {
	m, c := integration(t)
	ctx := context.Background()
	if err := c.Set(ctx, c.Key("quiet"), "v", time.Minute).Err(); err != nil {
		t.Fatal(err) // no dispatcher yet: nothing to record
	}
	var (
		mu  sync.Mutex
		got []CommandExecuted
	)
	m.Listen(func(_ context.Context, e CommandExecuted) error {
		mu.Lock()
		got = append(got, e)
		mu.Unlock()
		return nil
	})
	if err := c.Set(ctx, c.Key("k"), "v", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, c.Key("missing")).Err(); !errors.Is(err, goredis.Nil) {
		t.Fatal(err)
	}
	if _, err := c.TxPipelined(ctx, func(p goredis.Pipeliner) error {
		p.Incr(ctx, c.Key("n"))
		p.Incr(ctx, c.Key("n"))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	names := make([]string, len(got))
	for i, e := range got {
		names[i] = e.Command
		// Time may be 0: Go's monotonic clock on Windows ticks in about
		// half a millisecond, longer than a local command takes.
		if e.ConnectionName != "default" || e.Time < 0 {
			t.Errorf("event %d = %+v", i, e)
		}
	}
	if s := strings.Join(names, ","); s != "set,get,multi,incr,incr,exec" {
		t.Errorf("commands = %s", s)
	}
	if got[0].Parameters[0] != c.Key("k") || got[0].Parameters[1] != "v" {
		t.Errorf("set params = %v", got[0].Parameters)
	}
}

// Pub/sub: the source tests subscribe through PhpRedis directly; Subscribe
// and PSubscribe deliver published messages until ctx is done.
func TestSubscribe(t *testing.T) {
	_, c := integration(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	chName := c.Key("chan")
	got := make(chan Message, 4)
	done := make(chan error, 2)
	ready := make(chan struct{})
	sub, cancelSub := context.WithCancel(ctx)
	go func() {
		close(ready)
		done <- c.Subscribe(sub, func(m Message) { got <- m }, chName)
	}()
	go func() {
		done <- c.PSubscribe(sub, func(m Message) { got <- m }, c.Key("ch*"))
	}()
	<-ready
	// Publish until both subscribers have seen a message: subscribing
	// races with the first publish.
	seen := map[string]Message{}
	for len(seen) < 2 {
		if err := c.Publish(ctx, chName, "hello").Err(); err != nil {
			t.Fatal(err)
		}
		select {
		case m := <-got:
			seen[m.Pattern] = m
		case <-time.After(50 * time.Millisecond):
		case <-ctx.Done():
			t.Fatal("no message")
		}
	}
	if m := seen[""]; m.Channel != chName || m.Payload != "hello" {
		t.Errorf("subscribe got %+v", m)
	}
	if m := seen[c.Key("ch*")]; m.Channel != chName {
		t.Errorf("psubscribe got %+v", m)
	}
	cancelSub()
	for range 2 {
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("subscribe returned %v", err)
		}
	}
	if err := c.Subscribe(ctx, func(Message) {}); err == nil {
		t.Error("subscribe without channels")
	}
}

// BenchmarkCommandHook measures a GET with events enabled but nothing
// listening, against events disabled.
func BenchmarkCommandHook(b *testing.B) {
	url := os.Getenv("GOLARA_REDIS_URL")
	if url == "" {
		b.Skip("set GOLARA_REDIS_URL to run against redis")
	}
	cfg, _ := ParseConfig(map[string]any{"default": url})
	m := NewManager(cfg)
	defer func() { _ = m.Close() }()
	c, _ := m.Connection()
	ctx := context.Background()
	for _, enabled := range []bool{false, true} {
		if enabled {
			m.EnableEvents(events.New())
		}
		b.Run(fmt.Sprintf("events=%v", enabled), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				_ = c.Get(ctx, "golara-bench-missing").Err()
			}
		})
	}
}

// BenchmarkCommandHookOverhead measures the hook alone: what a command
// pays with events enabled and nothing listening.
func BenchmarkCommandHookOverhead(b *testing.B) {
	eh := &eventsHook{}
	eh.d.Store(events.New())
	h := &commandHook{name: "default", events: eh}
	fn := h.ProcessHook(func(context.Context, goredis.Cmder) error { return nil })
	cmd := goredis.NewStringCmd(context.Background(), "get", "k")
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		_ = fn(ctx, cmd)
	}
}

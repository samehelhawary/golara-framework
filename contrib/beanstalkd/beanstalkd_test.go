package beanstalkd

import (
	"context"
	"errors"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/beanstalkd/go-beanstalk"

	"github.com/samehelhawary/golara-framework/queue"
)

// Source: BeanstalkdConnector::connect.
func TestConfigFrom(t *testing.T) {
	c := ConfigFrom(queue.DriverConfig{Options: map[string]any{
		"host": "bt", "port": "11301", "retry_after": 90, "block_for": 5, "timeout": 3, "max_idle": 2,
	}})
	want := Config{Addr: "bt:11301", TTR: 90 * time.Second, BlockFor: 5 * time.Second, Timeout: 3 * time.Second, MaxIdle: 2}
	if c != want {
		t.Fatalf("config = %+v, want %+v", c, want)
	}
	c = ConfigFrom(queue.DriverConfig{Options: map[string]any{}})
	if c.Addr != "127.0.0.1:11300" || c.TTR != DefaultTTR*time.Second || c.BlockFor != 0 {
		t.Fatalf("defaults = %+v", c)
	}
	d := New(Config{Addr: "x:1"})
	if d.cfg.TTR != DefaultTTR*time.Second || d.cfg.Timeout != beanstalk.DefaultDialTimeout || d.cfg.MaxIdle != 4 {
		t.Fatalf("New defaults = %+v", d.cfg)
	}
}

func TestHelpers(t *testing.T) {
	if seconds(0) != 0 || seconds(-time.Second) != 0 || seconds(1500*time.Millisecond) != 2*time.Second || seconds(3*time.Second) != 3*time.Second {
		t.Fatal("seconds")
	}
	if !isReply(beanstalk.ConnError{Op: "x", Err: beanstalk.ErrNotFound}) || isReply(errors.New("eof")) || isReply(errors.Join(context.Canceled, beanstalk.ErrTimeout)) {
		t.Fatal("isReply")
	}
	d := New(Config{Addr: "127.0.0.1:1"})
	if _, ok, err := d.OldestPending(context.Background(), "q"); ok || err != nil {
		t.Fatal("oldest pending")
	}
	if err := d.DeleteMessage(context.Background(), "x"); err == nil {
		t.Fatal("bad id: no error")
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Push(context.Background(), "q", []byte("x"), 0); err == nil {
		t.Fatal("push after close: no error")
	}
}

// integration returns a driver on GOLARA_BEANSTALKD_ADDR and a fresh
// tube name, or skips.
func integration(t *testing.T, cfg Config) (*Driver, string) {
	t.Helper()
	addr := os.Getenv("GOLARA_BEANSTALKD_ADDR")
	if addr == "" {
		t.Skip("set GOLARA_BEANSTALKD_ADDR (docker compose up -d beanstalkd) to run")
	}
	cfg.Addr = addr
	d := New(cfg)
	t.Cleanup(func() { _ = d.Close() })
	return d, "golara-test-" + strconv.FormatInt(time.Now().UnixNano(), 36)
}

// Source: QueueBeanstalkdQueueTest::testPushProperlyPushesJobOntoBeanstalkd,
// testPopProperlyPopsJobOffOfBeanstalkd and QueueBeanstalkdJobTest.
func TestPushPopDeleteRelease(t *testing.T) {
	d, tube := integration(t, Config{TTR: 30 * time.Second})
	ctx := context.Background()
	if n, err := d.Size(ctx, tube); n != 0 || err != nil { // a tube that does not exist
		t.Fatalf("size = %d %v", n, err)
	}
	id, err := d.Push(ctx, tube, []byte(`{"job":"a"}`), 0)
	if err != nil || id == "" {
		t.Fatalf("push = %q %v", id, err)
	}
	if n, _ := d.PendingSize(ctx, tube); n != 1 {
		t.Fatalf("pending = %d", n)
	}
	raw, err := d.Pop(ctx, tube)
	if err != nil || raw == nil {
		t.Fatalf("pop = %v %v", raw, err)
	}
	if raw.ID() != id || string(raw.Body()) != `{"job":"a"}` || raw.Attempts() != 1 {
		t.Fatalf("job = %s %s %d", raw.ID(), raw.Body(), raw.Attempts())
	}
	if n, _ := d.ReservedSize(ctx, tube); n != 1 {
		t.Fatalf("reserved = %d", n)
	}
	if n, _ := d.Size(ctx, tube); n != 1 {
		t.Fatalf("size = %d", n)
	}
	// testReleaseProperlyReleasesJobOntoBeanstalkd: back with a delay.
	if err := raw.Release(ctx, time.Second); err != nil {
		t.Fatal(err)
	}
	if err := raw.Release(ctx, 0); err != nil { // a second call does nothing
		t.Fatal(err)
	}
	if n, _ := d.DelayedSize(ctx, tube); n != 1 {
		t.Fatalf("delayed = %d", n)
	}
	if j, _ := d.Pop(ctx, tube); j != nil {
		t.Fatal("popped a delayed job")
	}
	time.Sleep(1200 * time.Millisecond)
	raw, err = d.Pop(ctx, tube)
	if err != nil || raw == nil || raw.Attempts() != 2 {
		t.Fatalf("second pop = %v %v", raw, err)
	}
	// testDeleteRemovesTheJobFromBeanstalkd.
	if err := raw.Delete(ctx); err != nil {
		t.Fatal(err)
	}
	if n, _ := d.Size(ctx, tube); n != 0 {
		t.Fatalf("size after delete = %d", n)
	}
}

// Source: QueueBeanstalkdQueueTest::testDelayedPushProperlyPushesJobOntoBeanstalkd,
// testBlockingPopProperlyPopsJobOffOfBeanstalkd,
// testDeleteProperlyRemoveJobsOffBeanstalkd and
// QueueBeanstalkdJobTest::testBuryProperlyBuryTheJobFromBeanstalkd.
func TestDelayBlockBury(t *testing.T) {
	d, tube := integration(t, Config{BlockFor: 3 * time.Second})
	ctx := context.Background()
	if _, err := d.Push(ctx, tube, []byte("later"), 1500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if n, _ := d.DelayedSize(ctx, tube); n != 1 {
		t.Fatalf("delayed = %d", n)
	}
	start := time.Now()
	raw, err := d.Pop(ctx, tube) // blocks until the delay (2s, rounded up) passes
	if err != nil || raw == nil {
		t.Fatalf("blocking pop = %v %v", raw, err)
	}
	if time.Since(start) < time.Second {
		t.Fatalf("popped after %s", time.Since(start))
	}
	j := raw.(*Job)
	if err := j.Bury(ctx); err != nil {
		t.Fatal(err)
	}
	stats, err := d.TubeStats(ctx, tube)
	if err != nil || stats["current-jobs-buried"] != "1" {
		t.Fatalf("stats = %v %v", stats, err)
	}
	// deleteMessage removes a job by id.
	id, _ := d.Push(ctx, tube, []byte("x"), 0)
	if err := d.DeleteMessage(ctx, id); err != nil {
		t.Fatal(err)
	}
	if n, _ := d.PendingSize(ctx, tube); n != 0 {
		t.Fatalf("pending after deleteMessage = %d", n)
	}
	// A cancelled ctx ends a blocking pop.
	cctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if _, err := d.Pop(cctx, tube); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancelled pop = %v", err)
	}
	// The pool still works afterwards.
	if _, err := d.Push(ctx, tube, []byte("y"), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Push(ctx, "bad tube name!", []byte("y"), 0); err == nil {
		t.Fatal("bad tube: no error")
	}
}

type recordJob struct {
	N int `json:"n"`
}

var handled atomic.Int64

func (j *recordJob) Handle(context.Context) error {
	handled.Add(int64(j.N))
	return nil
}

// A job pushed through a queue connection runs from beanstalkd: the
// driver registered on a queue manager.
func TestThroughManager(t *testing.T) {
	_, tube := integration(t, Config{})
	queue.Register[*recordJob]("beanstalkd-test-record")
	host, port := os.Getenv("GOLARA_BEANSTALKD_ADDR"), 11300
	for i := len(host) - 1; i >= 0; i-- {
		if host[i] == ':' {
			port, _ = strconv.Atoi(host[i+1:])
			host = host[:i]
			break
		}
	}
	m := queue.NewManager(queue.Config{Default: "bt", Connections: map[string]map[string]any{
		"bt": {"driver": "beanstalkd", "host": host, "port": port, "queue": tube},
	}})
	Register(m)
	t.Cleanup(func() { _ = m.Close() })
	c, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := c.Push(ctx, &recordJob{N: 7}, ""); err != nil {
		t.Fatal(err)
	}
	job, err := c.Pop(ctx, "")
	if err != nil || job == nil {
		t.Fatalf("pop = %v %v", job, err)
	}
	if job.CommandName() != "beanstalkd-test-record" || job.Queue() != tube {
		t.Fatalf("job = %s on %s", job.CommandName(), job.Queue())
	}
	w := queue.NewWorker(m, queue.WorkerOptions{})
	before := handled.Load()
	if err := w.Process(ctx, "bt", job); err != nil {
		t.Fatal(err)
	}
	if handled.Load()-before != 7 {
		t.Fatal("job did not run")
	}
	if n, _ := c.Size(ctx, ""); n != 0 {
		t.Fatalf("size after run = %d", n)
	}
}

package queue

import (
	"container/heap"
	"context"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/concurrency"
	"github.com/samehelhawary/golara-framework/errors"
)

func safeFire(ctx context.Context, j *Job) (err error) {
	defer errors.Recover(&err)
	return j.fire(ctx)
}

// syncDriver runs jobs at once, in the caller's goroutine and ctx. A job
// runs once: its Tries and Backoff are not applied, because there is no
// queue to release it back to. An attempt that fails marks the job failed
// (Failed runs, JobFailed is dispatched) and its error is returned to the
// caller, as with the source framework's sync driver.
type syncDriver struct{}

func (syncDriver) pushNow(ctx context.Context, c *Connection, job Handler, t *jobType, queue string) error {
	return c.runNow(ctx, job, t, queue)
}
func (syncDriver) Push(context.Context, string, []byte, time.Duration) (string, error) {
	return "", nil
}
func (syncDriver) Pop(context.Context, string) (RawJob, error) { return nil, nil }
func (syncDriver) Size(context.Context, string) (int64, error) { return 0, nil }

// nullDriver drops jobs.
type nullDriver struct{}

func (nullDriver) pushNow(context.Context, *Connection, Handler, *jobType, string) error { return nil }
func (nullDriver) Push(context.Context, string, []byte, time.Duration) (string, error) {
	return "", nil
}
func (nullDriver) Pop(context.Context, string) (RawJob, error) { return nil, nil }
func (nullDriver) Size(context.Context, string) (int64, error) { return 0, nil }

// backgroundDriver runs jobs at once on their own goroutine, at most
// cap(sem) at a time; errors are reported. The source framework runs them
// in a separate PHP process after the response.
type backgroundDriver struct {
	sem chan struct{}
	wg  sync.WaitGroup
}

func (b *backgroundDriver) pushNow(ctx context.Context, c *Connection, job Handler, t *jobType, queue string) error {
	b.sem <- struct{}{}
	b.wg.Add(1)
	dctx := context.WithoutCancel(ctx)
	go func() {
		defer b.wg.Done()
		defer func() { <-b.sem }()
		c.m.report(dctx, c.runNow(dctx, job, t, queue))
	}()
	return nil
}

// Wait waits for the running jobs; for tests and shutdown.
func (b *backgroundDriver) Wait() { b.wg.Wait() }

// Close waits for the running jobs.
func (b *backgroundDriver) Close() error { b.wg.Wait(); return nil }

func (*backgroundDriver) Push(context.Context, string, []byte, time.Duration) (string, error) {
	return "", nil
}
func (*backgroundDriver) Pop(context.Context, string) (RawJob, error) { return nil, nil }
func (*backgroundDriver) Size(context.Context, string) (int64, error) { return 0, nil }

// deferredDriver runs jobs after the response, with concurrency.Defer.
type deferredDriver struct{}

func (deferredDriver) pushNow(ctx context.Context, c *Connection, job Handler, t *jobType, queue string) error {
	concurrency.Defer(ctx, func(ctx context.Context) error { return c.runNow(ctx, job, t, queue) })
	return nil
}
func (deferredDriver) Push(context.Context, string, []byte, time.Duration) (string, error) {
	return "", nil
}
func (deferredDriver) Pop(context.Context, string) (RawJob, error) { return nil, nil }
func (deferredDriver) Size(context.Context, string) (int64, error) { return 0, nil }

// MemoryDriver is an in-process queue: jobs live in memory and are lost
// when the process ends. It is a Go addition for tests and development
// (the "memory" driver); reserved jobs that are neither deleted nor
// released stay reserved.
type MemoryDriver struct {
	now    func() time.Time
	mu     sync.Mutex
	queues map[string]*memQueue
	seq    atomic.Int64
}

type memQueue struct {
	ready    []*memJob
	delayed  memHeap
	reserved map[string]*memJob
}

type memJob struct {
	id       string
	body     []byte
	attempts int
	at       time.Time
	d        *MemoryDriver
	queue    string
}

// NewMemoryDriver returns an empty memory queue using now as its clock
// (time.Now when nil).
func NewMemoryDriver(now func() time.Time) *MemoryDriver {
	if now == nil {
		now = time.Now
	}
	return &MemoryDriver{now: now, queues: map[string]*memQueue{}}
}

func (d *MemoryDriver) q(name string) *memQueue {
	q := d.queues[name]
	if q == nil {
		q = &memQueue{reserved: map[string]*memJob{}}
		d.queues[name] = q
	}
	return q
}

// Push stores payload.
func (d *MemoryDriver) Push(_ context.Context, queue string, payload []byte, delay time.Duration) (string, error) {
	j := &memJob{id: strconv.FormatInt(d.seq.Add(1), 10), body: payload, d: d, queue: queue}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.put(j, delay)
	return j.id, nil
}

func (d *MemoryDriver) put(j *memJob, delay time.Duration) {
	q := d.q(j.queue)
	if delay > 0 {
		j.at = d.now().Add(delay)
		heap.Push(&q.delayed, j)
		return
	}
	q.ready = append(q.ready, j)
}

// Pop reserves the oldest available job.
func (d *MemoryDriver) Pop(_ context.Context, queue string) (RawJob, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	q := d.q(queue)
	now := d.now()
	for len(q.delayed) > 0 && !q.delayed[0].at.After(now) {
		q.ready = append(q.ready, heap.Pop(&q.delayed).(*memJob))
	}
	if len(q.ready) == 0 {
		return nil, nil
	}
	j := q.ready[0]
	q.ready[0] = nil
	q.ready = q.ready[1:]
	j.attempts++
	q.reserved[j.id] = j
	return j, nil
}

// Size counts the ready, delayed and reserved jobs of queue.
func (d *MemoryDriver) Size(_ context.Context, queue string) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	q := d.q(queue)
	return int64(len(q.ready) + len(q.delayed) + len(q.reserved)), nil
}

func (j *memJob) ID() string    { return j.id }
func (j *memJob) Body() []byte  { return j.body }
func (j *memJob) Attempts() int { return j.attempts }

func (j *memJob) Delete(context.Context) error {
	j.d.mu.Lock()
	delete(j.d.q(j.queue).reserved, j.id)
	j.d.mu.Unlock()
	return nil
}

func (j *memJob) Release(_ context.Context, delay time.Duration) error {
	j.d.mu.Lock()
	defer j.d.mu.Unlock()
	q := j.d.q(j.queue)
	if _, ok := q.reserved[j.id]; !ok {
		return nil
	}
	delete(q.reserved, j.id)
	j.d.put(j, delay)
	return nil
}

type memHeap []*memJob

func (h memHeap) Len() int           { return len(h) }
func (h memHeap) Less(i, k int) bool { return h[i].at.Before(h[k].at) }
func (h memHeap) Swap(i, k int)      { h[i], h[k] = h[k], h[i] }
func (h *memHeap) Push(x any)        { *h = append(*h, x.(*memJob)) }
func (h *memHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	old[len(old)-1] = nil
	*h = old[:len(old)-1]
	return x
}

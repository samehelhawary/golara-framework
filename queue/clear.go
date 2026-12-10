package queue

import (
	"context"
	"time"
)

// Clearer is a driver whose queues can be emptied, the source framework's
// ClearableQueue, used by queue:clear.
type Clearer interface {
	// Clear deletes the jobs of queue and returns how many it deleted.
	Clear(ctx context.Context, queue string) (int64, error)
}

// Monitorable is a driver that reports the parts of a queue's size, shown
// by queue:monitor.
type Monitorable interface {
	// PendingSize counts the jobs ready to run.
	PendingSize(ctx context.Context, queue string) (int64, error)
	// DelayedSize counts the jobs waiting for their delay.
	DelayedSize(ctx context.Context, queue string) (int64, error)
	// ReservedSize counts the jobs being run.
	ReservedSize(ctx context.Context, queue string) (int64, error)
	// OldestPending returns when the oldest ready job was created; false
	// when there is none.
	OldestPending(ctx context.Context, queue string) (time.Time, bool, error)
}

// Clear deletes every job of queue: ready, delayed and reserved.
func (d *MemoryDriver) Clear(_ context.Context, queue string) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	q := d.q(queue)
	n := int64(len(q.ready) + len(q.delayed) + len(q.reserved))
	delete(d.queues, queue)
	return n, nil
}

// PendingSize counts the ready jobs, delayed ones whose time has come
// included.
func (d *MemoryDriver) PendingSize(_ context.Context, queue string) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	q := d.q(queue)
	n, now := int64(len(q.ready)), d.now()
	for _, j := range q.delayed {
		if !j.at.After(now) {
			n++
		}
	}
	return n, nil
}

// DelayedSize counts the jobs still waiting for their delay.
func (d *MemoryDriver) DelayedSize(_ context.Context, queue string) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var n int64
	now := d.now()
	for _, j := range d.q(queue).delayed {
		if j.at.After(now) {
			n++
		}
	}
	return n, nil
}

// ReservedSize counts the reserved jobs.
func (d *MemoryDriver) ReservedSize(_ context.Context, queue string) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return int64(len(d.q(queue).reserved)), nil
}

// OldestPending returns the creation time of the oldest ready job, read
// from its payload's createdAt.
func (d *MemoryDriver) OldestPending(_ context.Context, queue string) (time.Time, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	q := d.q(queue)
	if len(q.ready) == 0 {
		return time.Time{}, false, nil
	}
	p, err := DecodePayload(q.ready[0].body)
	if err != nil || p.CreatedAt == 0 {
		return time.Time{}, false, nil //nolint:nilerr // a raw payload has no creation time
	}
	return time.Unix(p.CreatedAt, 0), true, nil
}

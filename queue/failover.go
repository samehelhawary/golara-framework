package queue

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

// FailedOver (the source framework's QueueFailedOver) is dispatched when a
// failover connection could not push a job onto one of its connections and
// tried the next one. It fires once per connection until that connection
// works again.
type FailedOver struct {
	// ConnectionName is the connection that failed.
	ConnectionName string
	// Job is the job that was pushed.
	Job Handler
	// Err is why the connection failed.
	Err error
}

// jobPusher is a driver that pushes jobs itself instead of storing
// payloads: the failover driver hands them to other connections.
type jobPusher interface {
	pushJob(ctx context.Context, job Handler, o PushOptions) (string, error)
}

// ErrAllFailoverConnectionsFailed is returned when a failover connection
// has no connections.
var ErrAllFailoverConnectionsFailed = errors.New("queue: all failover queue connections failed")

// FailoverDriver is the source framework's FailoverQueue: pushes try its
// connections in order until one succeeds; pops, sizes and clears use the
// first connection.
type FailoverDriver struct {
	m           *Manager
	connections []string

	mu      sync.Mutex
	failing []string
}

// NewFailoverDriver returns a failover queue over the named connections
// of m.
func NewFailoverDriver(m *Manager, connections []string) *FailoverDriver {
	return &FailoverDriver{m: m, connections: connections}
}

func failoverFactory(c DriverConfig) (Driver, error) {
	var names []string
	switch v := c.Options["connections"].(type) {
	case []string:
		names = v
	case []any:
		for _, n := range v {
			s, ok := n.(string)
			if !ok {
				return nil, fmt.Errorf("queue: the [%s] failover connections must be names", c.Name)
			}
			names = append(names, s)
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("queue: the [%s] failover connection has no connections", c.Name)
	}
	if slices.Contains(names, c.Name) {
		return nil, fmt.Errorf("queue: the [%s] failover connection lists itself", c.Name)
	}
	return NewFailoverDriver(c.Manager, names), nil
}

func (d *FailoverDriver) first() (*Connection, error) {
	return d.m.Connection(d.connections[0])
}

// attempt runs fn on each connection in order until one succeeds. With a
// job, a connection's first failure dispatches FailedOver.
func (d *FailoverDriver) attempt(ctx context.Context, job Handler, fn func(c *Connection) (string, error)) (string, error) {
	var last error
	var failed []string
	defer func() {
		d.mu.Lock()
		d.failing = failed
		d.mu.Unlock()
	}()
	for _, name := range d.connections {
		c, err := d.m.Connection(name)
		var id string
		if err == nil {
			id, err = fn(c)
		}
		if err == nil {
			return id, nil
		}
		last = err
		failed = append(failed, name)
		if job != nil {
			d.mu.Lock()
			known := slices.Contains(d.failing, name)
			d.mu.Unlock()
			if !known {
				emit(ctx, d.m, FailedOver{ConnectionName: name, Job: job, Err: err})
			}
		}
	}
	if last == nil {
		last = ErrAllFailoverConnectionsFailed
	}
	return "", last
}

func (d *FailoverDriver) pushJob(ctx context.Context, job Handler, o PushOptions) (string, error) {
	return d.attempt(ctx, job, func(c *Connection) (string, error) { return c.PushJob(ctx, job, o) })
}

// Push pushes a raw payload onto the first connection that takes it.
func (d *FailoverDriver) Push(ctx context.Context, queue string, payload []byte, delay time.Duration) (string, error) {
	return d.attempt(ctx, nil, func(c *Connection) (string, error) {
		return c.driver.Push(ctx, queue, payload, delay)
	})
}

// Pop pops from the first connection.
func (d *FailoverDriver) Pop(ctx context.Context, queue string) (RawJob, error) {
	c, err := d.first()
	if err != nil {
		return nil, err
	}
	return c.driver.Pop(ctx, queue)
}

// Size counts the jobs of the first connection.
func (d *FailoverDriver) Size(ctx context.Context, queue string) (int64, error) {
	c, err := d.first()
	if err != nil {
		return 0, err
	}
	return c.driver.Size(ctx, queue)
}

// Clear clears the queue of the first connection.
func (d *FailoverDriver) Clear(ctx context.Context, queue string) (int64, error) {
	c, err := d.first()
	if err != nil {
		return 0, err
	}
	cl, ok := c.driver.(Clearer)
	if !ok {
		return 0, fmt.Errorf("queue: the [%s] connection does not support clearing queues", c.name)
	}
	return cl.Clear(ctx, queue)
}

func (d *FailoverDriver) monitor() (Monitorable, error) {
	c, err := d.first()
	if err != nil {
		return nil, err
	}
	m, ok := c.driver.(Monitorable)
	if !ok {
		return nil, fmt.Errorf("queue: the [%s] connection does not report queue sizes", c.name)
	}
	return m, nil
}

// PendingSize counts the ready jobs of the first connection.
func (d *FailoverDriver) PendingSize(ctx context.Context, queue string) (int64, error) {
	m, err := d.monitor()
	if err != nil {
		return 0, err
	}
	return m.PendingSize(ctx, queue)
}

// DelayedSize counts the delayed jobs of the first connection.
func (d *FailoverDriver) DelayedSize(ctx context.Context, queue string) (int64, error) {
	m, err := d.monitor()
	if err != nil {
		return 0, err
	}
	return m.DelayedSize(ctx, queue)
}

// ReservedSize counts the reserved jobs of the first connection.
func (d *FailoverDriver) ReservedSize(ctx context.Context, queue string) (int64, error) {
	m, err := d.monitor()
	if err != nil {
		return 0, err
	}
	return m.ReservedSize(ctx, queue)
}

// OldestPending returns when the oldest ready job of the first connection
// was created.
func (d *FailoverDriver) OldestPending(ctx context.Context, queue string) (time.Time, bool, error) {
	m, err := d.monitor()
	if err != nil {
		return time.Time{}, false, err
	}
	return m.OldestPending(ctx, queue)
}

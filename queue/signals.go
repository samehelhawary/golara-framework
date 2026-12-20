package queue

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/crypt"
)

// The cache keys of the queue signals, the source framework's.
const (
	// RestartKey holds the time of the last queue:restart.
	RestartKey = "illuminate:queue:restart"
	// PausedAllKey pauses every queue of every connection.
	PausedAllKey = "illuminate:queues:paused"
	// pausedPrefix + "{connection}:{queue}" pauses one queue.
	pausedPrefix = "illuminate:queue:paused:"
)

var restartable, pausable atomic.Bool

func init() {
	restartable.Store(true)
	pausable.Store(true)
}

// Restartable reports whether workers watch the restart signal and
// queue:restart may send it, the source framework's Worker::$restartable.
// It is true unless SetRestartable turned it off.
func Restartable() bool { return restartable.Load() }

// SetRestartable turns the restart signal on or off for the process and
// returns the previous setting. It is process-wide: not for parallel
// tests.
func SetRestartable(on bool) bool { return restartable.Swap(on) }

// Pausable reports whether workers skip paused queues and queue:pause may
// pause them, the source framework's Worker::$pausable. It is true unless
// SetPausable turned it off.
func Pausable() bool { return pausable.Load() }

// SetPausable turns queue pausing on or off for the process and returns
// the previous setting. It is process-wide: not for parallel tests.
func SetPausable(on bool) bool { return pausable.Swap(on) }

// ErrNoCache is returned by the signals and unique jobs when the manager
// has no cache store (WithCache).
var ErrNoCache = errors.New("queue: no cache store configured")

// signalState is the manager's cache and encrypter.
type signalState struct {
	cacheF func() (cache.LockStore, error)
	encF   func() (*crypt.Encrypter, error)

	once  sync.Once
	store cache.LockStore
	err   error
}

// WithCache gives the manager the cache store for unique jobs,
// MaxExceptions, job middleware and the restart and pause signals; fn is
// called once, when the store is first needed.
func WithCache(fn func() (cache.LockStore, error)) Option {
	return func(m *Manager) { m.sig.cacheF = fn }
}

// WithEncrypter gives the manager the encrypter for ShouldBeEncrypted
// jobs, called each time one is encoded or decoded.
func WithEncrypter(fn func() (*crypt.Encrypter, error)) Option {
	return func(m *Manager) { m.sig.encF = fn }
}

// Cache returns the manager's cache store, or ErrNoCache.
func (m *Manager) Cache() (cache.LockStore, error) {
	if m.sig.cacheF == nil {
		return nil, ErrNoCache
	}
	m.sig.once.Do(func() { m.sig.store, m.sig.err = m.sig.cacheF() })
	return m.sig.store, m.sig.err
}

// Report reports an error that cannot be returned, through the manager's
// reporter (WithReporter).
func (m *Manager) Report(ctx context.Context, err error) { m.report(ctx, err) }

// truthy reads a cached flag: PHP stores true as "b:1;" or "1".
func truthy(v []byte) bool {
	s := string(v)
	return s != "" && s != "0" && s != "b:0;" && s != "N;" && s != "s:0:\"\";"
}

// Restart broadcasts the restart signal: running workers stop after
// their current job (queue:restart).
func (m *Manager) Restart(ctx context.Context) error {
	c, err := m.Cache()
	if err != nil {
		return err
	}
	return c.Put(ctx, RestartKey, []byte(strconv.FormatInt(m.clock().Unix(), 10)), 0)
}

// lastRestart returns the restart signal's value ("" when none).
func (m *Manager) lastRestart(ctx context.Context) string {
	if !Restartable() {
		return ""
	}
	c, err := m.Cache()
	if err != nil {
		return ""
	}
	v, ok, err := c.Get(ctx, RestartKey)
	if err != nil {
		if ctx.Err() == nil { // not the worker being stopped
			m.report(ctx, err)
		}
		return ""
	}
	if !ok {
		return ""
	}
	return string(v)
}

// QueuePaused is dispatched when a queue is paused; TTL is zero for a
// pause without end.
type QueuePaused struct { //nolint:revive // the source framework's event name
	Connection string
	Queue      string
	TTL        time.Duration
}

// QueueResumed is dispatched when a queue is resumed.
type QueueResumed struct { //nolint:revive // the source framework's event name
	Connection string
	Queue      string
}

// QueuesPaused is dispatched when every queue is paused.
type QueuesPaused struct{}

// QueuesResumed is dispatched when every queue is resumed.
type QueuesResumed struct{}

// WorkerQueuePaused is dispatched by a worker that sees one of its queues
// paused.
type WorkerQueuePaused struct {
	Connection string
	Queue      string
}

// WorkerQueueResumed is dispatched by a worker that sees one of its
// queues resumed.
type WorkerQueueResumed struct {
	Connection string
	Queue      string
}

// UniqueJobSkipped is dispatched when a unique job is not dispatched
// because its lock is held.
type UniqueJobSkipped struct {
	Job Handler
}

func pausedKey(connection, queue string) string { return pausedPrefix + connection + ":" + queue }

// Pause pauses queue on connection until it is resumed: workers skip it.
func (m *Manager) Pause(ctx context.Context, connection, queue string) error {
	return m.pause(ctx, connection, queue, 0)
}

// PauseFor pauses queue on connection for ttl.
func (m *Manager) PauseFor(ctx context.Context, connection, queue string, ttl time.Duration) error {
	return m.pause(ctx, connection, queue, ttl)
}

func (m *Manager) pause(ctx context.Context, connection, queue string, ttl time.Duration) error {
	c, err := m.Cache()
	if err != nil {
		return err
	}
	if err := c.Put(ctx, pausedKey(connection, queue), []byte("1"), ttl); err != nil {
		return err
	}
	emit(ctx, m, QueuePaused{Connection: connection, Queue: queue, TTL: ttl})
	return nil
}

// PauseAll pauses every queue of every connection.
func (m *Manager) PauseAll(ctx context.Context) error {
	c, err := m.Cache()
	if err != nil {
		return err
	}
	if err := c.Put(ctx, PausedAllKey, []byte("1"), 0); err != nil {
		return err
	}
	emit(ctx, m, QueuesPaused{})
	return nil
}

// Resume resumes queue on connection.
func (m *Manager) Resume(ctx context.Context, connection, queue string) error {
	c, err := m.Cache()
	if err != nil {
		return err
	}
	if _, err := c.Forget(ctx, pausedKey(connection, queue)); err != nil {
		return err
	}
	emit(ctx, m, QueueResumed{Connection: connection, Queue: queue})
	return nil
}

// ResumeAll lifts PauseAll.
func (m *Manager) ResumeAll(ctx context.Context) error {
	c, err := m.Cache()
	if err != nil {
		return err
	}
	if _, err := c.Forget(ctx, PausedAllKey); err != nil {
		return err
	}
	emit(ctx, m, QueuesResumed{})
	return nil
}

// IsPaused reports whether queue on connection is paused, alone or with
// every queue.
func (m *Manager) IsPaused(ctx context.Context, connection, queue string) (bool, error) {
	c, err := m.Cache()
	if err != nil {
		return false, err
	}
	for _, k := range []string{PausedAllKey, pausedKey(connection, queue)} {
		v, ok, err := c.Get(ctx, k)
		if err != nil {
			return false, err
		}
		if ok && truthy(v) {
			return true, nil
		}
	}
	return false, nil
}

// PausedQueues returns those of queues that are paused on connection.
func (m *Manager) PausedQueues(ctx context.Context, connection string, queues []string) ([]string, error) {
	c, err := m.Cache()
	if err != nil {
		return nil, err
	}
	v, ok, err := c.Get(ctx, PausedAllKey)
	if err != nil {
		return nil, err
	}
	if ok && truthy(v) {
		return append([]string(nil), queues...), nil
	}
	var out []string
	for _, q := range queues {
		v, ok, err := c.Get(ctx, pausedKey(connection, q))
		if err != nil {
			return nil, err
		}
		if ok && truthy(v) {
			out = append(out, q)
		}
	}
	return out, nil
}

// The MaxExceptions counters.
const (
	exceptionsPrefix = "job-exceptions:"
	processingPrefix = "job-processing:"
)

// countException counts an exception of job toward its MaxExceptions and
// reports whether the limit is reached (the counter is then removed).
func (m *Manager) countException(ctx context.Context, j *Job) (bool, error) {
	maxExceptions := j.MaxExceptions()
	uuid := j.UUID()
	if maxExceptions <= 0 || uuid == "" {
		return false, nil
	}
	c, err := m.Cache()
	if errors.Is(err, ErrNoCache) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	key := exceptionsPrefix + uuid
	if _, ok, err := c.Get(ctx, key); err != nil {
		return false, err
	} else if !ok {
		if err := c.Put(ctx, key, []byte("0"), 24*time.Hour); err != nil {
			return false, err
		}
	}
	n, err := c.Increment(ctx, key, 1)
	if err != nil {
		return false, err
	}
	if int64(maxExceptions) <= n {
		_, err := c.Forget(ctx, key)
		return true, err
	}
	return false, nil
}

// markProcessing records that an attempt of a job that counts crashes
// started; false when the previous attempt's marker is still there (it
// never finished).
func (m *Manager) markProcessing(ctx context.Context, j *Job) (bool, error) {
	c, err := m.Cache()
	if err != nil {
		return true, nil //nolint:nilerr // without a cache, crashes are not counted
	}
	return c.Add(ctx, processingPrefix+j.UUID(), []byte("1"), 24*time.Hour)
}

func (m *Manager) forgetProcessing(ctx context.Context, j *Job) {
	c, err := m.Cache()
	if err != nil {
		return
	}
	if _, err := c.Forget(ctx, processingPrefix+j.UUID()); err != nil {
		m.report(ctx, err)
	}
}

func (j *Job) countsCrashes() bool {
	return j.p().CountCrashesAsExceptions && j.MaxExceptions() > 0 && j.UUID() != ""
}

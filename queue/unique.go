package queue

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
)

// ShouldBeUnique marks a job of which only one may be queued at a time:
// dispatching it while the lock of another with the same UniqueID is held
// is skipped. The lock is released when the job is done or fails for good.
type ShouldBeUnique interface {
	ShouldBeUnique()
}

// ShouldBeUniqueUntilProcessing is a unique job whose lock is released
// when it starts running, instead of when it is done.
type ShouldBeUniqueUntilProcessing interface {
	ShouldBeUnique
	ShouldBeUniqueUntilProcessing()
}

// UniqueIDer gives a unique job its id: jobs with different ids are not
// unique to each other. Without it the id is "".
type UniqueIDer interface {
	UniqueID() string
}

// UniqueForer bounds how long a unique job's lock is held; without it the
// lock is held until it is released.
type UniqueForer interface {
	UniqueFor() time.Duration
}

// UniqueViaer chooses where a unique job's lock is kept; without it, or
// when it returns nil, the manager's cache store (WithCache).
type UniqueViaer interface {
	UniqueVia() cache.LockProvider
}

// The payload fields that carry a unique job's lock to the worker, the
// source framework's uniqueLockOwner property and the hidden context
// entries it uses when the job cannot be decoded.
const (
	uniqueKeyField   = "uniqueLockKey"
	uniqueOwnerField = "uniqueLockOwner"
)

// UniqueLockKey returns the lock key of a unique job: the source
// framework's "laravel_unique_job:{job}:{uniqueId}", with the job's
// registered name in place of its class.
func UniqueLockKey(job Handler) (string, error) {
	t, err := typeOf(nil, job)
	if err != nil {
		return "", err
	}
	id := ""
	if u, ok := job.(UniqueIDer); ok {
		id = u.UniqueID()
	}
	return "laravel_unique_job:" + t.name + ":" + id, nil
}

func isUnique(h Handler) bool {
	_, ok := h.(ShouldBeUnique)
	return ok
}

func isUniqueUntilProcessing(h Handler) bool {
	_, ok := h.(ShouldBeUniqueUntilProcessing)
	return ok
}

// uniqueProvider is the job's lock provider.
func (m *Manager) uniqueProvider(job Handler) (cache.LockProvider, error) {
	if v, ok := job.(UniqueViaer); ok {
		if p := v.UniqueVia(); p != nil {
			return p, nil
		}
	}
	return m.Cache()
}

// UniqueLock is a held lock of a unique job, from AcquireUniqueLock.
type UniqueLock struct {
	Key   string
	Owner string
	// taken is set once a payload carried the lock.
	taken atomic.Bool
}

// uniqueCtxKey carries the lock of the job being dispatched to its
// payload.
type uniqueCtxKey struct{}

// WithUniqueLock returns ctx carrying l to the payload of the next job
// pushed with it: only the first payload built takes it.
func WithUniqueLock(ctx context.Context, l *UniqueLock) context.Context {
	if l == nil {
		return ctx
	}
	return context.WithValue(ctx, uniqueCtxKey{}, l)
}

// takeUniqueLock writes the lock in ctx into p, once.
func takeUniqueLock(ctx context.Context, p *Payload) {
	l, _ := ctx.Value(uniqueCtxKey{}).(*UniqueLock)
	if l == nil || !l.taken.CompareAndSwap(false, true) {
		return
	}
	k, _ := json.Marshal(l.Key)
	o, _ := json.Marshal(l.Owner)
	p.Set(uniqueKeyField, k)
	p.Set(uniqueOwnerField, o)
}

// AcquireUniqueLock takes the lock of a ShouldBeUnique job before it is
// dispatched, the source framework's UniqueLock::acquire. It returns nil
// for a job that is not unique, and acquired false when another holds
// the lock (UniqueJobSkipped is then dispatched).
func (m *Manager) AcquireUniqueLock(ctx context.Context, job Handler) (l *UniqueLock, acquired bool, err error) {
	if !isUnique(job) {
		return nil, true, nil
	}
	key, err := UniqueLockKey(job)
	if err != nil {
		return nil, false, err
	}
	p, err := m.uniqueProvider(job)
	if err != nil {
		return nil, false, err
	}
	var ttl time.Duration
	if f, ok := job.(UniqueForer); ok {
		ttl = f.UniqueFor()
	}
	lock := p.Lock(key, ttl)
	ok, err := lock.Get(ctx)
	if err != nil {
		return nil, false, err
	}
	if !ok {
		emit(ctx, m, UniqueJobSkipped{Job: job})
		return nil, false, nil
	}
	return &UniqueLock{Key: key, Owner: lock.Owner()}, true, nil
}

// ReleaseUniqueLock releases the lock of a unique job: by its owner when
// known, otherwise whoever holds it.
func (m *Manager) ReleaseUniqueLock(ctx context.Context, job Handler, l *UniqueLock) error {
	if !isUnique(job) {
		return nil
	}
	p, err := m.uniqueProvider(job)
	if err != nil {
		return err
	}
	key, owner := "", ""
	if l != nil {
		key, owner = l.Key, l.Owner
	}
	if key == "" {
		if key, err = UniqueLockKey(job); err != nil {
			return err
		}
	}
	if owner != "" {
		_, err = p.RestoreLock(key, owner).Release(ctx)
		return err
	}
	return p.Lock(key, 0).ForceRelease(ctx)
}

// uniqueFromPayload reads the lock the payload carries.
func (j *Job) uniqueFromPayload() *UniqueLock {
	p := j.p()
	var l UniqueLock
	if v, ok := p.Get(uniqueKeyField); ok {
		_ = json.Unmarshal(v, &l.Key)
	}
	if v, ok := p.Get(uniqueOwnerField); ok {
		_ = json.Unmarshal(v, &l.Owner)
	}
	if l.Key == "" && l.Owner == "" {
		return nil
	}
	return &l
}

// releaseUnique releases the lock of a unique job h, reporting errors.
// attributable limits it, as for the source framework's
// ShouldBeUniqueUntilProcessing, to a lock this job can be sure is its
// own: on the first attempt, or with a known owner.
func (j *Job) releaseUnique(ctx context.Context, h Handler, attributable bool) {
	if !isUnique(h) {
		return
	}
	l := j.uniqueFromPayload()
	if attributable && j.Attempts() > 1 && (l == nil || l.Owner == "") {
		return
	}
	if err := j.conn.m.ReleaseUniqueLock(ctx, h, l); err != nil {
		j.conn.m.report(ctx, err)
	}
}

// releaseUniqueFromPayload releases the lock the payload carries when
// the job cannot be decoded (its models are gone), from the default
// cache store.
func (j *Job) releaseUniqueFromPayload(ctx context.Context) {
	l := j.uniqueFromPayload()
	if l == nil || l.Key == "" {
		return
	}
	c, err := j.conn.m.Cache()
	if err != nil {
		return
	}
	if l.Owner != "" {
		_, err = c.RestoreLock(l.Key, l.Owner).Release(ctx)
	} else {
		err = c.Lock(l.Key, 0).ForceRelease(ctx)
	}
	if err != nil {
		j.conn.m.report(ctx, err)
	}
}

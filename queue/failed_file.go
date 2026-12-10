package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
)

// FileFailedJobProvider stores failed jobs in a JSON file, newest first,
// keeping the latest limit of them: the source framework's
// FileFailedJobProvider, in its file format, so a file written by either
// framework can be read by the other. Ids are the jobs' UUIDs.
//
// Changes are serialized within the process; with WithLocks they also
// take the lock "laravel-failed-jobs" of a cache store, as the source
// framework does with its file cache, for processes that share the file.
type FileFailedJobProvider struct {
	path  string
	limit int
	locks func() cache.LockProvider
	now   func() time.Time
	mu    sync.Mutex
}

// fileFailedJob is a job in the file.
type fileFailedJob struct {
	ID                string `json:"id"`
	Connection        string `json:"connection"`
	Queue             string `json:"queue"`
	Payload           string `json:"payload"`
	Exception         string `json:"exception"`
	FailedAt          string `json:"failed_at"`
	FailedAtTimestamp int64  `json:"failed_at_timestamp"`
}

// NewFileFailedJobProvider stores failed jobs in the file at path, keeping
// the latest limit (100 when limit is 0 or less).
func NewFileFailedJobProvider(path string, limit int) *FileFailedJobProvider {
	if limit <= 0 {
		limit = 100
	}
	return &FileFailedJobProvider{path: path, limit: limit, now: time.Now}
}

// WithLocks makes changes take a lock of the store locks returns.
func (p *FileFailedJobProvider) WithLocks(locks func() cache.LockProvider) *FileFailedJobProvider {
	p.locks = locks
	return p
}

// WithClock sets the provider's clock (time.Now by default).
func (p *FileFailedJobProvider) WithClock(now func() time.Time) *FileFailedJobProvider {
	if now != nil {
		p.now = now
	}
	return p
}

// Path is the file's path.
func (p *FileFailedJobProvider) Path() string { return p.path }

// lock runs fn holding the provider's locks.
func (p *FileFailedJobProvider) lock(ctx context.Context, fn func() error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	var store cache.LockProvider
	if p.locks != nil {
		store = p.locks()
	}
	if store == nil {
		return fn()
	}
	l := store.Lock("laravel-failed-jobs", 5*time.Second)
	return cache.BlockWith(ctx, l, 10*time.Second, func(context.Context) error { return fn() })
}

func (p *FileFailedJobProvider) read() ([]fileFailedJob, error) {
	b, err := os.ReadFile(p.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return nil, nil
	}
	var jobs []fileFailedJob
	if json.Unmarshal(b, &jobs) != nil {
		// The source framework reads anything but a list as no jobs.
		return nil, nil
	}
	return jobs, nil
}

func (p *FileFailedJobProvider) write(jobs []fileFailedJob) error {
	if jobs == nil {
		jobs = []fileFailedJob{}
	}
	b, err := json.MarshalIndent(jobs, "", "    ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o750); err != nil {
		return err
	}
	return os.WriteFile(p.path, b, 0o600)
}

// Log prepends the failed job, dropping the oldest beyond the limit.
func (p *FileFailedJobProvider) Log(ctx context.Context, connection, queue string, payload []byte, err error) (string, error) {
	id := payloadUUID(payload)
	lerr := p.lock(ctx, func() error {
		jobs, rerr := p.read()
		if rerr != nil {
			return rerr
		}
		now := p.now()
		jobs = append([]fileFailedJob{{
			ID:                id,
			Connection:        connection,
			Queue:             queue,
			Payload:           string(payload),
			Exception:         FormatException(err),
			FailedAt:          now.Format(failedDateFormat),
			FailedAtTimestamp: now.Unix(),
		}}, jobs...)
		if len(jobs) > p.limit {
			jobs = jobs[:p.limit]
		}
		return p.write(jobs)
	})
	if lerr != nil {
		return "", lerr
	}
	return id, nil
}

// IDs returns the ids, newest first.
func (p *FileFailedJobProvider) IDs(_ context.Context, queue string) ([]string, error) {
	jobs, err := p.read()
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(jobs))
	for _, j := range jobs {
		if queue == "" || j.Queue == queue {
			ids = append(ids, j.ID)
		}
	}
	return ids, nil
}

// All returns the failed jobs, newest first.
func (p *FileFailedJobProvider) All(context.Context) ([]FailedJob, error) {
	jobs, err := p.read()
	if err != nil {
		return nil, err
	}
	out := make([]FailedJob, len(jobs))
	for i, j := range jobs {
		out[i] = j.failedJob()
	}
	return out, nil
}

// Find returns the failed job id, or nil.
func (p *FileFailedJobProvider) Find(_ context.Context, id string) (*FailedJob, error) {
	jobs, err := p.read()
	if err != nil {
		return nil, err
	}
	for _, j := range jobs {
		if j.ID == id {
			f := j.failedJob()
			return &f, nil
		}
	}
	return nil, nil
}

// Forget deletes the failed job id.
func (p *FileFailedJobProvider) Forget(ctx context.Context, id string) (bool, error) {
	found := false
	err := p.lock(ctx, func() error {
		n, err := p.reject(func(j fileFailedJob) bool { return j.ID == id })
		found = n > 0
		return err
	})
	return found, err
}

// Flush deletes the jobs that failed at least hours ago, of queue.
func (p *FileFailedJobProvider) Flush(ctx context.Context, hours int, queue string) error {
	before := p.now().Add(-time.Duration(hours) * time.Hour).Unix()
	return p.lock(ctx, func() error {
		_, err := p.reject(func(j fileFailedJob) bool {
			return j.FailedAtTimestamp <= before && (queue == "" || j.Queue == queue)
		})
		return err
	})
}

// Prune deletes the jobs that failed at or before before.
func (p *FileFailedJobProvider) Prune(ctx context.Context, before time.Time) (int64, error) {
	var n int
	err := p.lock(ctx, func() error {
		var err error
		n, err = p.reject(func(j fileFailedJob) bool { return j.FailedAtTimestamp <= before.Unix() })
		return err
	})
	return int64(n), err
}

// Count counts the failed jobs of connection and queue.
func (p *FileFailedJobProvider) Count(_ context.Context, connection, queue string) (int64, error) {
	jobs, err := p.read()
	if err != nil {
		return 0, err
	}
	var n int64
	for _, j := range jobs {
		if (connection == "" || j.Connection == connection) && (queue == "" || j.Queue == queue) {
			n++
		}
	}
	return n, nil
}

// reject removes the jobs drop matches and returns how many it removed.
func (p *FileFailedJobProvider) reject(drop func(fileFailedJob) bool) (int, error) {
	jobs, err := p.read()
	if err != nil {
		return 0, err
	}
	kept := jobs[:0:0]
	for _, j := range jobs {
		if !drop(j) {
			kept = append(kept, j)
		}
	}
	if err := p.write(kept); err != nil {
		return 0, err
	}
	return len(jobs) - len(kept), nil
}

func (j fileFailedJob) failedJob() FailedJob {
	at := time.Unix(j.FailedAtTimestamp, 0)
	if j.FailedAtTimestamp == 0 {
		at = dbTime(j.FailedAt, time.Local)
	}
	return FailedJob{
		ID:         j.ID,
		Connection: j.Connection,
		Queue:      j.Queue,
		Payload:    []byte(j.Payload),
		Exception:  j.Exception,
		FailedAt:   at,
	}
}

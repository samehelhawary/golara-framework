package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	golaraerrors "github.com/samehelhawary/golara-framework/errors"
)

// FailedJob is a stored failed job. ID is the provider's id: the job's
// UUID for the database-uuids and file providers, the row id for the
// database provider.
type FailedJob struct {
	ID         string
	Connection string
	Queue      string
	Payload    []byte
	Exception  string
	FailedAt   time.Time
}

// FailedJobProvider records failed jobs: it is what the worker needs. The
// stores below also implement FailedJobRepository, the source framework's
// FailedJobProviderInterface.
type FailedJobProvider interface {
	// Log stores a failed job and returns its id.
	Log(ctx context.Context, connection, queue string, payload []byte, err error) (string, error)
}

// FailedJobRepository is a failed-job store that can list and remove jobs,
// used by the queue:failed, queue:retry, queue:forget and queue:flush
// commands.
type FailedJobRepository interface {
	FailedJobProvider
	// IDs returns the ids of the failed jobs, newest first; of queue's
	// only when queue is not empty.
	IDs(ctx context.Context, queue string) ([]string, error)
	// All returns the failed jobs, newest first.
	All(ctx context.Context) ([]FailedJob, error)
	// Find returns the failed job id, or nil.
	Find(ctx context.Context, id string) (*FailedJob, error)
	// Forget deletes the failed job id and reports whether it existed.
	Forget(ctx context.Context, id string) (bool, error)
	// Flush deletes the jobs that failed at least hours ago (all of them
	// when hours is 0), on queue only when queue is not empty.
	Flush(ctx context.Context, hours int, queue string) error
}

// PrunableFailedJobProvider is a store that can prune old failed jobs,
// used by queue:prune-failed.
type PrunableFailedJobProvider interface {
	// Prune deletes the jobs that failed before before and returns how
	// many it deleted.
	Prune(ctx context.Context, before time.Time) (int64, error)
}

// CountableFailedJobProvider is a store that can count failed jobs.
type CountableFailedJobProvider interface {
	// Count counts the failed jobs, of connection and queue when they are
	// not empty.
	Count(ctx context.Context, connection, queue string) (int64, error)
}

// NullFailedJobProvider stores nothing.
type NullFailedJobProvider struct{}

// Log does nothing.
func (NullFailedJobProvider) Log(context.Context, string, string, []byte, error) (string, error) {
	return "", nil
}

// IDs returns none.
func (NullFailedJobProvider) IDs(context.Context, string) ([]string, error) { return nil, nil }

// All returns none.
func (NullFailedJobProvider) All(context.Context) ([]FailedJob, error) { return nil, nil }

// Find finds none.
func (NullFailedJobProvider) Find(context.Context, string) (*FailedJob, error) { return nil, nil }

// Forget reports true, as the source framework's null provider does.
func (NullFailedJobProvider) Forget(context.Context, string) (bool, error) { return true, nil }

// Flush does nothing.
func (NullFailedJobProvider) Flush(context.Context, int, string) error { return nil }

// Count counts none.
func (NullFailedJobProvider) Count(context.Context, string, string) (int64, error) { return 0, nil }

// FormatException is the text stored for a failed job's error, the Go
// counterpart of the PHP exception string: the error's type and message,
// a "Caused by" line for each error it wraps, and the stack of a panic.
func FormatException(err error) string {
	if err == nil {
		err = ErrManuallyFailed
	}
	var b strings.Builder
	var stack []byte
	for i, e := 0, err; e != nil && i < 32; i++ {
		if i > 0 {
			b.WriteString("\nCaused by ")
		}
		fmt.Fprintf(&b, "%T: %s", e, e.Error())
		var p *golaraerrors.PanicError
		if stack == nil && errors.As(e, &p) && p != nil {
			stack = p.Stack
		}
		e = errors.Unwrap(e)
	}
	if len(stack) > 0 {
		b.WriteString("\nStack trace:\n")
		b.Write(stack)
	}
	return strings.ToValidUTF8(b.String(), "�")
}

// RetryPayload prepares a failed job's payload for queue:retry, as the
// source framework's RetryCommand does: the attempts are reset to 0 when
// the payload carries them, and a retryUntil is computed again from the
// job's options when the job is registered and sets one. A payload that
// is not a job envelope is returned as it is. Encrypted jobs need
// Manager.RetryPayload, which can decrypt them.
func RetryPayload(raw []byte) ([]byte, error) { return retryPayload(nil, raw) }

// RetryPayload is the package RetryPayload with the manager's encrypter,
// so the options of encrypted jobs are read too.
func (m *Manager) RetryPayload(raw []byte) ([]byte, error) { return retryPayload(m, raw) }

func retryPayload(m *Manager, raw []byte) ([]byte, error) {
	p, err := DecodePayload(raw)
	if err != nil {
		var obj map[string]json.RawMessage
		if json.Unmarshal(raw, &obj) != nil {
			return nil, err
		}
		return raw, nil
	}
	if p.Attempts != nil {
		zero := 0
		p.Attempts = &zero
	}
	if len(p.Data.Command) > 0 {
		if h, err := decodeWith(m, p); err == nil {
			if u := optionsOf(h).RetryUntil; !u.IsZero() {
				ts := u.Unix()
				p.RetryUntil = &ts
			}
		}
	}
	return p.MarshalJSON()
}

// JobName returns the name shown for a stored payload by queue:failed: the
// display name, else the command name, else the payload's job handler.
func JobName(raw []byte) string {
	var p struct {
		DisplayName string `json:"displayName"`
		Job         string `json:"job"`
		Data        struct {
			CommandName string          `json:"commandName"`
			Command     json.RawMessage `json:"command"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return ""
	}
	if len(p.Data.Command) == 0 {
		return p.Job
	}
	if p.DisplayName != "" {
		return p.DisplayName
	}
	if p.Data.CommandName != "" {
		return p.Data.CommandName
	}
	return p.Job
}

package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// The statuses of a run.
const (
	StatusPending   = "pending"   // started, not advanced yet
	StatusRunning   = "running"   // advancing, or due to advance now
	StatusSleeping  = "sleeping"  // in a sleep or a step's backoff, until WakeAt
	StatusWaiting   = "waiting"   // waiting for a resume
	StatusCompleted = "completed" // Handle returned nil
	StatusFailed    = "failed"    // Handle returned an error
	StatusCancelled = "cancelled"
)

// Finished reports whether a run with status will not advance again.
func Finished(status string) bool {
	return status == StatusCompleted || status == StatusFailed || status == StatusCancelled
}

// The kinds of durable calls, and the statuses of their records.
const (
	KindStep  = "step"
	KindSleep = "sleep"
	KindNow   = "now"
	KindWait  = "wait"
	KindToken = "token"

	StepRunning   = "running"   // started; a crash leaves it so, and it runs again
	StepRetrying  = "retrying"  // a try failed; the next is at WakeAt
	StepSleeping  = "sleeping"  // a sleep until WakeAt
	StepCompleted = "completed" // done, with Result
	StepFailed    = "failed"    // failed for good, with Error
	StepWaiting   = "waiting"   // a wait for a resume, until WakeAt when it has a timeout
	StepTimedOut  = "timed_out" // a wait that timed out
)

// RunRecord is a stored run.
type RunRecord struct {
	ID         string
	Name       string
	Status     string
	Input      json.RawMessage
	Output     json.RawMessage
	Error      string
	Connection string
	Queue      string
	Key        string // the StartOnce key
	// PurgeWhenCompleted deletes the run when it completes.
	PurgeWhenCompleted bool
	WakeAt             time.Time // when a sleeping run, or a waiting one's timeout, is due
	LeaseUntil         time.Time // when the lease of the advance holding the run ends
	CreatedAt          time.Time
	UpdatedAt          time.Time
	FinishedAt         time.Time
}

// StepRecord is a durable call of a run, at its position Seq (from 1).
type StepRecord struct {
	Seq        int
	Name       string
	Kind       string
	Status     string
	Tries      int
	Result     json.RawMessage
	Error      string
	WakeAt     time.Time
	StartedAt  time.Time
	FinishedAt time.Time
}

// ErrKeyTaken is returned when a failed run is retried while another
// unfinished run holds its StartOnce key.
var ErrKeyTaken = errors.New("workflow: another unfinished run holds the key")

// RunUpdate is what an advance saves when it releases a run.
type RunUpdate struct {
	Status string
	Output json.RawMessage
	Error  string
	WakeAt time.Time
	Now    time.Time
}

// Store keeps runs and their steps. The memory store is for tests and
// the sync queue; the database store is shared by every process.
type Store interface {
	// CreateRun saves a new run. With a key, it saves nothing when an
	// unfinished run holds the key and returns that run's ID, created
	// false; the key is released when its run finishes.
	CreateRun(ctx context.Context, run RunRecord, key string) (id string, created bool, err error)
	// Run returns a run.
	Run(ctx context.Context, id string) (RunRecord, bool, error)
	// Claim gives the unfinished run to owner until the lease ends,
	// when no other owner's lease is running at now.
	Claim(ctx context.Context, id, owner string, now, until time.Time) (bool, error)
	// Renew extends owner's lease; false when owner lost it.
	Renew(ctx context.Context, id, owner string, until time.Time) (bool, error)
	// Release ends owner's lease and saves the run's new state; a
	// finished status releases the run's key. false when owner no
	// longer holds the run (it was cancelled, or its lease taken over).
	Release(ctx context.Context, id, owner string, u RunUpdate) (bool, error)
	// Steps returns the run's durable calls, by Seq.
	Steps(ctx context.Context, id string) ([]StepRecord, error)
	// SaveStep inserts or replaces the durable call at s.Seq.
	SaveStep(ctx context.Context, id string, s StepRecord) error
	// AddResume keeps payload for the run's wait name, unless a resume
	// is kept for it already: the first wins (added false).
	AddResume(ctx context.Context, id, name string, payload json.RawMessage, now time.Time) (added bool, err error)
	// Resume returns the payload kept for the run's wait name.
	Resume(ctx context.Context, id, name string) (json.RawMessage, bool, error)

	// Cancel makes an unfinished run cancelled, ends its lease and
	// releases its key; false when the run is finished or missing.
	Cancel(ctx context.Context, id string, now time.Time) (bool, error)
	// Reopen makes a failed run running again, its failed steps
	// retrying with new tries, and takes its key again (ErrKeyTaken
	// when an unfinished run holds it); false when the run did not fail.
	Reopen(ctx context.Context, id string, now time.Time) (bool, error)
	// List returns runs, newest first.
	List(ctx context.Context, q Query) ([]RunRecord, error)
	// Stalled returns unfinished runs that no lease holds and that have
	// been due since before overdue: their advance was lost.
	Stalled(ctx context.Context, overdue time.Time, limit int) ([]RunRecord, error)
	// Delete deletes runs and all their records.
	Delete(ctx context.Context, ids ...string) error
	// Prune deletes up to limit runs that finished at or before before,
	// and returns how many.
	Prune(ctx context.Context, before time.Time, limit int) (int, error)
	// SetAttributes sets attributes of a run.
	SetAttributes(ctx context.Context, id string, attrs map[string]string) error
	// Attributes returns a run's attributes.
	Attributes(ctx context.Context, id string) (map[string]string, error)
}

// Query selects runs for List.
type Query struct {
	Status     string
	Name       string
	Attributes map[string]string // all must match
	Limit      int               // 50 when 0
}

package queue

import (
	"context"
	"time"
)

// FailedJob is a stored failed job.
type FailedJob struct {
	ID         string
	UUID       string
	Connection string
	Queue      string
	Payload    []byte
	Exception  string
	FailedAt   time.Time
}

// FailedJobProvider stores failed jobs; the database, file and null
// providers arrive with the failed-job commands.
type FailedJobProvider interface {
	Log(ctx context.Context, connection, queue string, payload []byte, err error) (string, error)
}

// NullFailedJobProvider stores nothing.
type NullFailedJobProvider struct{}

// Log does nothing.
func (NullFailedJobProvider) Log(context.Context, string, string, []byte, error) (string, error) {
	return "", nil
}

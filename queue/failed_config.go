package queue

import (
	"context"
	"fmt"

	"github.com/samehelhawary/golara-framework/cache"
)

// FailedConfig is the queue.failed configuration.
type FailedConfig struct {
	// Driver is "database-uuids", "database", "file" or "null"; empty
	// means "database" when Table is set, else "null".
	Driver string
	// Database is the database connection of the database drivers.
	Database string
	// Table is the database drivers' table.
	Table string
	// Path is the file driver's file.
	Path string
	// Limit is how many jobs the file driver keeps (100 by default).
	Limit int
	// Application is the application name (app.name), which drivers such
	// as dynamodb store with each job.
	Application string
	// Options is the whole queue.failed section, for drivers registered
	// with ExtendFailed.
	Options map[string]any
}

// NewFailedJobProvider returns the failed-job store cfg selects, following
// the source framework's QueueServiceProvider. db resolves the database
// drivers' connections; locks, when not nil, gives the lock store the
// file driver uses. Other drivers, such as contrib/aws's dynamodb, are
// registered with ExtendFailed.
func NewFailedJobProvider(cfg FailedConfig, db DBResolver, locks func() cache.LockProvider) (FailedJobProvider, error) {
	if f, ok := failedDriver(cfg.Driver); ok {
		return f(context.Background(), cfg)
	}
	switch cfg.Driver {
	case "null":
		return NullFailedJobProvider{}, nil
	case "file":
		p := NewFileFailedJobProvider(cfg.Path, cfg.Limit)
		if locks != nil {
			p.WithLocks(locks)
		}
		return p, nil
	case "database-uuids":
		return NewDatabaseUUIDFailedJobProvider(db, cfg.Database, tableOr(cfg.Table)), nil
	case "database":
		return NewDatabaseFailedJobProvider(db, cfg.Database, tableOr(cfg.Table)), nil
	case "":
		if cfg.Table != "" {
			return NewDatabaseFailedJobProvider(db, cfg.Database, cfg.Table), nil
		}
		return NullFailedJobProvider{}, nil
	}
	return nil, fmt.Errorf("queue: failed job driver [%s] is not supported", cfg.Driver)
}

func tableOr(t string) string {
	if t == "" {
		return "failed_jobs"
	}
	return t
}

// FailedJobsError is a failed-job store that returns Err on every call,
// standing for one that could not be built.
type FailedJobsError struct{ Err error }

// Log returns the error.
func (e FailedJobsError) Log(context.Context, string, string, []byte, error) (string, error) {
	return "", e.Err
}

// IDs returns the error.
func (e FailedJobsError) IDs(context.Context, string) ([]string, error) { return nil, e.Err }

// All returns the error.
func (e FailedJobsError) All(context.Context) ([]FailedJob, error) { return nil, e.Err }

// Find returns the error.
func (e FailedJobsError) Find(context.Context, string) (*FailedJob, error) { return nil, e.Err }

// Forget returns the error.
func (e FailedJobsError) Forget(context.Context, string) (bool, error) { return false, e.Err }

// Flush returns the error.
func (e FailedJobsError) Flush(context.Context, int, string) error { return e.Err }

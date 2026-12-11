package bus

import (
	"context"
	"sync"
)

// BatchConfig is the queue.batching configuration a registered batch
// repository driver is built from.
type BatchConfig struct {
	// Driver is the driver name.
	Driver string
	// Application is the application name (app.name), which drivers such
	// as dynamodb store with each batch.
	Application string
	// Options is the whole queue.batching section.
	Options map[string]any
}

// BatchDriverFactory builds a batch repository for a driver that is not
// built in, such as contrib/aws's "dynamodb".
type BatchDriverFactory func(ctx context.Context, cfg BatchConfig) (BatchRepository, error)

var batchDrivers sync.Map // driver name → BatchDriverFactory

// ExtendBatches registers a batch repository driver under name, so
// queue.batching.driver can select it (the source framework's
// BusServiceProvider builds dynamodb itself; Golara keeps SDK-backed
// drivers in contrib modules, which register here). Register drivers
// before the application is created.
func ExtendBatches(name string, f BatchDriverFactory) {
	batchDrivers.Store(name, f)
}

// BatchDriver returns the factory registered for name.
func BatchDriver(name string) (BatchDriverFactory, bool) {
	f, ok := batchDrivers.Load(name)
	if !ok {
		return nil, false
	}
	return f.(BatchDriverFactory), true
}

// BatchRepositoryError is a batch repository that returns Err on every
// call, standing in for a repository whose driver could not be built.
type BatchRepositoryError struct{ Err error }

// Get returns Err.
func (e BatchRepositoryError) Get(context.Context, int, string) ([]*Batch, error) {
	return nil, e.Err
}

// Find returns Err.
func (e BatchRepositoryError) Find(context.Context, string) (*Batch, error) { return nil, e.Err }

// Store returns Err.
func (e BatchRepositoryError) Store(context.Context, string, BatchOptions) (*Batch, error) {
	return nil, e.Err
}

// IncrementTotalJobs returns Err.
func (e BatchRepositoryError) IncrementTotalJobs(context.Context, string, int) error { return e.Err }

// DecrementPendingJobs returns Err.
func (e BatchRepositoryError) DecrementPendingJobs(context.Context, string, string) (UpdatedBatchJobCounts, error) {
	return UpdatedBatchJobCounts{}, e.Err
}

// IncrementFailedJobs returns Err.
func (e BatchRepositoryError) IncrementFailedJobs(context.Context, string, string) (UpdatedBatchJobCounts, error) {
	return UpdatedBatchJobCounts{}, e.Err
}

// MarkAsFinished returns Err.
func (e BatchRepositoryError) MarkAsFinished(context.Context, string) error { return e.Err }

// Cancel returns Err.
func (e BatchRepositoryError) Cancel(context.Context, string) error { return e.Err }

// Delete returns Err.
func (e BatchRepositoryError) Delete(context.Context, string) error { return e.Err }

// Transaction returns Err without running fn.
func (e BatchRepositoryError) Transaction(context.Context, func(context.Context) error) error {
	return e.Err
}

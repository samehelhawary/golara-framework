package queue

import (
	"context"
	"sync"
)

// FailedDriverFactory builds a failed-job store for a driver that is not
// built in, such as contrib/aws's "dynamodb".
type FailedDriverFactory func(ctx context.Context, cfg FailedConfig) (FailedJobProvider, error)

var failedDrivers sync.Map // driver name → FailedDriverFactory

// ExtendFailed registers a failed-job store driver under name, so
// queue.failed.driver can select it (the source framework's
// QueueServiceProvider builds dynamodb itself; Golara keeps SDK-backed
// drivers in contrib modules, which register here). Register drivers
// before the application is created.
func ExtendFailed(name string, f FailedDriverFactory) {
	failedDrivers.Store(name, f)
}

func failedDriver(name string) (FailedDriverFactory, bool) {
	f, ok := failedDrivers.Load(name)
	if !ok {
		return nil, false
	}
	return f.(FailedDriverFactory), true
}

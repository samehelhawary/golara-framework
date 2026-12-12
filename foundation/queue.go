package foundation

import (
	"context"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/queue"
)

// After-commit jobs wait for the database transaction in their ctx.
func init() { queue.UseAfterCommit(database.AfterCommit) }

// Queue returns the queue manager built from the "queue" configuration.
func (a *App) Queue() *queue.Manager { return a.queue }

// Bus returns the job dispatcher; it is also the bus package default.
func (a *App) Bus() *bus.Dispatcher { return a.bus }

// defaultQueueConfig is the source framework's config/queue.php, except
// the default connection: the source defaults to "database", whose driver
// arrives in the next slice of the port, so Golara defaults to "sync"
// until then.
func defaultQueueConfig(e *env.Env) map[string]any {
	return map[string]any{
		"default": e.String("QUEUE_CONNECTION", "sync"),
		"connections": map[string]any{
			"sync": map[string]any{"driver": "sync"},
			"database": map[string]any{
				"driver":       "database",
				"connection":   e.String("DB_QUEUE_CONNECTION", ""),
				"table":        e.String("DB_QUEUE_TABLE", "jobs"),
				"queue":        e.String("DB_QUEUE", "default"),
				"retry_after":  e.Int("DB_QUEUE_RETRY_AFTER", 90),
				"after_commit": false,
			},
			"redis": map[string]any{
				"driver":       "redis",
				"connection":   e.String("REDIS_QUEUE_CONNECTION", "default"),
				"queue":        e.String("REDIS_QUEUE", "default"),
				"retry_after":  e.Int("REDIS_QUEUE_RETRY_AFTER", 90),
				"block_for":    nil,
				"after_commit": false,
			},
			"deferred":   map[string]any{"driver": "deferred"},
			"background": map[string]any{"driver": "background"},
			"failover": map[string]any{
				"driver":      "failover",
				"connections": []any{"database", "deferred"},
			},
		},
		"batching": map[string]any{
			"driver":   e.String("QUEUE_BATCHING_DRIVER", "memory"),
			"database": e.String("DB_CONNECTION", "sqlite"),
			"table":    "job_batches",
		},
		"failed": map[string]any{
			"driver":   e.String("QUEUE_FAILED_DRIVER", "file"),
			"database": e.String("DB_CONNECTION", "sqlite"),
			"table":    "failed_jobs",
		},
	}
}

// queueConfig reads the "queue" section.
func queueConfig(r *config.Repository) queue.Config {
	cfg := queue.Config{Default: config.Get[string](r, "queue.default"), Connections: map[string]map[string]any{}}
	conns, _ := r.Map("queue.connections")
	for name, v := range conns {
		if m, ok := v.(map[string]any); ok {
			cfg.Connections[name] = m
		}
	}
	return cfg
}

// registerQueue builds the queue manager and the bus. Queue events go
// through the application's dispatcher, each job a worker runs gets a
// container scope, and errors that cannot be returned are reported.
func (a *App) registerQueue() {
	a.queue = queue.NewManager(queueConfig(a.config),
		queue.WithEvents(a.events),
		queue.WithContainer(a.container),
		queue.WithReporter(a.handler.Report),
		queue.WithClock(a.clock.Now),
		queue.WithCache(a.queueCache),
		queue.WithEncrypter(a.Encrypter),
		queue.WithFailer(a.failedJobProvider()),
	)
	a.registerQueueDrivers()
	a.registerQueuedListeners()
	a.bus = bus.New(a.queue)
	a.bus.ReportTo(a.handler.Report)
	a.bus.UseBatchRepository(a.batchRepository())
	container.Instance(a.container, a.queue)
	container.Instance(a.container, a.bus)
	bus.SetDefault(a.bus)
	a.Terminating(func(context.Context) error { return a.queue.Close() })
}

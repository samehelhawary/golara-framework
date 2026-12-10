package foundation

import (
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/redis"
)

// registerQueueDrivers adds the drivers that need the application's
// services: "redis" on its Redis connections, "database" on its database
// connections. Both resolve them when a connection is first used.
func (a *App) registerQueueDrivers() {
	a.queue.Extend("redis", queue.RedisDriverFactory(func(name string) (*redis.Conn, error) {
		return a.Redis().Connection(name)
	}))
	a.queue.Extend("database", queue.DatabaseDriverFactory(func() queue.DBResolver {
		if db := a.DB(); db != nil {
			return db
		}
		return nil
	}))
}

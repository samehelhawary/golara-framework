package foundation

import (
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/events"
)

// After-commit events and listeners wait for the database transaction in
// their ctx.
func init() { events.UseAfterCommit(database.AfterCommit) }

// Events returns the application's event dispatcher. It is also the
// default dispatcher of the events package functions, and is bound in the
// container.
func (a *App) Events() *events.Dispatcher { return a.events }

func (a *App) registerEvents() {
	a.events = events.New()
	a.events.ReportTo(a.handler.Report)
	container.Instance(a.container, a.events)
	events.SetDefault(a.events)
}

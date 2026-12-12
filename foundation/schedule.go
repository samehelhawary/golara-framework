package foundation

import (
	"context"
	"time"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/schedule"
)

// WithSchedule adds functions that define scheduled tasks, the source
// framework's withSchedule. They run once the application has booted.
func (b *Builder) WithSchedule(fns ...func(s *schedule.Schedule)) *Builder {
	for _, fn := range fns {
		b.Booted(func(a *App) error {
			fn(a.Schedule())
			return nil
		})
	}
	return b
}

// Schedule returns the application's schedule.
func (a *App) Schedule() *schedule.Schedule {
	s, err := container.Make[*schedule.Schedule](a.container)
	if err != nil {
		panic(err) // bound at registration
	}
	return s
}

// registerSchedule binds the schedule, wired to the application's clock,
// environment, maintenance mode, cache, events, bus, console and error
// handler. The time zone of events is config app.schedule_timezone,
// else app.timezone.
func (a *App) registerSchedule() {
	opts := []schedule.Option{
		schedule.WithClock(a.clock),
		schedule.WithLocation(a.clock.Now().Location()),
		schedule.WithEnvironment(a.Environment),
		schedule.WithMaintenance(func(context.Context) bool { return a.IsDownForMaintenance() }),
		schedule.WithReporter(a.Report),
		schedule.WithPaths(a.BasePath(), a.StoragePath()),
		schedule.WithCommands(func(ctx context.Context, args []string) (string, int, error) {
			if len(args) == 0 {
				return "", 1, nil
			}
			return a.Console().Call(ctx, args[0], args[1:]...)
		}),
		schedule.WithEventsResolver(func() *events.Dispatcher { return a.events }),
		schedule.WithBus(func(context.Context) *bus.Dispatcher { return a.bus }),
		schedule.WithMailer(a.scheduleMailer),
	}
	if a.cache != nil {
		opts = append(opts, schedule.WithCache(func(name string) (cache.LockStore, error) {
			if name == "" {
				return a.cache.Store()
			}
			return a.cache.Store(name)
		}))
	}
	if tz := config.Get[string](a.config, "app.schedule_timezone"); tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			opts = append(opts, schedule.WithTimezone(loc))
		}
	}
	container.Instance(a.container, schedule.New(opts...))
}

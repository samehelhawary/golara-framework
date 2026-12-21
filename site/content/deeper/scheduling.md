# Task scheduling

The scheduler replaces a crontab full of entries with a schedule defined in Go: one cron entry runs it every minute, and it starts the tasks that are due. It is the port of Laravel's scheduler, with the same frequencies, conditions, overlap locks and hooks.

## Defining schedules

<!-- starter-layout -->
In a new application the schedule is the `Schedule` function in `routes/console.go`, which `bootstrap/app.go` passes to `Builder.WithSchedule`:

```go
func Schedule(s *schedule.Schedule) {
	// A console command, by name and arguments.
	s.Command("emails:send", "--force").Daily()

	// A Go function.
	s.Call(func(ctx context.Context) error {
		return pruneTokens(ctx)
	}).Hourly().Describe("prune expired tokens")

	// A queued job.
	s.Job(ReportJob{Kind: "daily"}).DailyAt("13:00")

	// A shell command.
	s.Exec("node", "/home/forge/script.js").EveryFiveMinutes()
}
```

| Method | Runs |
|---|---|
| `s.Command(name, args...)` | a console command of the application, in the scheduler's process |
| `s.Call(fn)` | a Go function |
| `s.Job(job, queueAndConnection...)` | dispatches a queued job (a `queue.Handler`) |
| `s.Exec(program, args...)` | an external program |

`go run ./cmd/app schedule:list` shows every task with its next run.

### Frequencies

| Method | Runs |
|---|---|
| `Cron("* * * * *")` | on a cron expression |
| `EverySecond()`, `EveryFiveSeconds()` … `EveryThirtySeconds()` | several times a minute |
| `EveryMinute()`, `EveryFiveMinutes()`, `EveryFifteenMinutes()`, `EveryThirtyMinutes()` | every few minutes |
| `Hourly()`, `HourlyAt(17)`, `EveryTwoHours()`, `EverySixHours()` | every few hours |
| `Daily()`, `DailyAt("13:00")`, `TwiceDaily(1, 13)` | every day |
| `Weekly()`, `WeeklyOn(time.Monday, "8:00")` | every week |
| `Monthly()`, `MonthlyOn(4, "15:00")`, `TwiceMonthly(1, 16, "13:00")`, `LastDayOfMonth("15:00")` | every month |
| `Quarterly()`, `Yearly()`, `YearlyOn(time.June, 1, "17:00")` | every quarter or year |

They combine with constraints:

```go
func constraints(s *schedule.Schedule) {
	s.Command("foo").Weekdays().Hourly().Between("8:00", "17:00")
	s.Command("reports:send").Mondays().At("09:00")
	s.Command("cleanup").Daily().Days(time.Saturday, time.Sunday)
	s.Command("sync").EveryFiveMinutes().UnlessBetween("23:00", "4:00")
	s.Command("report").DailyAt("9:00").Timezone("America/New_York")
	s.Command("deploy:check").Hourly().Environments("staging", "production")
}
```

`Timezone(name)` or `In(location)` interprets the times in a zone; the default is `app.timezone`.

### Conditions

`When` runs a task only when its condition is true, `Skip` skips it when true:

```go
func conditional(s *schedule.Schedule) {
	s.Command("emails:send").Daily().When(func(ctx context.Context) bool {
		return featureEnabled(ctx, "emails")
	})
	s.Command("backup").Daily().Skip(func(ctx context.Context) bool {
		return isHoliday(ctx)
	})
}
```

Tasks do not run in maintenance mode unless they call `EvenInMaintenanceMode()`, nor while the schedule is paused (`schedule:pause`) unless they call `EvenWhenPaused()`.

### Groups

`With` sets attributes for a group of tasks:

```go
func grouped(s *schedule.Schedule) {
	s.With().Daily().OnOneServer().Timezone("America/New_York").Group(func(s *schedule.Schedule) {
		s.Command("emails:send", "--force")
		s.Command("emails:prune")
	})
}
```

## Overlap and servers

`WithoutOverlapping()` skips a run while the previous one still holds its lock (24 hours by default; pass a duration to change it). `OnOneServer()` lets only one server run a task each time it is due. Both locks live in the cache, so every server must use the same cache store, such as `database` or `redis`; `s.UseCache("redis")` picks the store.

```go
func locked(s *schedule.Schedule) {
	s.Command("emails:send").EveryMinute().WithoutOverlapping(10 * time.Minute)
	s.Command("report:generate").Daily().OnOneServer()
}
```

Both locks are named after the task. A command or a program has a name of its own, but a function given to `s.Call` or a job does not: give it one with `Name` (the same as `Describe`) before `WithoutOverlapping` or `OnOneServer`, or the schedule panics when it is built, with "a scheduled event name is required to prevent overlapping", as the source framework does:

```go
func lockedCall(s *schedule.Schedule) {
	s.Call(func(ctx context.Context) error {
		return pruneTokens(ctx)
	}).Name("prune-tokens").EveryMinute().WithoutOverlapping().OnOneServer()
}
```

`RunInBackground()` starts a command or program without waiting, so tasks due at the same minute do not wait for each other.

## Output and hooks

```go
func hooks(s *schedule.Schedule) {
	s.Command("emails:send").Daily().
		SendOutputTo("storage/logs/emails.log").
		EmailOutputOnFailure([]string{"ops@example.com"}).
		Before(func(ctx context.Context, x *schedule.Execution) error {
			log.Info(ctx, "sending emails")
			return nil
		}).
		OnSuccess(func(ctx context.Context, x *schedule.Execution) error {
			log.Info(ctx, "emails sent", "output", x.Output)
			return nil
		}).
		OnFailure(func(ctx context.Context, x *schedule.Execution) error {
			log.Error(ctx, "sending emails failed", "exit", x.ExitCode, "err", x.Err)
			return nil
		}).
		PingOnFailure("https://beats.example.com/emails")
}
```

`AppendOutputTo` appends instead of replacing; `PingBefore`, `ThenPing` and `PingOnSuccess` call a URL at those times. Emailing output needs the mailer to be configured.

## Running the scheduler

On a server, add one cron entry that runs the scheduler every minute:

```sh
* * * * * cd /path-to-your-project && ./app schedule:run >> /dev/null 2>&1
```

During development, `schedule:work` runs it in the foreground every minute, with no cron entry:

```sh
go run ./cmd/app schedule:work
```

Tasks that repeat several times a minute (`EverySecond()` and friends) keep `schedule:run` running until the end of the minute. `schedule:interrupt` stops such a run early, after a deployment for example.

Other commands:

| Command | Does |
|---|---|
| `schedule:list` | lists the tasks and their next run |
| `schedule:test` | runs one task now, chosen from a list |
| `schedule:pause`, `schedule:resume` | pauses and resumes the whole schedule |
| `schedule:clear-cache` | removes stuck overlap locks |

<!-- go:prelude
func pruneTokens(ctx context.Context) error { return nil }
func featureEnabled(ctx context.Context, name string) bool { return true }
func isHoliday(ctx context.Context) bool { return false }
type ReportJob struct{ Kind string }
func (ReportJob) Handle(ctx context.Context) error { return nil }
-->

API reference: [`schedule`](https://pkg.go.dev/github.com/samehelhawary/golara-framework/schedule).

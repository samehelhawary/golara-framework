package schedule

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Weekdays, the source framework's Schedule::SUNDAY … SATURDAY.
const (
	Sunday    = time.Sunday
	Monday    = time.Monday
	Tuesday   = time.Tuesday
	Wednesday = time.Wednesday
	Thursday  = time.Thursday
	Friday    = time.Friday
	Saturday  = time.Saturday
)

// DefaultExpiresAt is how long an overlap lock is held when
// WithoutOverlapping is given no time: the source framework's 1440
// minutes.
const DefaultExpiresAt = 24 * time.Hour

// Hook is a callback run before or after an event: x describes the run,
// with the exit code and the captured output after it.
type Hook func(ctx context.Context, x *Execution) error

// Condition decides whether an event runs (When) or is skipped (Skip).
type Condition func(ctx context.Context) bool

// attrs is the state shared by events and pending group attributes: the
// source framework's ManagesAttributes and ManagesFrequencies.
type attrs struct {
	expression         string
	repeatSeconds      int
	timezone           *time.Location
	user               string
	environments       []string
	evenInMaintenance  bool
	evenWhenPaused     bool
	withoutOverlapping bool
	expiresAt          time.Duration
	onOneServer        bool
	background         bool
	filters            []Condition
	rejects            []Condition
	description        string
	hasDescription     bool
	attributes         map[string]any

	befores []Hook
	afters  []Hook
	output  string
	append  bool
	capture bool
}

func newAttrs() *attrs {
	return &attrs{expression: "* * * * *", expiresAt: DefaultExpiresAt}
}

func (a *attrs) clone() *attrs {
	c := *a
	c.environments = slices.Clone(a.environments)
	c.filters = slices.Clone(a.filters)
	c.rejects = slices.Clone(a.rejects)
	c.befores = slices.Clone(a.befores)
	c.afters = slices.Clone(a.afters)
	c.attributes = maps.Clone(a.attributes)
	return &c
}

// Attrs holds the frequency and attribute methods of events and of
// pending group attributes. Every method returns the event or attributes
// it was called on, so calls chain.
type Attrs[T any] struct {
	a    *attrs
	self T
	s    *Schedule
	// guard checks an operation on the value (a callback event needs a
	// name for overlap and one-server locks).
	guard func(op string)
}

func (f *Attrs[T]) check(op string) {
	if f.guard != nil {
		f.guard(op)
	}
}

// Expression returns the cron expression.
func (f *Attrs[T]) Expression() string { return f.a.expression }

// RepeatSeconds returns the sub-minute repeat interval, 0 when the event
// is not repeatable.
func (f *Attrs[T]) RepeatSeconds() int { return f.a.repeatSeconds }

// TimezoneLocation returns the time zone the expression is read in, nil
// for the schedule's.
func (f *Attrs[T]) TimezoneLocation() *time.Location { return f.a.timezone }

// Description returns the event's name or description.
func (f *Attrs[T]) Description() string { return f.a.description }

// EnvironmentNames returns the environments the event is limited to.
func (f *Attrs[T]) EnvironmentNames() []string { return slices.Clone(f.a.environments) }

// IsRunInBackground reports whether the event runs in the background.
func (f *Attrs[T]) IsRunInBackground() bool { return f.a.background }

// IsWithoutOverlapping reports whether overlapping runs are prevented.
func (f *Attrs[T]) IsWithoutOverlapping() bool { return f.a.withoutOverlapping }

// ExpiresAt returns how long the overlap lock is held.
func (f *Attrs[T]) ExpiresAt() time.Duration { return f.a.expiresAt }

// IsOnOneServer reports whether OnOneServer was set on the event itself.
func (f *Attrs[T]) IsOnOneServer() bool { return f.a.onOneServer }

// Attributes returns the attributes set with WithAttributes.
func (f *Attrs[T]) Attributes() map[string]any { return maps.Clone(f.a.attributes) }

// UserName returns the system user exec events run as.
func (f *Attrs[T]) UserName() string { return f.a.user }

// Output returns where the output is written and whether it is appended.
func (f *Attrs[T]) Output() (path string, appendTo bool) { return f.a.output, f.a.append }

// --- ManagesFrequencies ---

// Cron sets the cron expression. It panics when the expression is not
// valid.
func (f *Attrs[T]) Cron(expression string) T {
	if _, err := ParseCron(expression); err != nil {
		panic(err)
	}
	f.a.expression = expression
	return f.self
}

// Splice sets one field of the expression (1 minute … 5 day of week), the
// source framework's spliceIntoPosition.
func (f *Attrs[T]) Splice(position int, value string) T {
	segments := strings.Fields(f.a.expression)
	if position < 1 || position > len(segments) {
		panic(fmt.Sprintf("schedule: no cron field %d", position))
	}
	segments[position-1] = value
	f.a.expression = strings.Join(segments, " ")
	return f.self
}

func ints(vs []int) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = strconv.Itoa(v)
	}
	return strings.Join(parts, ",")
}

func offsets(vs []int) string {
	if len(vs) == 0 {
		return "0"
	}
	return ints(vs)
}

// Between limits the event to the times between start and end ("HH:MM"),
// read in the event's time zone; an end before the start spans midnight.
func (f *Attrs[T]) Between(start, end string) T {
	return f.When(f.inTimeInterval(start, end))
}

// UnlessBetween skips the event between start and end.
func (f *Attrs[T]) UnlessBetween(start, end string) T {
	return f.Skip(f.inTimeInterval(start, end))
}

func (f *Attrs[T]) inTimeInterval(start, end string) Condition {
	a, s := f.a, f.s
	return func(ctx context.Context) bool {
		now := s.now(ctx)
		loc := a.timezone
		if loc == nil {
			loc = s.location()
		}
		now = now.In(loc)
		from := clockOn(now, start)
		to := clockOn(now, end)
		if to.Before(from) {
			if from.After(now) {
				from = from.AddDate(0, 0, -1)
			} else {
				to = to.AddDate(0, 0, 1)
			}
		}
		return !now.Before(from) && !now.After(to)
	}
}

// clockOn returns the time hh:mm[:ss] on t's day.
func clockOn(t time.Time, hhmm string) time.Time {
	h, m, s := parseClock(hhmm)
	return time.Date(t.Year(), t.Month(), t.Day(), h, m, s, 0, t.Location())
}

func parseClock(hhmm string) (h, m, s int) {
	parts := strings.Split(strings.TrimSpace(hhmm), ":")
	vals := make([]int, 3)
	for i := 0; i < len(parts) && i < 3; i++ {
		v, err := strconv.Atoi(strings.TrimSpace(parts[i]))
		if err != nil {
			panic(fmt.Sprintf("schedule: invalid time %q", hhmm))
		}
		vals[i] = v
	}
	if vals[0] > 23 || vals[1] > 59 || vals[2] > 59 || vals[0] < 0 || vals[1] < 0 || vals[2] < 0 {
		panic(fmt.Sprintf("schedule: invalid time %q", hhmm))
	}
	return vals[0], vals[1], vals[2]
}

// EverySecond runs the event every second.
func (f *Attrs[T]) EverySecond() T { return f.RepeatEvery(1) }

// EveryTwoSeconds runs the event every two seconds.
func (f *Attrs[T]) EveryTwoSeconds() T { return f.RepeatEvery(2) }

// EveryFiveSeconds runs the event every five seconds.
func (f *Attrs[T]) EveryFiveSeconds() T { return f.RepeatEvery(5) }

// EveryTenSeconds runs the event every ten seconds.
func (f *Attrs[T]) EveryTenSeconds() T { return f.RepeatEvery(10) }

// EveryFifteenSeconds runs the event every fifteen seconds.
func (f *Attrs[T]) EveryFifteenSeconds() T { return f.RepeatEvery(15) }

// EveryTwentySeconds runs the event every twenty seconds.
func (f *Attrs[T]) EveryTwentySeconds() T { return f.RepeatEvery(20) }

// EveryThirtySeconds runs the event every thirty seconds.
func (f *Attrs[T]) EveryThirtySeconds() T { return f.RepeatEvery(30) }

// RepeatEvery runs the event every seconds within each minute. It panics
// unless seconds is positive and divides 60.
func (f *Attrs[T]) RepeatEvery(seconds int) T {
	if seconds <= 0 {
		panic(fmt.Sprintf("schedule: the seconds [%d] must be greater than zero", seconds))
	}
	if 60%seconds != 0 {
		panic(fmt.Sprintf("schedule: the seconds [%d] are not evenly divisible by 60", seconds))
	}
	f.a.repeatSeconds = seconds
	return f.EveryMinute()
}

// EveryMinute runs the event every minute.
func (f *Attrs[T]) EveryMinute() T { return f.Splice(1, "*") }

// EveryTwoMinutes runs the event every two minutes.
func (f *Attrs[T]) EveryTwoMinutes() T { return f.Splice(1, "*/2") }

// EveryThreeMinutes runs the event every three minutes.
func (f *Attrs[T]) EveryThreeMinutes() T { return f.Splice(1, "*/3") }

// EveryFourMinutes runs the event every four minutes.
func (f *Attrs[T]) EveryFourMinutes() T { return f.Splice(1, "*/4") }

// EveryFiveMinutes runs the event every five minutes.
func (f *Attrs[T]) EveryFiveMinutes() T { return f.Splice(1, "*/5") }

// EveryTenMinutes runs the event every ten minutes.
func (f *Attrs[T]) EveryTenMinutes() T { return f.Splice(1, "*/10") }

// EveryFifteenMinutes runs the event every fifteen minutes.
func (f *Attrs[T]) EveryFifteenMinutes() T { return f.Splice(1, "*/15") }

// EveryThirtyMinutes runs the event every thirty minutes.
func (f *Attrs[T]) EveryThirtyMinutes() T { return f.Splice(1, "*/30") }

// Hourly runs the event at the start of every hour.
func (f *Attrs[T]) Hourly() T { return f.Splice(1, "0") }

// HourlyAt runs the event every hour at the given minutes.
func (f *Attrs[T]) HourlyAt(minutes ...int) T { return f.hourBased(offsets(minutes), "*") }

// EveryOddHour runs the event every odd hour, at the given minutes
// (0 by default).
func (f *Attrs[T]) EveryOddHour(minutes ...int) T { return f.hourBased(offsets(minutes), "1-23/2") }

// EveryTwoHours runs the event every two hours.
func (f *Attrs[T]) EveryTwoHours(minutes ...int) T { return f.hourBased(offsets(minutes), "*/2") }

// EveryThreeHours runs the event every three hours.
func (f *Attrs[T]) EveryThreeHours(minutes ...int) T { return f.hourBased(offsets(minutes), "*/3") }

// EveryFourHours runs the event every four hours.
func (f *Attrs[T]) EveryFourHours(minutes ...int) T { return f.hourBased(offsets(minutes), "*/4") }

// EverySixHours runs the event every six hours.
func (f *Attrs[T]) EverySixHours(minutes ...int) T { return f.hourBased(offsets(minutes), "*/6") }

// Daily runs the event at midnight.
func (f *Attrs[T]) Daily() T { return f.hourBased("0", "0") }

// At runs the event daily at a time ("13:00"); it is DailyAt.
func (f *Attrs[T]) At(time string) T { return f.DailyAt(time) }

// DailyAt runs the event daily at a time ("13:00"; seconds are ignored).
func (f *Attrs[T]) DailyAt(time string) T {
	h, m, _ := parseClock(time)
	return f.hourBased(strconv.Itoa(m), strconv.Itoa(h))
}

// TwiceDaily runs the event at two hours (1 and 13 by default).
func (f *Attrs[T]) TwiceDaily(hours ...int) T { return f.TwiceDailyAt(twoHours(hours), 0) }

// TwiceDailyAt runs the event at two hours, at a minute offset.
func (f *Attrs[T]) TwiceDailyAt(hours [2]int, offset int) T {
	return f.hourBased(strconv.Itoa(offset), fmt.Sprintf("%d,%d", hours[0], hours[1]))
}

func twoHours(hours []int) [2]int {
	h := [2]int{1, 13}
	copy(h[:], hours)
	return h
}

func (f *Attrs[T]) hourBased(minutes, hours string) T {
	f.Splice(1, minutes)
	return f.Splice(2, hours)
}

// Weekdays limits the event to Monday to Friday.
func (f *Attrs[T]) Weekdays() T { return f.Splice(5, "1-5") }

// Weekends limits the event to Saturday and Sunday.
func (f *Attrs[T]) Weekends() T { return f.Splice(5, "6,0") }

// Mondays limits the event to Mondays.
func (f *Attrs[T]) Mondays() T { return f.Days(Monday) }

// Tuesdays limits the event to Tuesdays.
func (f *Attrs[T]) Tuesdays() T { return f.Days(Tuesday) }

// Wednesdays limits the event to Wednesdays.
func (f *Attrs[T]) Wednesdays() T { return f.Days(Wednesday) }

// Thursdays limits the event to Thursdays.
func (f *Attrs[T]) Thursdays() T { return f.Days(Thursday) }

// Fridays limits the event to Fridays.
func (f *Attrs[T]) Fridays() T { return f.Days(Friday) }

// Saturdays limits the event to Saturdays.
func (f *Attrs[T]) Saturdays() T { return f.Days(Saturday) }

// Sundays limits the event to Sundays.
func (f *Attrs[T]) Sundays() T { return f.Days(Sunday) }

// Weekly runs the event on Sundays at midnight.
func (f *Attrs[T]) Weekly() T {
	f.Splice(1, "0")
	f.Splice(2, "0")
	return f.Splice(5, "0")
}

// WeeklyOn runs the event weekly on day at a time ("0:0" by default).
func (f *Attrs[T]) WeeklyOn(day time.Weekday, at ...string) T {
	f.DailyAt(timeOr(at))
	return f.Days(day)
}

func timeOr(at []string) string {
	if len(at) > 0 {
		return at[0]
	}
	return "0:0"
}

// Monthly runs the event on the first day of each month at midnight.
func (f *Attrs[T]) Monthly() T {
	f.Splice(1, "0")
	f.Splice(2, "0")
	return f.Splice(3, "1")
}

// MonthlyOn runs the event monthly on day at a time ("0:0" by default).
func (f *Attrs[T]) MonthlyOn(day int, at ...string) T {
	f.DailyAt(timeOr(at))
	return f.Splice(3, strconv.Itoa(day))
}

// TwiceMonthly runs the event on two days of each month at a time.
func (f *Attrs[T]) TwiceMonthly(first, second int, at ...string) T {
	f.DailyAt(timeOr(at))
	return f.Splice(3, fmt.Sprintf("%d,%d", first, second))
}

// LastDayOfMonth runs the event on the last day of the month, computed
// from the schedule's clock when it is defined, as the source framework
// does.
func (f *Attrs[T]) LastDayOfMonth(at ...string) T {
	f.DailyAt(timeOr(at))
	return f.Splice(3, strconv.Itoa(lastDay(f.s.now(context.Background()))))
}

// DaysOfMonth runs the event at midnight on the given days of the month.
func (f *Attrs[T]) DaysOfMonth(days ...int) T {
	f.DailyAt("0:0")
	return f.Splice(3, ints(days))
}

// Quarterly runs the event on the first day of each quarter at midnight.
func (f *Attrs[T]) Quarterly() T {
	f.Splice(1, "0")
	f.Splice(2, "0")
	f.Splice(3, "1")
	return f.Splice(4, "1-12/3")
}

// QuarterlyOn runs the event on a day of each quarter at a time.
func (f *Attrs[T]) QuarterlyOn(day int, at ...string) T {
	f.DailyAt(timeOr(at))
	f.Splice(3, strconv.Itoa(day))
	return f.Splice(4, "1-12/3")
}

// Yearly runs the event on January 1st at midnight.
func (f *Attrs[T]) Yearly() T {
	f.Splice(1, "0")
	f.Splice(2, "0")
	f.Splice(3, "1")
	return f.Splice(4, "1")
}

// YearlyOn runs the event yearly on month and day at a time; a day of 0
// is any day ("*").
func (f *Attrs[T]) YearlyOn(month time.Month, day int, at ...string) T {
	f.DailyAt(timeOr(at))
	d := "*"
	if day > 0 {
		d = strconv.Itoa(day)
	}
	f.Splice(3, d)
	return f.Splice(4, strconv.Itoa(int(month)))
}

// Days limits the event to days of the week.
func (f *Attrs[T]) Days(days ...time.Weekday) T {
	vs := make([]int, len(days))
	for i, d := range days {
		vs[i] = int(d)
	}
	return f.Splice(5, ints(vs))
}

// Timezone reads the expression in the named time zone. It panics when
// the zone is unknown.
func (f *Attrs[T]) Timezone(name string) T {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(fmt.Sprintf("schedule: %v", err))
	}
	return f.In(loc)
}

// In reads the expression in loc.
func (f *Attrs[T]) In(loc *time.Location) T {
	f.a.timezone = loc
	return f.self
}

// --- ManagesAttributes ---

// User runs an exec event as a system user (sudo -u, not on Windows).
func (f *Attrs[T]) User(user string) T {
	f.a.user = user
	return f.self
}

// Environments limits the event to the named environments.
func (f *Attrs[T]) Environments(envs ...string) T {
	f.a.environments = append([]string(nil), envs...)
	return f.self
}

// EvenInMaintenanceMode runs the event while the application is down.
func (f *Attrs[T]) EvenInMaintenanceMode() T {
	f.a.evenInMaintenance = true
	return f.self
}

// EvenWhenPaused runs the event while the scheduler is paused.
func (f *Attrs[T]) EvenWhenPaused() T {
	f.a.evenWhenPaused = true
	return f.self
}

// WithoutOverlapping skips the event while a previous run still holds its
// lock, held for expiresAt at most (DefaultExpiresAt by default).
// Callback events need a Name first.
func (f *Attrs[T]) WithoutOverlapping(expiresAt ...time.Duration) T {
	f.check("withoutOverlapping")
	f.a.withoutOverlapping = true
	f.a.expiresAt = DefaultExpiresAt
	if len(expiresAt) > 0 {
		f.a.expiresAt = expiresAt[0]
	}
	return f.self
}

// OnOneServer runs the event on only one server per due time, through a
// cache lock. Callback events need a Name first.
func (f *Attrs[T]) OnOneServer() T {
	f.check("onOneServer")
	f.a.onOneServer = true
	return f.self
}

// RunInBackground runs the event without waiting for it; callback and
// job events cannot run in the background.
func (f *Attrs[T]) RunInBackground() T {
	f.check("runInBackground")
	f.a.background = true
	return f.self
}

// When runs the event only when cond reports true.
func (f *Attrs[T]) When(cond Condition) T {
	f.a.filters = append(f.a.filters, cond)
	return f.self
}

// Skip skips the event when cond reports true.
func (f *Attrs[T]) Skip(cond Condition) T {
	f.a.rejects = append(f.a.rejects, cond)
	return f.self
}

// Name names the event; it is Description.
func (f *Attrs[T]) Name(name string) T { return f.Describe(name) }

// Describe sets the event's description, the source framework's
// description().
func (f *Attrs[T]) Describe(description string) T {
	f.a.description = description
	f.a.hasDescription = true
	return f.self
}

// WithAttributes merges attributes into the event's.
func (f *Attrs[T]) WithAttributes(attributes map[string]any) T {
	if f.a.attributes == nil {
		f.a.attributes = map[string]any{}
	}
	maps.Copy(f.a.attributes, attributes)
	return f.self
}

// --- hooks and output ---

// Before runs h before the event.
func (f *Attrs[T]) Before(h Hook) T {
	f.a.befores = append(f.a.befores, h)
	return f.self
}

// After runs h after the event; it is Then.
func (f *Attrs[T]) After(h Hook) T { return f.Then(h) }

// Then runs h after the event.
func (f *Attrs[T]) Then(h Hook) T {
	f.a.afters = append(f.a.afters, h)
	return f.self
}

// ThenWithOutput runs h after the event, with its output captured; with
// onlyIfOutputExists, only when there is output.
func (f *Attrs[T]) ThenWithOutput(h Hook, onlyIfOutputExists ...bool) T {
	f.a.capture = true
	return f.Then(withOutput(h, onlyIfOutputExists))
}

// OnSuccess runs h after the event when it exited with code 0.
func (f *Attrs[T]) OnSuccess(h Hook) T {
	return f.Then(func(ctx context.Context, x *Execution) error {
		if x.ExitCode == 0 {
			return h(ctx, x)
		}
		return nil
	})
}

// OnSuccessWithOutput is OnSuccess with the output captured.
func (f *Attrs[T]) OnSuccessWithOutput(h Hook, onlyIfOutputExists ...bool) T {
	f.a.capture = true
	return f.OnSuccess(withOutput(h, onlyIfOutputExists))
}

// OnFailure runs h after the event when it exited with a non-zero code.
func (f *Attrs[T]) OnFailure(h Hook) T {
	return f.Then(func(ctx context.Context, x *Execution) error {
		if x.ExitCode != 0 {
			return h(ctx, x)
		}
		return nil
	})
}

// OnFailureWithOutput is OnFailure with the output captured.
func (f *Attrs[T]) OnFailureWithOutput(h Hook, onlyIfOutputExists ...bool) T {
	f.a.capture = true
	return f.OnFailure(withOutput(h, onlyIfOutputExists))
}

func withOutput(h Hook, onlyIfOutputExists []bool) Hook {
	only := len(onlyIfOutputExists) > 0 && onlyIfOutputExists[0]
	return func(ctx context.Context, x *Execution) error {
		if only && strings.TrimSpace(x.Output) == "" {
			return nil
		}
		return h(ctx, x)
	}
}

// PingBefore requests url (GET) before the event.
func (f *Attrs[T]) PingBefore(url string) T { return f.Before(f.ping(url)) }

// PingBeforeIf is PingBefore when cond is true.
func (f *Attrs[T]) PingBeforeIf(cond bool, url string) T {
	if cond {
		return f.PingBefore(url)
	}
	return f.self
}

// ThenPing requests url (GET) after the event.
func (f *Attrs[T]) ThenPing(url string) T { return f.Then(f.ping(url)) }

// ThenPingIf is ThenPing when cond is true.
func (f *Attrs[T]) ThenPingIf(cond bool, url string) T {
	if cond {
		return f.ThenPing(url)
	}
	return f.self
}

// PingOnSuccess requests url (GET) after a successful run.
func (f *Attrs[T]) PingOnSuccess(url string) T { return f.OnSuccess(f.ping(url)) }

// PingOnSuccessIf is PingOnSuccess when cond is true.
func (f *Attrs[T]) PingOnSuccessIf(cond bool, url string) T {
	if cond {
		return f.PingOnSuccess(url)
	}
	return f.self
}

// PingOnFailure requests url (GET) after a failed run.
func (f *Attrs[T]) PingOnFailure(url string) T { return f.OnFailure(f.ping(url)) }

// PingOnFailureIf is PingOnFailure when cond is true.
func (f *Attrs[T]) PingOnFailureIf(cond bool, url string) T {
	if cond {
		return f.PingOnFailure(url)
	}
	return f.self
}

// ping requests url; a failed request is reported, not returned, as in
// the source framework.
func (f *Attrs[T]) ping(url string) Hook {
	s := f.s
	return func(ctx context.Context, _ *Execution) error {
		if err := s.ping(ctx, url); err != nil {
			s.reportErr(ctx, err)
		}
		return nil
	}
}

// SendOutputTo writes the output of command and exec events to path,
// appending with appendTo.
func (f *Attrs[T]) SendOutputTo(path string, appendTo ...bool) T {
	f.a.output = path
	f.a.append = len(appendTo) > 0 && appendTo[0]
	return f.self
}

// AppendOutputTo appends the output of command and exec events to path.
func (f *Attrs[T]) AppendOutputTo(path string) T { return f.SendOutputTo(path, true) }

// StoreOutput captures the output in storage/logs when no output file is
// set.
func (f *Attrs[T]) StoreOutput() T {
	f.a.capture = true
	return f.self
}

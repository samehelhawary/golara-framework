// Package chrono provides a fakeable clock and calendar helpers on plain
// time.Time values.
//
// Code that needs the current time calls [Now] with its context. The clock
// comes from the context ([WithClock]) or, failing that, from the process
// default ([System] unless a test swapped it with [SetDefault]). Tests freeze
// and move time with a [Fake]:
//
//	clock := chrono.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
//	ctx := chrono.WithClock(context.Background(), clock)
//	clock.Travel(time.Hour)
//	chrono.Now(ctx) // 2026-01-02 04:04:05 UTC
//
// The calendar helpers (StartOfDay, EndOfMonth, AddMonthsNoOverflow, ...)
// are pure functions that keep the location of their argument.
// [DiffForHumans] and [Humanize] produce English relative times such as
// "3 hours ago".
package chrono

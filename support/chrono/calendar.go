package chrono

import (
	"context"
	"time"
)

// StartOfMinute returns t truncated to the minute.
func StartOfMinute(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, t.Location())
}

// EndOfMinute returns the last nanosecond of t's minute.
func EndOfMinute(t time.Time) time.Time { return StartOfMinute(t).Add(time.Minute - 1) }

// StartOfHour returns t truncated to the hour.
func StartOfHour(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, t.Location())
}

// EndOfHour returns the last nanosecond of t's hour.
func EndOfHour(t time.Time) time.Time { return StartOfHour(t).Add(time.Hour - 1) }

// StartOfDay returns midnight at the start of t's day.
func StartOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// EndOfDay returns the last nanosecond of t's day.
func EndOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 23, 59, 59, 999999999, t.Location())
}

// StartOfWeek returns the start of the week containing t, where weeks begin
// on weekStart (the source framework defaults to time.Monday).
func StartOfWeek(t time.Time, weekStart time.Weekday) time.Time {
	back := (int(t.Weekday()) - int(weekStart) + 7) % 7
	return StartOfDay(t.AddDate(0, 0, -back))
}

// EndOfWeek returns the last nanosecond of the week containing t, where weeks
// begin on weekStart.
func EndOfWeek(t time.Time, weekStart time.Weekday) time.Time {
	return EndOfDay(StartOfWeek(t, weekStart).AddDate(0, 0, 6))
}

// StartOfMonth returns midnight on the first day of t's month.
func StartOfMonth(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, t.Location())
}

// EndOfMonth returns the last nanosecond of t's month.
func EndOfMonth(t time.Time) time.Time {
	return EndOfDay(time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, t.Location()))
}

// StartOfQuarter returns midnight on the first day of t's quarter.
func StartOfQuarter(t time.Time) time.Time {
	m := (t.Month()-1)/3*3 + 1
	return time.Date(t.Year(), m, 1, 0, 0, 0, 0, t.Location())
}

// EndOfQuarter returns the last nanosecond of t's quarter.
func EndOfQuarter(t time.Time) time.Time {
	s := StartOfQuarter(t)
	return EndOfDay(time.Date(s.Year(), s.Month()+3, 0, 0, 0, 0, 0, t.Location()))
}

// StartOfYear returns midnight on January 1st of t's year.
func StartOfYear(t time.Time) time.Time {
	return time.Date(t.Year(), time.January, 1, 0, 0, 0, 0, t.Location())
}

// EndOfYear returns the last nanosecond of t's year.
func EndOfYear(t time.Time) time.Time {
	return time.Date(t.Year(), time.December, 31, 23, 59, 59, 999999999, t.Location())
}

// DaysInMonth returns the number of days in t's month.
func DaysInMonth(t time.Time) int {
	return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// AddMonthsNoOverflow adds n months, clamping the day to the end of the
// target month: January 31st plus one month is February 28th (or 29th), not
// March 3rd.
func AddMonthsNoOverflow(t time.Time, n int) time.Time {
	first := time.Date(t.Year(), t.Month()+time.Month(n), 1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
	day := min(t.Day(), DaysInMonth(first))
	return first.AddDate(0, 0, day-1)
}

// SubMonthsNoOverflow subtracts n months, clamping the day like
// [AddMonthsNoOverflow].
func SubMonthsNoOverflow(t time.Time, n int) time.Time { return AddMonthsNoOverflow(t, -n) }

// AddYearsNoOverflow adds n years, clamping February 29th to the 28th.
func AddYearsNoOverflow(t time.Time, n int) time.Time { return AddMonthsNoOverflow(t, 12*n) }

// IsSameDay reports whether a and b fall on the same calendar day in a's
// location.
func IsSameDay(a, b time.Time) bool {
	b = b.In(a.Location())
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

// IsToday reports whether t is on the current day of the clock in ctx.
func IsToday(ctx context.Context, t time.Time) bool { return IsSameDay(t, Now(ctx)) }

// IsTomorrow reports whether t is on the day after the current day.
func IsTomorrow(ctx context.Context, t time.Time) bool {
	return IsSameDay(t, Now(ctx).In(t.Location()).AddDate(0, 0, 1))
}

// IsYesterday reports whether t is on the day before the current day.
func IsYesterday(ctx context.Context, t time.Time) bool {
	return IsSameDay(t, Now(ctx).In(t.Location()).AddDate(0, 0, -1))
}

// IsPast reports whether t is before the current time.
func IsPast(ctx context.Context, t time.Time) bool { return t.Before(Now(ctx)) }

// IsFuture reports whether t is after the current time.
func IsFuture(ctx context.Context, t time.Time) bool { return t.After(Now(ctx)) }

// IsWeekend reports whether t is a Saturday or Sunday.
func IsWeekend(t time.Time) bool {
	wd := t.Weekday()
	return wd == time.Saturday || wd == time.Sunday
}

// IsWeekday reports whether t is Monday to Friday.
func IsWeekday(t time.Time) bool { return !IsWeekend(t) }

// IsLeapYear reports whether t's year is a leap year.
func IsLeapYear(t time.Time) bool {
	y := t.Year()
	return y%4 == 0 && (y%100 != 0 || y%400 == 0)
}

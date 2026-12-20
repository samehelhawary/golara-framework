package chrono

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func date(y int, m time.Month, d, h, mi, s, ns int) time.Time {
	return time.Date(y, m, d, h, mi, s, ns, time.UTC)
}

func sameTime(t *testing.T, name string, got, want time.Time) {
	t.Helper()
	if !got.Equal(want) {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

// Source: SupportCarbonTest::testSetTestNowWillPersistBetweenImmutableAndMutableInstance
func TestSetDefaultAndContextClock(t *testing.T) {
	frozen := date(2017, 6, 27, 13, 14, 15, 0)
	if Default() != System() {
		t.Fatal("default clock is not System")
	}
	t.Run("default", func(t *testing.T) {
		SetDefault(t, NewFake(frozen))
		sameTime(t, "Now(nil ctx)", Now(context.TODO()), frozen)
		sameTime(t, "Now(background)", Now(context.Background()), frozen)
	})
	if Default() != System() {
		t.Fatal("SetDefault was not restored")
	}
	other := date(2020, 1, 1, 0, 0, 0, 0)
	ctx := WithClock(context.Background(), NewFake(other))
	sameTime(t, "ctx clock", Now(ctx), other)
	//nolint:staticcheck // a nil context must fall back to the default clock
	if ClockFrom(nil) != System() {
		t.Error("ClockFrom(nil) is not System")
	}
	if d := time.Since(System().Now()); d < 0 || d > time.Second {
		t.Errorf("System clock is off by %v", d)
	}
}

func TestFake(t *testing.T) {
	start := date(2026, 1, 2, 3, 4, 5, 0)
	f := NewFake(start)
	sameTime(t, "frozen", f.Now(), start)
	sameTime(t, "travel", f.Travel(time.Hour), start.Add(time.Hour))
	sameTime(t, "travel back", f.Travel(-2*time.Hour), start.Add(-time.Hour))
	f.TravelTo(start)
	sameTime(t, "travel to", f.Now(), start)
	f.Set(start.AddDate(1, 0, 0))
	sameTime(t, "set", f.Now(), start.AddDate(1, 0, 0))

	f.Set(start)
	f.Resume()
	f.Resume()
	time.Sleep(2 * time.Millisecond)
	if !f.Now().After(start) {
		t.Error("resumed clock did not tick")
	}
	frozen := f.Freeze()
	time.Sleep(2 * time.Millisecond)
	sameTime(t, "refrozen", f.Now(), frozen)

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				f.Travel(time.Second)
				_ = f.Now()
			}
		})
	}
	wg.Wait()
	sameTime(t, "concurrent travel", f.Now(), frozen.Add(800*time.Second))
}

func TestStartAndEnd(t *testing.T) {
	ts := date(2026, 5, 14, 13, 45, 30, 123) // a Thursday
	cases := []struct {
		name      string
		got, want time.Time
	}{
		{"StartOfMinute", StartOfMinute(ts), date(2026, 5, 14, 13, 45, 0, 0)},
		{"EndOfMinute", EndOfMinute(ts), date(2026, 5, 14, 13, 45, 59, 999999999)},
		{"StartOfHour", StartOfHour(ts), date(2026, 5, 14, 13, 0, 0, 0)},
		{"EndOfHour", EndOfHour(ts), date(2026, 5, 14, 13, 59, 59, 999999999)},
		{"StartOfDay", StartOfDay(ts), date(2026, 5, 14, 0, 0, 0, 0)},
		{"EndOfDay", EndOfDay(ts), date(2026, 5, 14, 23, 59, 59, 999999999)},
		{"StartOfWeek Monday", StartOfWeek(ts, time.Monday), date(2026, 5, 11, 0, 0, 0, 0)},
		{"EndOfWeek Monday", EndOfWeek(ts, time.Monday), date(2026, 5, 17, 23, 59, 59, 999999999)},
		{"StartOfWeek Sunday", StartOfWeek(ts, time.Sunday), date(2026, 5, 10, 0, 0, 0, 0)},
		{"StartOfWeek same day", StartOfWeek(ts, time.Thursday), date(2026, 5, 14, 0, 0, 0, 0)},
		{"StartOfWeek Friday", StartOfWeek(ts, time.Friday), date(2026, 5, 8, 0, 0, 0, 0)},
		{"StartOfMonth", StartOfMonth(ts), date(2026, 5, 1, 0, 0, 0, 0)},
		{"EndOfMonth", EndOfMonth(ts), date(2026, 5, 31, 23, 59, 59, 999999999)},
		{"EndOfMonth Feb leap", EndOfMonth(date(2028, 2, 3, 0, 0, 0, 0)), date(2028, 2, 29, 23, 59, 59, 999999999)},
		{"StartOfQuarter", StartOfQuarter(ts), date(2026, 4, 1, 0, 0, 0, 0)},
		{"EndOfQuarter", EndOfQuarter(ts), date(2026, 6, 30, 23, 59, 59, 999999999)},
		{"EndOfQuarter Q4", EndOfQuarter(date(2026, 11, 3, 0, 0, 0, 0)), date(2026, 12, 31, 23, 59, 59, 999999999)},
		{"StartOfYear", StartOfYear(ts), date(2026, 1, 1, 0, 0, 0, 0)},
		{"EndOfYear", EndOfYear(ts), date(2026, 12, 31, 23, 59, 59, 999999999)},
		{"AddMonthsNoOverflow", AddMonthsNoOverflow(date(2026, 1, 31, 10, 0, 0, 0), 1), date(2026, 2, 28, 10, 0, 0, 0)},
		{"AddMonthsNoOverflow leap", AddMonthsNoOverflow(date(2028, 1, 31, 0, 0, 0, 0), 1), date(2028, 2, 29, 0, 0, 0, 0)},
		{"AddMonthsNoOverflow keep", AddMonthsNoOverflow(date(2026, 1, 15, 0, 0, 0, 0), 13), date(2027, 2, 15, 0, 0, 0, 0)},
		{"SubMonthsNoOverflow", SubMonthsNoOverflow(date(2026, 3, 31, 0, 0, 0, 0), 1), date(2026, 2, 28, 0, 0, 0, 0)},
		{"AddYearsNoOverflow", AddYearsNoOverflow(date(2028, 2, 29, 0, 0, 0, 0), 1), date(2029, 2, 28, 0, 0, 0, 0)},
	}
	for _, c := range cases {
		sameTime(t, c.name, c.got, c.want)
	}
	if n := DaysInMonth(date(2026, 2, 1, 0, 0, 0, 0)); n != 28 {
		t.Errorf("DaysInMonth = %d", n)
	}
	loc := time.FixedZone("X", 3600)
	if got := StartOfDay(ts.In(loc)).Location(); got != loc {
		t.Errorf("location not kept: %v", got)
	}
}

func TestPredicates(t *testing.T) {
	now := date(2026, 5, 14, 12, 0, 0, 0) // Thursday
	ctx := WithClock(context.Background(), NewFake(now))
	checks := []struct {
		name string
		got  bool
		want bool
	}{
		{"IsToday", IsToday(ctx, now.Add(time.Hour)), true},
		{"IsToday other", IsToday(ctx, now.AddDate(0, 0, 1)), false},
		{"IsTomorrow", IsTomorrow(ctx, now.AddDate(0, 0, 1)), true},
		{"IsYesterday", IsYesterday(ctx, now.AddDate(0, 0, -1)), true},
		{"IsPast", IsPast(ctx, now.Add(-time.Second)), true},
		{"IsPast future", IsPast(ctx, now.Add(time.Second)), false},
		{"IsFuture", IsFuture(ctx, now.Add(time.Second)), true},
		{"IsWeekend Thu", IsWeekend(now), false},
		{"IsWeekend Sat", IsWeekend(now.AddDate(0, 0, 2)), true},
		{"IsWeekend Sun", IsWeekend(now.AddDate(0, 0, 3)), true},
		{"IsWeekday", IsWeekday(now), true},
		{"IsLeapYear 2028", IsLeapYear(date(2028, 1, 1, 0, 0, 0, 0)), true},
		{"IsLeapYear 1900", IsLeapYear(date(1900, 1, 1, 0, 0, 0, 0)), false},
		{"IsLeapYear 2000", IsLeapYear(date(2000, 1, 1, 0, 0, 0, 0)), true},
		{"IsSameDay zones", IsSameDay(now, now.In(time.FixedZone("Y", 11*3600))), true},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
}

func TestDiffForHumans(t *testing.T) {
	base := date(2026, 5, 14, 12, 0, 0, 0)
	ctx := WithClock(context.Background(), NewFake(base))
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"now", Humanize(ctx, base), "0 seconds ago"},
		{"seconds ago", Humanize(ctx, base.Add(-5*time.Second)), "5 seconds ago"},
		{"one second", Humanize(ctx, base.Add(-time.Second)), "1 second ago"},
		{"hour ago", Humanize(ctx, base.Add(-time.Hour)), "1 hour ago"},
		{"hours from now", Humanize(ctx, base.Add(3*time.Hour+20*time.Minute)), "3 hours from now"},
		{"days", Humanize(ctx, base.AddDate(0, 0, -3)), "3 days ago"},
		{"weeks", Humanize(ctx, base.AddDate(0, 0, -15)), "2 weeks ago"},
		{"months", Humanize(ctx, base.AddDate(0, -2, -1)), "2 months ago"},
		{"years", Humanize(ctx, base.AddDate(-3, -1, 0)), "3 years ago"},
		{"parts", Humanize(ctx, base.Add(-(time.Hour + 5*time.Minute + 3*time.Second)), Parts(2)), "1 hour 5 minutes ago"},
		{"parts skip zero", Humanize(ctx, base.Add(-(time.Hour + 3*time.Second)), Parts(2)), "1 hour 3 seconds ago"},
		{"short", Humanize(ctx, base.Add(-3*time.Hour), Short()), "3h ago"},
		{"short years", Humanize(ctx, base.AddDate(-2, 0, 0), Short()), "2yrs ago"},
		{"short month", Humanize(ctx, base.AddDate(0, 1, 0), Short()), "1mo from now"},
		{"absolute", Humanize(ctx, base.Add(-time.Minute), Absolute()), "1 minute"},
		{"before", DiffForHumans(base, base.Add(time.Hour)), "1 hour before"},
		{"after", DiffForHumans(base.Add(48*time.Hour), base), "2 days after"},
		{"short absolute", DiffForHumans(base, base.Add(90*time.Second), Short(), Absolute(), Parts(0)), "1m"},
		{"month end", DiffForHumans(date(2026, 1, 31, 0, 0, 0, 0), date(2026, 3, 1, 0, 0, 0, 0)), "1 month before"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.name, c.got, c.want)
		}
	}
}

func TestRuntimeForHumans(t *testing.T) {
	cases := map[time.Duration]string{
		1500 * time.Microsecond: "1.50ms",
		time.Second:             "1000.00ms",
		61 * time.Second:        "1m 1s",
		26*time.Hour + 2*time.Second + time.Millisecond: "1d 2h 2s",
	}
	for d, want := range cases {
		if got := RuntimeForHumans(d); got != want {
			t.Errorf("RuntimeForHumans(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestSecondsUntilAndAvailableAt(t *testing.T) {
	base := date(2026, 5, 14, 12, 0, 0, 0)
	ctx := WithClock(context.Background(), NewFake(base))
	if got := SecondsUntil(ctx, base.Add(90*time.Second)); got != 90 {
		t.Errorf("SecondsUntil = %d", got)
	}
	if got := SecondsUntil(ctx, base.Add(-time.Hour)); got != 0 {
		t.Errorf("SecondsUntil past = %d", got)
	}
	sameTime(t, "AvailableAt", AvailableAt(ctx, time.Minute), base.Add(time.Minute))
}

func TestParse(t *testing.T) {
	loc := time.FixedZone("Z2", 2*3600)
	now := time.Date(2026, 5, 14, 12, 30, 0, 0, loc)
	ctx := WithClock(context.Background(), NewFake(now))
	cases := []struct {
		in   string
		want time.Time
	}{
		{"now", now},
		{" Today ", time.Date(2026, 5, 14, 0, 0, 0, 0, loc)},
		{"tomorrow", time.Date(2026, 5, 15, 0, 0, 0, 0, loc)},
		{"yesterday", time.Date(2026, 5, 13, 0, 0, 0, 0, loc)},
		{"@0", time.Unix(0, 0)},
		{"2026-01-02T03:04:05Z", time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)},
		{"2026-01-02T03:04:05.5+01:00", time.Date(2026, 1, 2, 2, 4, 5, 5e8, time.UTC)},
		{"2026-01-02 03:04:05", time.Date(2026, 1, 2, 3, 4, 5, 0, loc)},
		{"2026-01-02 03:04", time.Date(2026, 1, 2, 3, 4, 0, 0, loc)},
		{"2026-01-02", time.Date(2026, 1, 2, 0, 0, 0, 0, loc)},
		{"Fri, 02 Jan 2026 03:04:05 GMT", time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)},
		{"09:15", time.Date(2026, 5, 14, 9, 15, 0, 0, loc)},
	}
	for _, c := range cases {
		got, err := Parse(ctx, c.in)
		if err != nil || !got.Equal(c.want) {
			t.Errorf("Parse(%q) = %v, %v; want %v", c.in, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "next blue moon", "@x", "2026-13-01"} {
		if _, err := Parse(ctx, bad); !errors.Is(err, ErrUnparsable) {
			t.Errorf("Parse(%q) err = %v", bad, err)
		}
	}
}

func TestHasClock(t *testing.T) {
	if HasClock(context.Background()) || HasClock(nil) { //nolint:staticcheck // a nil context is handled
		t.Error("HasClock without a clock = true")
	}
	if !HasClock(WithClock(context.Background(), System())) {
		t.Error("HasClock after WithClock = false")
	}
}

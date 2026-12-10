package schedule

import (
	"testing"
	"time"
)

func at(t *testing.T, loc *time.Location, s string) time.Time {
	t.Helper()
	v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCronMatches(t *testing.T) {
	// Source: dragonmantank/cron-expression's CronExpressionTest isDue
	// cases, as used by Event::expressionPasses.
	tests := []struct {
		expr, at string
		want     bool
	}{
		{"* * * * *", "2026-01-01 00:00", true},
		{"*/5 * * * *", "2026-01-01 00:10", true},
		{"*/5 * * * *", "2026-01-01 00:11", false},
		{"5/15 * * * *", "2026-01-01 00:20", true},
		{"5/15 * * * *", "2026-01-01 00:15", false},
		{"0 1-23/2 * * *", "2026-01-01 03:00", true},
		{"0 1-23/2 * * *", "2026-01-01 04:00", false},
		{"0 0 * * 7", "2026-01-04 00:00", true}, // Sunday as 7
		{"0 0 * * SUN", "2026-01-04 00:00", true},
		{"0 0 * * MON-FRI", "2026-01-05 00:00", true},
		{"0 0 * JAN *", "2026-01-05 00:00", true},
		{"0 0 * FEB *", "2026-01-05 00:00", false},
		{"0 0 ? * 1", "2026-01-05 00:00", true},
		{"0 0 L * *", "2026-02-28 00:00", true},
		{"0 0 L * *", "2026-02-27 00:00", false},
		{"0 0 15W * *", "2026-08-14 00:00", true}, // the 15th is a Saturday
		{"0 0 1W * *", "2026-08-03 00:00", true},  // the 1st is a Saturday
		{"0 0 LW * *", "2026-05-29 00:00", true},  // the 31st is a Sunday
		{"0 0 31W * *", "2026-05-29 00:00", true},
		{"0 0 * * 5L", "2026-01-30 00:00", true}, // last Friday
		{"0 0 * * 5L", "2026-01-23 00:00", false},
		{"0 0 * * 1#2", "2026-01-12 00:00", true}, // second Monday
		{"0 0 * * 1#2", "2026-01-05 00:00", false},
		{"0 0 1 * 1", "2026-01-05 00:00", true}, // day of month or weekday
		{"0 0 1 * 1", "2026-01-01 00:00", true},
		{"0 0 1 * 1", "2026-01-06 00:00", false},
		{"@hourly", "2026-01-01 05:00", true},
		{"@daily", "2026-01-01 00:00", true},
		{"@weekly", "2026-01-04 00:00", true},
		{"@monthly", "2026-02-01 00:00", true},
		{"@yearly", "2026-01-01 00:00", true},
		{"@annually", "2026-01-01 00:01", false},
		{"@midnight", "2026-01-01 00:00", true},
	}
	for _, tt := range tests {
		c, err := ParseCron(tt.expr)
		if err != nil {
			t.Fatalf("%s: %v", tt.expr, err)
		}
		if got := c.Matches(at(t, time.UTC, tt.at)); got != tt.want {
			t.Errorf("%s at %s = %v; want %v", tt.expr, tt.at, got, tt.want)
		}
	}
}

func TestCronInvalid(t *testing.T) {
	for _, expr := range []string{
		"", "* * * *", "60 * * * *", "* 24 * * *", "* * 0 * *", "* * * 13 *",
		"* * * * 8", "*/0 * * * *", "5-1 * * * *", "a * * * *", "1,,2 * * * *",
		"* * * * 1#6", "* * * * 9L", "* * 32W * *", "* * * * x#1", "* * * * 1-a",
		"* * 1-x * *",
	} {
		if _, err := ParseCron(expr); err == nil {
			t.Errorf("ParseCron(%q): want error", expr)
		}
	}
}

func TestCronNext(t *testing.T) {
	c, _ := ParseCron("30 9 * * 1-5")
	got := c.Next(at(t, time.UTC, "2026-01-02 10:00"), false) // a Friday
	if want := at(t, time.UTC, "2026-01-05 09:30"); !got.Equal(want) {
		t.Errorf("Next = %v; want %v", got, want)
	}
	now := at(t, time.UTC, "2026-01-05 09:30")
	if got := c.Next(now, true); !got.Equal(now) {
		t.Errorf("Next allowCurrent = %v", got)
	}
	never, _ := ParseCron("0 0 30 2 *")
	if got := never.Next(now, false); !got.IsZero() {
		t.Errorf("Next of 30 February = %v; want zero", got)
	}
	if c.String() != "30 9 * * 1-5" {
		t.Errorf("String = %q", c.String())
	}
}

func TestCronDaylightSaving(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip(err)
	}
	c, _ := ParseCron("30 2 * * *")
	// 2026-03-08 02:30 does not exist in New York: the run is skipped.
	got := c.Next(at(t, ny, "2026-03-07 03:00"), false)
	if want := at(t, ny, "2026-03-09 02:30"); !got.Equal(want) {
		t.Errorf("Next over spring forward = %v; want %v", got, want)
	}
	// 2026-11-01 01:30 happens twice; both match the wall clock.
	c, _ = ParseCron("30 1 * * *")
	first := time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC).In(ny)  // EDT
	second := time.Date(2026, 11, 1, 6, 30, 0, 0, time.UTC).In(ny) // EST
	if !c.Matches(first) || !c.Matches(second) {
		t.Errorf("fall back: %v %v", c.Matches(first), c.Matches(second))
	}
	// Hourly across spring forward goes from 01:00 to 03:00.
	h, _ := ParseCron("0 * * * *")
	got = h.Next(at(t, ny, "2026-03-08 01:00"), false)
	if got.Hour() != 3 || got.Sub(at(t, ny, "2026-03-08 01:00")) != time.Hour {
		t.Errorf("hourly over spring forward = %v", got)
	}
}

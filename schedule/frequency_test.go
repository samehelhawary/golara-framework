package schedule

import (
	"testing"
	"time"
)

// Source: tests/Console/Scheduling/FrequencyTest.
func TestFrequencies(t *testing.T) {
	h := newHarness(t, date(2020, 10, 10, 10, 10, 10))
	ev := func() *Event { return h.s.Exec("php foo") }
	tests := []struct {
		got  *Event
		want string
	}{
		{ev(), "* * * * *"},
		{ev().EveryMinute(), "* * * * *"},
		{ev().EveryTwoMinutes(), "*/2 * * * *"},
		{ev().EveryThreeMinutes(), "*/3 * * * *"},
		{ev().EveryFourMinutes(), "*/4 * * * *"},
		{ev().EveryFiveMinutes(), "*/5 * * * *"},
		{ev().EveryTenMinutes(), "*/10 * * * *"},
		{ev().EveryFifteenMinutes(), "*/15 * * * *"},
		{ev().EveryThirtyMinutes(), "*/30 * * * *"},
		{ev().Daily(), "0 0 * * *"},
		{ev().DailyAt("13:00"), "0 13 * * *"},
		{ev().DailyAt("13:08:10"), "8 13 * * *"},
		{ev().At("10:15"), "15 10 * * *"},
		{ev().TwiceDaily(), "0 1,13 * * *"},
		{ev().TwiceDaily(3, 15), "0 3,15 * * *"},
		{ev().TwiceDailyAt([2]int{3, 15}, 5), "5 3,15 * * *"},
		{ev().Weekly(), "0 0 * * 0"},
		{ev().WeeklyOn(Monday, "8:00"), "0 8 * * 1"},
		{ev().WeeklyOn(Friday), "0 0 * * 5"},
		{ev().Hourly(), "0 * * * *"},
		{ev().HourlyAt(15), "15 * * * *"},
		{ev().HourlyAt(15, 30, 45), "15,30,45 * * * *"},
		{ev().EveryOddHour(), "0 1-23/2 * * *"},
		{ev().EveryOddHour(30), "30 1-23/2 * * *"},
		{ev().EveryTwoHours(), "0 */2 * * *"},
		{ev().EveryTwoHours(15, 30), "15,30 */2 * * *"},
		{ev().EveryThreeHours(), "0 */3 * * *"},
		{ev().EveryFourHours(25), "25 */4 * * *"},
		{ev().EverySixHours(), "0 */6 * * *"},
		{ev().Monthly(), "0 0 1 * *"},
		{ev().MonthlyOn(4, "15:00"), "0 15 4 * *"},
		{ev().LastDayOfMonth(), "0 0 31 * *"},
		{ev().LastDayOfMonth("13:00"), "0 13 31 * *"},
		{ev().TwiceMonthly(1, 16, "1:30"), "30 1 1,16 * *"},
		{ev().DaysOfMonth(1, 10, 20), "0 0 1,10,20 * *"},
		{ev().Quarterly(), "0 0 1 1-12/3 *"},
		{ev().QuarterlyOn(4, "15:00"), "0 15 4 1-12/3 *"},
		{ev().Yearly(), "0 0 1 1 *"},
		{ev().YearlyOn(4, 5, "15:08"), "8 15 5 4 *"},
		{ev().Mondays().YearlyOn(7, 0, "09:01"), "1 9 * 7 1"},
		{ev().Weekdays(), "* * * * 1-5"},
		{ev().Weekends(), "* * * * 6,0"},
		{ev().Mondays(), "* * * * 1"},
		{ev().Tuesdays(), "* * * * 2"},
		{ev().Wednesdays(), "* * * * 3"},
		{ev().Thursdays(), "* * * * 4"},
		{ev().Fridays(), "* * * * 5"},
		{ev().Saturdays(), "* * * * 6"},
		{ev().Sundays(), "* * * * 0"},
		{ev().Days(Monday, Wednesday, Friday), "* * * * 1,3,5"},
		{ev().Weekdays().Hourly(), "0 * * * 1-5"},
		{ev().Weekdays().Daily().Fridays(), "0 0 * * 5"},
		{ev().Cron("1 2 3 4 5"), "1 2 3 4 5"},
		{ev().Splice(3, "*/2"), "* * */2 * *"},
	}
	for i, tt := range tests {
		if got := tt.got.Expression(); got != tt.want {
			t.Errorf("%d: expression = %q; want %q", i, got, tt.want)
		}
	}
}

func TestRepeatEvery(t *testing.T) {
	h := newHarness(t, date(2026, 1, 1, 0, 0, 0))
	for _, tt := range []struct {
		e    *Event
		want int
	}{
		{h.s.Exec("x").EverySecond(), 1},
		{h.s.Exec("x").EveryTwoSeconds(), 2},
		{h.s.Exec("x").EveryFiveSeconds(), 5},
		{h.s.Exec("x").EveryTenSeconds(), 10},
		{h.s.Exec("x").EveryFifteenSeconds(), 15},
		{h.s.Exec("x").EveryTwentySeconds(), 20},
		{h.s.Exec("x").EveryThirtySeconds(), 30},
	} {
		if tt.e.RepeatSeconds() != tt.want || !tt.e.IsRepeatable() || tt.e.Expression() != "* * * * *" {
			t.Errorf("repeat %d: got %d %s", tt.want, tt.e.RepeatSeconds(), tt.e.Expression())
		}
	}
	for _, n := range []int{0, -1, 7} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("RepeatEvery(%d): want panic", n)
				}
			}()
			h.s.Exec("x").RepeatEvery(n)
		}()
	}
}

func TestInvalidDefinitionsPanic(t *testing.T) {
	h := newHarness(t, date(2026, 1, 1, 0, 0, 0))
	for name, fn := range map[string]func(){
		"cron":       func() { h.s.Exec("x").Cron("nope") },
		"splice":     func() { h.s.Exec("x").Splice(6, "1") },
		"time":       func() { h.s.Exec("x").DailyAt("25:00") },
		"time text":  func() { h.s.Exec("x").DailyAt("ab:00") },
		"timezone":   func() { h.s.Exec("x").Timezone("Nowhere/City") },
		"background": func() { h.s.Call(nil).RunInBackground() },
		"overlap":    func() { h.s.Call(nil).WithoutOverlapping() },
		"one server": func() { h.s.Call(nil).OnOneServer() },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: want panic", name)
				}
			}()
			fn()
		}()
	}
	// Named callbacks may prevent overlapping and run on one server.
	e := h.s.Call(nil).Name("x").WithoutOverlapping(time.Minute).OnOneServer()
	if !e.IsWithoutOverlapping() || e.ExpiresAt() != time.Minute || !e.IsOnOneServer() {
		t.Error("named callback attributes not set")
	}
}

func TestBetween(t *testing.T) {
	// Source: EventTest / FrequencyTest between and unlessBetween.
	h := newHarness(t, date(2026, 1, 1, 9, 30, 0))
	ctx := h.ctx()
	in := h.s.Exec("x").Between("9:00", "10:00")
	out := h.s.Exec("x").UnlessBetween("9:00", "10:00")
	night := h.s.Exec("x").Between("22:00", "02:00")
	if !in.FiltersPass(ctx) || out.FiltersPass(ctx) || night.FiltersPass(ctx) {
		t.Errorf("at 9:30: in %v out %v night %v", in.FiltersPass(ctx), out.FiltersPass(ctx), night.FiltersPass(ctx))
	}
	h.clock.Set(date(2026, 1, 1, 23, 0, 0))
	if !night.FiltersPass(ctx) || in.FiltersPass(ctx) {
		t.Error("at 23:00")
	}
	h.clock.Set(date(2026, 1, 2, 1, 0, 0))
	if !night.FiltersPass(ctx) {
		t.Error("at 01:00 over midnight")
	}
	// Read in the event's zone.
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skip(err)
	}
	h.clock.Set(date(2026, 1, 1, 0, 30, 0)) // 09:30 in Tokyo
	if !h.s.Exec("x").In(tokyo).Between("9:00", "10:00").FiltersPass(ctx) {
		t.Error("between in Tokyo")
	}
}

package validation

import (
	"testing"
	"time"
)

// Cases ported from tests/Validation/ValidationValidatorTest.php. The clock
// is fixed at testNow (2024-06-15 12:00 UTC); "date('d/m/Y')" in the
// source is today under that clock.

func TestDateRule(t *testing.T) {
	// testValidateDate; expectations probed against PHP 8 strtotime/checkdate.
	runCases(t, []ruleCase{
		{"date", X("2000-01-01"), true},
		{"date", X("01/01/2000"), true},
		{"date", X("1325376000"), false},
		{"date", X("Not a date"), false},
		{"date", X([]any{"Not", "a", "date"}), false},
		{"date", X(testNow), true},
		{"date", X("2000-01-01T10:00:00Z"), true},
		{"date", X("2000-01-01 10:00:00"), true},
		{"date", X("2000-01-01 10:00:00.123"), true},
		{"date", X("2000-02-30"), false},
		{"date", X("2000-13-01"), false},
		{"date", X("2000-01-01 25:00:00"), false},
		{"date", X("02-01-2000"), true},
		{"date", X("1 January 2000"), true},
		{"date", X("Jan 1 2000"), true},
		{"date", X("January 1, 2000"), true},
		{"date", X("Sat, 01 Jan 2000 00:00:00 +0000"), true},
		{"date", X("20000101"), true},
		{"date", X("2000/01/02"), true},
		{"date", X("2000-1-1"), true},
		{"date", X("00-01-01"), true},
		{"date", X("1/2/00"), true},
		{"date", X("now"), false},
		{"date", X("today"), false},
		{"date", X("+1 day"), false},
		{"date", X("10:00"), false},
		{"date", X("foo"), false},
		{"date", X(1.0), false},
	})
}

func TestDateFormatRule(t *testing.T) {
	// testValidateDateAndFormat; expectations probed against PHP 8
	// DateTime::createFromFormat.
	runCases(t, []ruleCase{
		{"date_format:Y-m-d", X("2000-01-01"), true},
		{"date_format:Y-m-d", X("01/01/2001"), false},
		{"date_format:Y-m-d", X("2000-01-32"), false},
		{"date_format:Y-m-d", X("2000-1-1"), false},
		{"date_format:Y-m-d", X("2000-02-30"), false},
		{"date_format:Y-m-d H:i:s", X("2000-01-01 17:43:59"), true},
		{"date_format:H:i:s", X("17:43:59"), true},
		{"date_format:H:i", X("17:43:59"), false},
		{"date_format:H:i", X("17:43"), true},
		{"date_format:d/m/Y", X("01/02/2000"), true},
		{`date_format:Y-m-d\TH:i:sP`, X("2000-01-01T17:43:59+02:00"), true},
		{`date_format:Y-m-d\TH:i:sP`, X("2000-01-01T17:43:59Z"), false},
		{`date_format:Y-m-d\TH:i:sp`, X("2000-01-01T17:43:59Z"), true},
		{`date_format:Y-m-d\TH:i:s.uP`, X("2000-01-01T17:43:59.000000+02:00"), true},
		{"date_format:D d M Y", X("Sat 01 Jan 2000"), true},
		{"date_format:D d M Y", X("Mon 01 Jan 2000"), false},
		{"date_format:D, d M Y", X("Sat, 01 Jan 2000"), false}, // the comma splits it into two formats, as in the source
		{"date_format:U", X("1700000000"), true},
		{"date_format:U", X(1700000000.0), true},
		{"date_format:j F Y", X("1 January 2000"), true},
		{"date_format:g:i A", X("1:30 PM"), true},
		{"date_format:G", X("24"), false},
		{"date_format:Y-m-d e", X("2000-01-01 Europe/Paris"), true},
		{"date_format:Y-m-d T", X("2000-01-01 UTC"), true},
		{"date_format:d-m-y", X("01-02-03"), true},
		{"date_format:Y m d", X("2000 01 01"), true},
		{"date_format:z Y", X("0 2000"), true},
		{"date_format:N", X("3"), false},
		{"date_format:Y-m-d,d/m/Y", X("31/12/2000"), true}, // testValidateDateFormatWithMultipleFormats
		{"date_format:Y-m-d", X([]any{"2000-01-01"}), false},
	})
}

func TestBeforeAfterRules(t *testing.T) {
	se := func(start, ends any) map[string]any { return map[string]any{"start": start, "ends": ends} }
	today := testNow.Format("02/01/2006")
	todayISO := testNow.Format("2006-01-02")
	runCases(t, []ruleCase{
		// testBeforeAndAfter
		{"before:2012-01-01", X("2000-01-01"), true},
		{"before:2012-01-01", X([]any{"2000-01-01"}), false},
		{"before:2012-01-01", X(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)), true},
		{"after:2000-01-01", X("2012-01-01"), true},
		{"after:2000-01-01", X([]any{"2012-01-01"}), false},
		{"before:2012-01-01 17:44|after:2012-01-01 17:43:58", X("2012-01-01 17:43:59"), true},
		{"before:2012-01-01 17:44:02|after:2012-01-01 17:44", X("2012-01-01 17:44:01"), true},
		{"before:2012-01-01 17:44:00", X("2012-01-01 17:44"), false},
		{"after:2012-01-01 17:44:00", X("2012-01-01 17:44"), false},
		{"before:17:44|after:17:43:58", X("17:43:59"), true},
		{"before:17:44:02|after:17:44", X("17:44:01"), true},
		{"before:17:44:00", X("17:44"), false},
		{"before:1970-01-01", X("0001-01-01T00:00"), true},
		{"after:1970-01-01", X("0001-01-01T00:00"), false},
		// testBeforeAndAfterWithFormat
		{"before:31/02/2012", X("31/12/2000"), false},
		{"before:31/02/2012", X([]any{"31/12/2000"}), false},
		{"date_format:d/m/Y|before:31/12/2012", X("31/12/2000"), true},
		{"after:31/12/2000", X("31/12/2012"), false},
		{"date_format:d/m/Y|after:31/12/2000", X("31/12/2012"), true},
		{"date_format:d/m/Y|after:yesterday|before:tomorrow", X(today), true},
		{"date_format:d/m/Y|after:today", X(today), false},
		{"date_format:d/m/Y|before:today", X(today), false},
		{"after:yesterday|before:tomorrow", X(todayISO), true},
		{"after:today", X(todayISO), false},
		{"before:today", X(todayISO), false},
		{"date_format:Y-m-d H:i:s|before:2012-01-01 17:44:01|after:2012-01-01 17:43:59", X("2012-01-01 17:44:00"), true},
		{"date_format:Y-m-d H:i:s|before:2012-01-01 17:44:00", X("2012-01-01 17:44:00"), false},
		{"date_format:H:i:s|before:17:44:01|after:17:43:59", X("17:44:00"), true},
		// testWeakBeforeAndAfter
		{"before_or_equal:2012-01-15", X("2012-01-15"), true},
		{"before_or_equal:2012-01-16", X("2012-01-15"), true},
		{"before_or_equal:2012-01-14", X("2012-01-15"), false},
		{"date_format:d/m/Y|before_or_equal:15/01/2012", X("15/01/2012"), true},
		{"date_format:d/m/Y|before_or_equal:14/01/2012", X("15/01/2012"), false},
		{"date_format:d/m/Y|before_or_equal:today", X(today), true},
		{"date_format:d/m/Y|before_or_equal:yesterday", X(today), false},
		{"after_or_equal:2012-01-15", X("2012-01-15"), true},
		{"after_or_equal:2012-01-16", X("2012-01-15"), false},
		{"date_format:d/m/Y|after_or_equal:16/01/2012", X("15/01/2012"), false},
		{"date_format:d/m/Y|after_or_equal:today", X(today), true},
		{"date_format:d/m/Y|after_or_equal:tomorrow", X(today), false},
		// testValidateDateEquals
		{"date_equals:2000-01-01", X("2000-01-01"), true},
		{"date_equals:2000-01-01", X("2000-01-02"), false},
		{"date_equals:today", X(todayISO), true},
		{"date_equals:2000-01-01", X(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)), true},
		{"date_format:d/m/Y|date_equals:15/01/2012", X("15/01/2012"), true},
		{"date_equals:foo", X("bar"), true}, // null === null
		// relative expressions
		{"after:+1 day", X("2024-06-17"), true},
		{"after:+1 week", X("2024-06-17"), false},
		{"before:2 weeks ago", X("2024-05-01"), true},
		{"after:next monday", X("2024-06-18"), true},
		{"before:last friday", X("2024-06-13"), true},
		{"after:@1700000000", X("2024-01-01"), true},
		{"before:midnight", X("2024-06-14 23:00"), true},
		{"after:noon", X("2024-06-15 13:00"), true},
		{"before:2024-06-15 10:00 +02:00", X("2024-06-15 07:59 UTC"), true},
		{"before:2000-01-01", X(true), false},
	})
	set, err := Rules{"start": "after:2000-01-01", "ends": "after:start"}.Compile()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		data map[string]any
		want bool
	}{
		{se("2012-01-01", "2013-01-01"), true},
		{se("2012-01-01", "2000-01-01"), false},
		{se(time.Date(2012, 1, 1, 0, 0, 0, 0, time.UTC), "2013-01-01"), true},
	} {
		if got := set.Validate(testCtx(), c.data).Passes(); got != c.want {
			t.Errorf("after:start %v = %v", c.data, got)
		}
	}
	pairs := []struct {
		rules Rules
		data  map[string]any
		want  bool
	}{
		{Rules{"start": "before:ends", "ends": "after:start"}, se("today", "tomorrow"), true},
		{Rules{"start": "after:01/01/2000", "ends": "after:start"}, se("31/12/2012", "31/12/2013"), false},
		{Rules{"start": "date_format:d/m/Y|after:31/12/2000", "ends": "date_format:d/m/Y|after:start"}, se("31/12/2012", "31/12/2013"), true},
		{Rules{"start": "date_format:d/m/Y|after:31/12/2000", "ends": "date_format:d/m/Y|after:start"}, se("31/12/2012", "31/12/2000"), false},
		{Rules{"start": "date_format:d/m/Y|before:ends", "ends": "date_format:d/m/Y|after:start"}, se("invalid", "invalid"), false},
		{Rules{"start": "date_format:d/m/Y|before:ends", "ends": "date_format:d/m/Y|after:start"}, se("31/12/2012", nil), false},
		{Rules{"start": "date_format:d/m/Y|before:ends", "ends": "nullable|date_format:d/m/Y|after:start"}, se("31/12/2012", nil), true},
		{Rules{"start": "before:ends"}, se("31/12/2012", nil), false},
		{Rules{"start": "before:ends", "ends": "nullable"}, se("31/12/2012", nil), false},
		{Rules{"start": "date_format:Y-m-d|before:ends", "ends": "date_format:d/m/Y"}, se("2012-12-31", "01/01/2013"), true},
	}
	for i, c := range pairs {
		set, err := c.rules.Compile()
		if err != nil {
			t.Fatal(err)
		}
		if got := set.Validate(testCtx(), c.data).Passes(); got != c.want {
			t.Errorf("pair #%d %v: passes = %v, want %v", i, c.data, got, c.want)
		}
	}
}

func TestPHPDateHelpers(t *testing.T) {
	ts := time.Date(2024, 3, 1, 13, 5, 9, 123456000, time.FixedZone("", 3600))
	got := formatPHP(ts, `D l N w z S W F M n t L o y a A g h G v e T O Z c r \Y`)
	want := "Fri Friday 5 5 60 st 09 March Mar 3 31 1 2024 24 pm PM 1 01 13 123 +01:00  +0100 3600 2024-03-01T13:05:09+01:00 Fri, 01 Mar 2024 13:05:09 +0100 Y"
	if got != want {
		t.Errorf("formatPHP:\n got %q\nwant %q", got, want)
	}
	for d, s := range map[int]string{1: "st", 2: "nd", 3: "rd", 4: "th", 11: "th", 12: "th", 13: "th", 21: "st", 22: "nd", 23: "rd"} {
		if ordinalSuffix(d) != s {
			t.Errorf("ordinalSuffix(%d)", d)
		}
	}
	if formatPHP(time.Date(-44, 3, 15, 0, 0, 0, 0, time.UTC), "Y") != "-0044" {
		t.Error("negative year")
	}
	for _, c := range []struct {
		format, value string
		ok            bool
	}{
		{"jS F Y", "1st March 2024", true},
		{"jS F Y", "1xx March 2024", false},
		{"l, d-M-y", "Friday, 01-Mar-24", true},
		{"h:i a", "12:30 am", true},
		{"h:i a", "13:30 am", false},
		{"Y-m-d H:i:s.v", "2024-01-01 00:00:00.123", true},
		{"Y#m#d", "2024/01/01", true},
		{"Y?m?d", "2024x01x01", true},
		{"Y-m-d*", "2024-01-01abc", true},
		{"Y-m-d+", "2024-01-01 trailing", true},
		{"U", "-100", true},
		{"Y", "-0044", true},
		{"Y-m-d O", "2024-01-01 +0200", true},
		{"Y-m-d e", "2024-01-01 Mars/Base", false},
		{"Y-m-d e", "2024-01-01 ", false},
		{"Y-m-d e", "2024-01-01 GMT", true},
		{"Y-m-d", "2024-01-01x", false},
		{"F", "Foo", false},
		{"\\Y", "Y", true},
		{"\\Y", "X", false},
		{"Y-m-d|", "2000-01-01", true},
	} {
		if _, ok := parsePHPFormat(c.format, c.value, time.UTC); ok != c.ok {
			t.Errorf("parsePHPFormat(%q, %q) ok = %v", c.format, c.value, ok)
		}
	}
	tt, _ := parsePHPFormat("g:i A", "12:15 AM", time.UTC)
	if tt.Hour() != 0 {
		t.Error("12 AM")
	}
	tt, _ = parsePHPFormat("z", "59", time.UTC)
	if tt.Month() != time.March {
		t.Error("day of year")
	}
	for _, s := range []string{"", "next fooday", "13:00 pm", "25:00", "2000-02-31 garbage", "@x", "@99999999999999999999"} {
		if _, ok := parseDateString(s, testNow); ok {
			t.Errorf("parseDateString(%q) ok", s)
		}
	}
	for s, want := range map[string]time.Time{
		"this week":                      testNow.AddDate(0, 0, 0),
		"next month":                     testNow.AddDate(0, 1, 0),
		"last year":                      testNow.AddDate(-1, 0, 0),
		"+1 fortnight":                   testNow.AddDate(0, 0, 14),
		"+90 minutes":                    testNow.Add(90 * time.Minute),
		"+5 sec":                         testNow.Add(5 * time.Second),
		"+2 hours":                       testNow.Add(2 * time.Hour),
		"last saturday":                  time.Date(2024, 6, 8, 0, 0, 0, 0, time.UTC),
		"next saturday":                  time.Date(2024, 6, 22, 0, 0, 0, 0, time.UTC),
		"this sunday":                    time.Date(2024, 6, 16, 0, 0, 0, 0, time.UTC),
		"12:00 pm":                       time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC),
		"12:00 am":                       time.Date(2024, 6, 15, 0, 0, 0, 0, time.UTC),
		"June 3rd, 2024":                 time.Date(2024, 6, 3, 0, 0, 0, 0, time.UTC),
		"3rd June 2024":                  time.Date(2024, 6, 3, 0, 0, 0, 0, time.UTC),
		"2024-06-03 Z":                   time.Date(2024, 6, 3, 0, 0, 0, 0, time.UTC),
		"2024-06-03 10:00:00.1234567891": time.Date(2024, 6, 3, 10, 0, 0, 123456789, time.UTC),
	} {
		pd, ok := parseDateString(s, testNow)
		if !ok || !pd.t.Equal(want) {
			t.Errorf("parseDateString(%q) = %v %v, want %v", s, pd.t, ok, want)
		}
	}
	if checkDate(2000, 0, 1) || !checkDate(2000, 2, 29) || checkDate(1900, 2, 29) {
		t.Error("checkDate")
	}
}

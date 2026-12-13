package database

import (
	"context"
	"testing"
	"time"
)

// A time in any zone keeps its instant through a column without a time
// zone: PostgreSQL's timestamp, MySQL's and MariaDB's datetime. The
// PostgreSQL driver wrote the clock reading and read it back as UTC, so
// 10:00+05:00 came back as 10:00 UTC. A date column keeps the date of
// the time's own zone.
func TestIntegrationTimeZones(t *testing.T) {
	for name, c := range integrationConns(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			table := "golara_it_tz_" + name
			ts := "datetime(6)"
			if name == "pgsql" {
				ts = "timestamp(6)"
			}
			_ = c.Statement(ctx, "drop table if exists "+table)
			if err := c.Statement(ctx, "create table "+table+" (n integer not null, at "+ts+" null, day date null)"); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = c.Statement(ctx, "drop table "+table) }()

			east := time.Date(2026, 3, 1, 2, 30, 0, 0, time.FixedZone("east", 5*3600))
			west := time.Date(2026, 3, 1, 22, 30, 0, 0, time.FixedZone("west", -3*3600))
			for i, at := range []time.Time{east, west, east.UTC()} {
				if err := c.Insert(ctx, "insert into "+table+" (n, at, day) values (?, ?, ?)", i, at, at); err != nil {
					t.Fatal(err)
				}
			}
			for i, want := range []time.Time{east, west, east} {
				r, ok, err := c.SelectOne(ctx, "select at from "+table+" where n = ?", i)
				if err != nil || !ok {
					t.Fatalf("row %d: %v %v", i, ok, err)
				}
				got, _ := r.Get("at")
				if at, isTime := got.(time.Time); !isTime || !at.Equal(want) {
					t.Errorf("row %d: read %v, wrote %v", i, got, want)
				}
			}
			// A comparison binds the time the same way.
			n, err := c.Select(ctx, "select n from "+table+" where at = ?", west)
			if err != nil || len(n) != 1 {
				t.Errorf("where at = west: %d rows, %v", len(n), err)
			}
			// The date is the one of the time's own zone, on PostgreSQL as before.
			if name == "pgsql" {
				r, _, err := c.SelectOne(ctx, "select to_char(day, 'YYYY-MM-DD') as d from "+table+" where n = 0")
				if d, _ := r.Get("d"); err != nil || d != "2026-03-01" {
					t.Errorf("date = %v, %v", d, err)
				}
			}
		})
	}
}

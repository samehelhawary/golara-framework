package otel

import (
	"context"
	"strings"
	"testing"
)

func vars(m map[string]string) lookup {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestConfigFrom(t *testing.T) {
	c := configFrom(vars(nil), "blog")
	if c.Disabled || c.ServiceName != "blog" || c.Exporter != ExporterOTLP {
		t.Errorf("defaults: %+v", c)
	}
	c = configFrom(vars(map[string]string{"OTEL_SDK_DISABLED": "TRUE", "OTEL_SERVICE_NAME": "api", "OTEL_TRACES_EXPORTER": " Console "}), "blog")
	if !c.Disabled || c.ServiceName != "api" || c.Exporter != ExporterConsole {
		t.Errorf("set: %+v", c)
	}
}

func TestNewExporter(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{ExporterOTLP, ExporterConsole} {
		if e, err := newExporter(ctx, name, vars(nil)); err != nil || e == nil {
			t.Errorf("%s: %v %v", name, e, err)
		}
	}
	if e, err := newExporter(ctx, ExporterNone, vars(nil)); err != nil || e != nil {
		t.Errorf("none: %v %v", e, err)
	}
	if _, err := newExporter(ctx, "zipkin", vars(nil)); err == nil || !strings.Contains(err.Error(), "otlp, console or none") {
		t.Errorf("zipkin: %v", err)
	}
	if _, err := newExporter(ctx, ExporterOTLP, vars(map[string]string{"OTEL_EXPORTER_OTLP_PROTOCOL": "grpc"})); err == nil || !strings.Contains(err.Error(), "http/protobuf") {
		t.Errorf("grpc: %v", err)
	}
}

func TestSummarize(t *testing.T) {
	for sql, want := range map[string]string{
		`select * from "posts" where id = ?`:                "SELECT posts",
		"insert into `users` (`email`) values (?)":          "INSERT users",
		`update posts set title = ?`:                        "UPDATE posts",
		`delete from sessions where id = ?`:                 "DELETE sessions",
		`create table if not exists "jobs" (id integer)`:    "CREATE jobs",
		`select count(*) as aggregate from (select 1) as t`: "SELECT",
		`PRAGMA foreign_keys = ON`:                          "PRAGMA",
		`select * from [dbo].[orders]`:                      "SELECT dbo.orders",
	} {
		op, table := summarize(sql)
		got := strings.TrimSpace(op + " " + table)
		if got != want {
			t.Errorf("%s: %q, want %q", sql, got, want)
		}
	}
}

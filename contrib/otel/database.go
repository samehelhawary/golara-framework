package otel

import (
	"context"
	"regexp"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/samehelhawary/golara-framework/database"
)

// traceQueries adds a span for each query of every connection, those
// already made and those the manager makes later.
func traceQueries(db *database.Manager, tracer trace.Tracer) {
	listen := func(c *database.Connection) {
		c.Listen(func(ctx context.Context, e database.QueryExecuted) { querySpan(ctx, tracer, e) })
	}
	for _, c := range db.Connections() {
		listen(c)
	}
	db.AfterResolving(listen)
}

// querySpan records a query that ran: the listener runs when it is done,
// so the span starts its duration before now. Only queries inside a
// trace (a request, a job, a span of the application's) are recorded,
// not those of migrations or commands that nothing traces.
func querySpan(ctx context.Context, tracer trace.Tracer, e database.QueryExecuted) {
	if !trace.SpanContextFromContext(ctx).IsValid() {
		return
	}
	end := time.Now()
	op, table := summarize(e.SQL)
	name := op
	if table != "" {
		name += " " + table
	}
	system := dbSystem(e.Connection)
	if name == "" {
		name = system
	}
	attrs := []attribute.KeyValue{
		attribute.String("db.system.name", system),
		attribute.String("db.query.text", e.SQL),
	}
	if op != "" {
		attrs = append(attrs, attribute.String("db.operation.name", op))
	}
	if table != "" {
		attrs = append(attrs, attribute.String("db.collection.name", table))
	}
	if e.Connection != nil {
		if ns := e.Connection.DatabaseName(); ns != "" {
			attrs = append(attrs, attribute.String("db.namespace", ns))
		}
	}
	if e.ConnectionName != "" {
		attrs = append(attrs, attribute.String("golara.db.connection", e.ConnectionName))
	}
	_, span := tracer.Start(ctx, name,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithTimestamp(end.Add(-e.Time)),
		trace.WithAttributes(attrs...),
	)
	span.End(trace.WithTimestamp(end))
}

// dbSystem is the db.system.name of a connection's driver.
func dbSystem(c *database.Connection) string {
	if c == nil {
		return "other_sql"
	}
	switch d := c.DriverName(); d {
	case "pgsql", "postgres", "postgresql":
		return "postgresql"
	case "sqlsrv":
		return "microsoft.sql_server"
	case "sqlite", "mysql", "mariadb":
		return d
	case "":
		return "other_sql"
	default:
		return d
	}
}

// tableAfter finds the first table of a query: a name, perhaps quoted
// and schema-qualified, after FROM, INTO, UPDATE, TABLE or JOIN.
var tableAfter = regexp.MustCompile(`(?i)\b(?:from|into|update|table(?:\s+if\s+(?:not\s+)?exists)?|join)\s+([A-Za-z0-9_."'\x60\[\]]+)`)

// summarize returns a query's operation (SELECT, INSERT...) and its first
// table, when the text shows them simply; else "" for the table.
func summarize(sql string) (op, table string) {
	s := strings.TrimSpace(sql)
	if i := strings.IndexFunc(s, func(r rune) bool { return r == ' ' || r == '\n' || r == '\t' || r == '(' }); i > 0 {
		op = strings.ToUpper(s[:i])
	} else {
		op = strings.ToUpper(s)
	}
	switch op {
	case "SELECT", "INSERT", "UPDATE", "DELETE", "REPLACE", "CREATE", "DROP", "ALTER", "TRUNCATE":
	default:
		return op, ""
	}
	if m := tableAfter.FindStringSubmatch(s); m != nil {
		table = strings.NewReplacer(`"`, "", "'", "", "`", "", "[", "", "]", "").Replace(m[1])
	}
	return op, table
}

package otel

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/trace"
)

// logAttrs are the trace and span ids of the span in ctx, for log
// records (log.Manager.ShareContextFunc).
func logAttrs(ctx context.Context) []slog.Attr {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return nil
	}
	return []slog.Attr{slog.String("trace_id", sc.TraceID().String()), slog.String("span_id", sc.SpanID().String())}
}

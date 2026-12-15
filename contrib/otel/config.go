package otel

import (
	"context"
	"fmt"
	"os"
	"strings"

	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"

	"github.com/samehelhawary/golara-framework/config/env"
)

// Exporters are the values of OTEL_TRACES_EXPORTER that the provider
// understands: otlp (the default) sends spans to an OpenTelemetry
// collector over HTTP, console prints them to standard output, and none
// turns tracing off.
const (
	ExporterOTLP    = "otlp"
	ExporterConsole = "console"
	ExporterNone    = "none"
)

// Config is the provider's configuration, read from the environment.
type Config struct {
	// Disabled turns tracing off (OTEL_SDK_DISABLED=true).
	Disabled bool
	// ServiceName names the application in the traces
	// (OTEL_SERVICE_NAME, else app.name).
	ServiceName string
	// Exporter is OTEL_TRACES_EXPORTER: ExporterOTLP, ExporterConsole or
	// ExporterNone.
	Exporter string
}

// lookup reads a variable: the process environment first, then the
// application's .env file, as the rest of the configuration does.
type lookup func(key string) (string, bool)

func envLookup(e *env.Env) lookup {
	return func(key string) (string, bool) {
		if v, ok := os.LookupEnv(key); ok {
			return v, true
		}
		if e != nil {
			return e.Get(key)
		}
		return "", false
	}
}

func configFrom(get lookup, appName string) Config {
	var c Config
	if v, _ := get("OTEL_SDK_DISABLED"); strings.EqualFold(strings.TrimSpace(v), "true") {
		c.Disabled = true
	}
	c.ServiceName, _ = get("OTEL_SERVICE_NAME")
	if c.ServiceName == "" {
		c.ServiceName = appName
	}
	c.Exporter, _ = get("OTEL_TRACES_EXPORTER")
	c.Exporter = strings.ToLower(strings.TrimSpace(c.Exporter))
	if c.Exporter == "" {
		c.Exporter = ExporterOTLP
	}
	return c
}

// exportDotEnv copies the OTEL_* variables of the .env file that the
// process environment does not set into it, because the SDK and the
// OTLP exporter read their settings (endpoint, headers, sampler,
// resource attributes) from the process environment.
func exportDotEnv(e *env.Env) {
	if e == nil {
		return
	}
	for _, k := range e.Keys() {
		if !strings.HasPrefix(k, "OTEL_") {
			continue
		}
		if _, ok := os.LookupEnv(k); ok {
			continue
		}
		if v, ok := e.Get(k); ok {
			_ = os.Setenv(k, v)
		}
	}
}

// newExporter builds the exporter OTEL_TRACES_EXPORTER names; nil for
// ExporterNone.
func newExporter(ctx context.Context, name string, get lookup) (sdktrace.SpanExporter, error) {
	switch name {
	case ExporterOTLP:
		proto, _ := get("OTEL_EXPORTER_OTLP_TRACES_PROTOCOL")
		if proto == "" {
			proto, _ = get("OTEL_EXPORTER_OTLP_PROTOCOL")
		}
		if proto != "" && proto != "http/protobuf" {
			return nil, fmt.Errorf("otel: OTLP protocol %q is not supported: use http/protobuf (port 4318), or pass your exporter in Provider.Exporter", proto)
		}
		return otlptracehttp.New(ctx)
	case ExporterConsole:
		return stdouttrace.New(stdouttrace.WithPrettyPrint())
	case ExporterNone:
		return nil, nil
	}
	return nil, fmt.Errorf("otel: OTEL_TRACES_EXPORTER %q is not supported: use otlp, console or none", name)
}

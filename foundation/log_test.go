package foundation

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/config/env"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/ctxdata"
	"github.com/samehelhawary/golara-framework/log"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// TestDefaultLoggerFromConfig boots an app end to end: .env, then the
// logging config, then a daily channel. The ctxdata values must appear in the
// log file.
func TestDefaultLoggerFromConfig(t *testing.T) {
	base := t.TempDir()
	writeFile(t, filepath.Join(base, ".env"), "APP_NAME=Smoke\nLOG_CHANNEL=daily\n")
	clock := chrono.NewFake(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	logDir := filepath.Join(base, "storage", "logs")

	app := mustCreate(t, Configure(UseBasePath(base)).WithEnvLookup(noEnv).WithClock(clock).
		WithConfig(func(r *config.Repository) error {
			return r.Set("logging", map[string]any{
				"default": env.String("LOG_CHANNEL", "stack"),
				"channels": map[string]any{
					"daily": map[string]any{"driver": "daily", "path": filepath.Join(logDir, "golara.log"), "formatter": "json"},
				},
			})
		}))

	if app.LogManager() == nil || log.Default() != app.LogManager() {
		t.Fatal("log manager not installed as default")
	}
	if m, err := container.Make[*log.Manager](app.Container()); err != nil || m != app.LogManager() {
		t.Fatalf("*log.Manager not bound: %v", err)
	}

	ctx := ctxdata.Add(context.Background(), "request_id", "r-123")
	app.Logger().InfoContext(ctx, "hello from smoke")
	log.Info(ctx, "via package helper")
	if err := app.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(filepath.Join(logDir, "golara-2026-12-09.log"))
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	for _, want := range []string{"hello from smoke", "via package helper", `"request_id":"r-123"`} {
		if !strings.Contains(out, want) {
			t.Errorf("log output missing %q:\n%s", want, out)
		}
	}
}

// Without a logging section of its own, the application builds one from
// the LOG_* variables: the default is stderr, and LOG_CHANNEL=stack with
// LOG_STACK=daily writes a JSON log file at LOG_LEVEL and above.
func TestLoggingConfigFromEnv(t *testing.T) {
	plain := mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv))
	if got := config.Get[string](plain.Config(), "logging.default"); got != "stderr" {
		t.Fatalf("default channel = %q, want stderr", got)
	}

	base := t.TempDir()
	writeFile(t, filepath.Join(base, ".env"), "LOG_CHANNEL=stack\nLOG_STACK=daily\nLOG_FORMAT=json\nLOG_LEVEL=warning\n")
	clock := chrono.NewFake(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	app := mustCreate(t, Configure(UseBasePath(base)).WithEnvLookup(noEnv).WithClock(clock))
	app.Logger().Info("quiet")
	app.Logger().Warn("loud")
	if err := app.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(base, "storage", "logs", "golara-2026-12-09.log"))
	if err != nil {
		t.Fatal(err)
	}
	out := string(data)
	if !strings.Contains(out, `"msg":"loud"`) || strings.Contains(out, "quiet") {
		t.Errorf("log file:\n%s", out)
	}
}

package log

import (
	"context"
	"log/slog"
	"sync/atomic"
)

var defaultManager atomic.Pointer[Manager]

// SetDefault sets the manager the package functions log through. The
// application sets it at boot. Pass nil to fall back to slog.Default.
// It returns the previous default, so a test can put it back.
func SetDefault(m *Manager) *Manager { return defaultManager.Swap(m) }

// Default returns the manager set with SetDefault, or nil.
func Default() *Manager { return defaultManager.Load() }

// Logger returns the default channel of the default manager, or
// slog.Default() when no manager is set.
func Logger() *slog.Logger {
	if m := defaultManager.Load(); m != nil {
		return m.Logger()
	}
	return slog.Default()
}

// Channel returns a channel of the default manager. With no manager set, it
// returns slog.Default().
func Channel(name string) (*slog.Logger, error) {
	if m := defaultManager.Load(); m != nil {
		return m.Channel(name)
	}
	return slog.Default(), nil
}

// Stack returns an on-demand stack of channels of the default manager. With
// no manager set, it returns slog.Default().
func Stack(names ...string) (*slog.Logger, error) {
	if m := defaultManager.Load(); m != nil {
		return m.Stack(names...)
	}
	return slog.Default(), nil
}

// Log logs at level through the default logger.
func Log(ctx context.Context, level slog.Level, msg string, args ...any) {
	Logger().Log(ctx, level, msg, args...)
}

// Debug logs at LevelDebug.
func Debug(ctx context.Context, msg string, args ...any) { Log(ctx, LevelDebug, msg, args...) }

// Info logs at LevelInfo.
func Info(ctx context.Context, msg string, args ...any) { Log(ctx, LevelInfo, msg, args...) }

// Notice logs at LevelNotice.
func Notice(ctx context.Context, msg string, args ...any) { Log(ctx, LevelNotice, msg, args...) }

// Warning logs at LevelWarning.
func Warning(ctx context.Context, msg string, args ...any) { Log(ctx, LevelWarning, msg, args...) }

// Warn is an alias of Warning, matching slog's name.
func Warn(ctx context.Context, msg string, args ...any) { Log(ctx, LevelWarning, msg, args...) }

// Error logs at LevelError.
func Error(ctx context.Context, msg string, args ...any) { Log(ctx, LevelError, msg, args...) }

// Critical logs at LevelCritical.
func Critical(ctx context.Context, msg string, args ...any) {
	Log(ctx, LevelCritical, msg, args...)
}

// Alert logs at LevelAlert.
func Alert(ctx context.Context, msg string, args ...any) { Log(ctx, LevelAlert, msg, args...) }

// Emergency logs at LevelEmergency.
func Emergency(ctx context.Context, msg string, args ...any) {
	Log(ctx, LevelEmergency, msg, args...)
}

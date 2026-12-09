package log

import (
	"fmt"
	"log/slog"
	"strings"
)

// Levels added to slog's Debug (-4), Info (0), Warn (4) and Error (8), so
// that every level the source framework uses is available.
const (
	LevelDebug     = slog.LevelDebug
	LevelInfo      = slog.LevelInfo
	LevelNotice    = slog.Level(2)
	LevelWarning   = slog.LevelWarn
	LevelError     = slog.LevelError
	LevelCritical  = slog.Level(12)
	LevelAlert     = slog.Level(16)
	LevelEmergency = slog.Level(20)
)

var levelNames = []struct {
	level slog.Level
	name  string
}{
	{LevelEmergency, "EMERGENCY"},
	{LevelAlert, "ALERT"},
	{LevelCritical, "CRITICAL"},
	{LevelError, "ERROR"},
	{LevelWarning, "WARNING"},
	{LevelNotice, "NOTICE"},
	{LevelInfo, "INFO"},
	{LevelDebug, "DEBUG"},
}

// LevelName returns the source framework's name for l. A level between two
// named levels is shown as an offset from the lower one, as slog does, for
// example "NOTICE+1".
func LevelName(l slog.Level) string {
	for _, ln := range levelNames {
		if l >= ln.level {
			if l == ln.level {
				return ln.name
			}
			return fmt.Sprintf("%s+%d", ln.name, l-ln.level)
		}
	}
	return fmt.Sprintf("DEBUG%d", l-LevelDebug)
}

// ParseLevel parses a level name: debug, info, notice, warning (or warn),
// error, critical, alert or emergency. Case is ignored.
func ParseLevel(s string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return LevelDebug, nil
	case "info":
		return LevelInfo, nil
	case "notice":
		return LevelNotice, nil
	case "warning", "warn":
		return LevelWarning, nil
	case "error":
		return LevelError, nil
	case "critical":
		return LevelCritical, nil
	case "alert":
		return LevelAlert, nil
	case "emergency":
		return LevelEmergency, nil
	}
	return 0, fmt.Errorf("log: invalid level %q", s)
}

// replaceLevel is a slog ReplaceAttr function that writes level names the
// source framework's way.
func replaceLevel(groups []string, a slog.Attr) slog.Attr {
	if len(groups) == 0 && a.Key == slog.LevelKey {
		if l, ok := a.Value.Any().(slog.Level); ok {
			a.Value = slog.StringValue(LevelName(l))
		}
	}
	return a
}

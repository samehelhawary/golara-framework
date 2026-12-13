package foundation

import "github.com/samehelhawary/golara-framework/config/env"

// defaultLoggingConfig is the source framework's config/logging.php, read
// from the LOG_* variables. One difference: the default channel is
// "stderr", as before this section existed, not "stack" with a log file,
// so an application that sets nothing logs text to standard error, where a
// supervisor or a container runtime collects it. LOG_CHANNEL=stack (with
// LOG_STACK=single or daily) writes storage/logs/golara.log instead.
func defaultLoggingConfig(e *env.Env, a *App) map[string]any {
	level := e.String("LOG_LEVEL", "debug")
	format := e.String("LOG_FORMAT", "text")
	file := a.StoragePath("logs", "golara.log")
	stack := make([]any, 0, 2)
	for _, c := range e.List("LOG_STACK", []string{"single"}) {
		stack = append(stack, c)
	}
	return map[string]any{
		"default": e.String("LOG_CHANNEL", "stderr"),
		"channels": map[string]any{
			"stack": map[string]any{"driver": "stack", "channels": stack, "ignore_exceptions": false},
			"single": map[string]any{
				"driver": "single", "path": file, "level": level, "format": format,
			},
			"daily": map[string]any{
				"driver": "daily", "path": file, "level": level, "format": format,
				"days": e.Int("LOG_DAILY_DAYS", 14),
			},
			"stderr": map[string]any{"driver": "stderr", "level": level, "format": format},
			"stdout": map[string]any{"driver": "stdout", "level": level, "format": format},
			"slack": map[string]any{
				"driver": "slack", "url": e.String("LOG_SLACK_WEBHOOK_URL", ""),
				"username": e.String("LOG_SLACK_USERNAME", "Golara Log"),
				"emoji":    e.String("LOG_SLACK_EMOJI", ":boom:"),
				"level":    e.String("LOG_LEVEL", "critical"),
			},
			"papertrail": map[string]any{
				"driver": "papertrail", "level": level,
				"host": e.String("PAPERTRAIL_URL", ""), "port": e.Int("PAPERTRAIL_PORT", 0),
			},
			"syslog":   map[string]any{"driver": "syslog", "level": level},
			"errorlog": map[string]any{"driver": "errorlog", "level": level, "format": format},
			"null":     map[string]any{"driver": "null"},
		},
	}
}

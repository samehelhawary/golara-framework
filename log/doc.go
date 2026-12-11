// Package log provides the log manager: named channels of *slog.Logger,
// configured like the source framework's config/logging.php.
//
// A Manager reads the "logging" config section:
//
//	logging:
//	  default: stack
//	  channels:
//	    stack:  {driver: stack, channels: [daily, stderr], ignore_exceptions: false}
//	    daily:  {driver: daily, path: storage/logs/app.log, level: debug, days: 14}
//	    stderr: {driver: stderr, level: warning, format: json}
//
// The drivers are single, daily, monthly, stderr, stdout, errorlog, syslog
// (Unix only), slack, papertrail, null and stack, plus custom drivers
// registered with Extend.
//
// The slack driver posts each record to an incoming webhook (url) with the
// payload of the source framework's Slack handler: an attachment with the
// level color and the context as fields, or plain text with attachment:
// false. It sends through the http/client package (WithHTTPClient, or the
// default factory, so client.Fake captures it).
//
// The papertrail driver sends RFC 5424 syslog lines to host:port over UDP
// (the default), or over tcp or tls (transport), one newline-framed line per
// message, as the source framework's SyslogUdpHandler channel does.
//
// Every channel writes through a handler that adds context attributes to
// each record. These are the values added with ctxdata.Add and the manager's
// shared context (ShareContext). The equivalent of the source framework's
// per-logger withContext is (*slog.Logger).With.
//
// Golara adds the syslog levels the source framework uses to slog's four
// levels: LevelNotice, LevelCritical, LevelAlert and LevelEmergency. Output
// uses the source framework's level names (WARNING, not WARN).
//
// The package functions (Info, Error, ...) log through the default manager
// set with SetDefault, or through slog.Default when none is set:
//
//	log.Info(ctx, "order placed", "order_id", id)
//
// A channel can write asynchronously (async: true). Records are then
// buffered in memory and written by a background goroutine. Set overflow to
// "block" (the default) or "drop" to choose what happens when the buffer is
// full. Close flushes and stops the writers.
package log

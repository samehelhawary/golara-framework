//go:build !windows && !plan9

package log

import (
	"log/slog"
	"log/syslog"
)

func (m *Manager) syslog(cfg map[string]any) (slog.Handler, error) {
	w, err := syslog.New(syslog.LOG_USER|syslog.LOG_DEBUG, str(cfg, keyName, "golara"))
	if err != nil {
		return nil, err
	}
	lw := &lockedWriter{w: w, own: true}
	m.OnClose(lw)
	return m.format(cfg, m.async(cfg, lw))
}

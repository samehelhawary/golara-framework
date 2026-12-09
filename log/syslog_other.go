//go:build windows || plan9

package log

import (
	"fmt"
	"log/slog"
)

func (m *Manager) syslog(map[string]any) (slog.Handler, error) {
	return nil, fmt.Errorf("%w: [syslog] is not available on this platform", ErrDriverNotSupported)
}

package log

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// syslogMaxDatagram is Monolog's UdpSocket::DATAGRAM_MAX_LENGTH.
const syslogMaxDatagram = 65023

// syslogSafeDatagram is the size a datagram is cut to when the system
// refuses syslogMaxDatagram bytes (macOS's default limit is 9216).
const syslogSafeDatagram = 8192

// syslogFacilities maps facility names to their codes, as Monolog's
// AbstractSyslogHandler.
var syslogFacilities = map[string]int{
	"auth": 4 << 3, "authpriv": 10 << 3, "cron": 9 << 3, "daemon": 3 << 3, "kern": 0,
	"lpr": 6 << 3, "mail": 2 << 3, "news": 7 << 3, "syslog": 5 << 3, "user": 1 << 3, "uucp": 8 << 3,
	"local0": 16 << 3, "local1": 17 << 3, "local2": 18 << 3, "local3": 19 << 3,
	"local4": 20 << 3, "local5": 21 << 3, "local6": 22 << 3, "local7": 23 << 3,
}

// syslogSeverity is the RFC 5424 severity of a level.
func syslogSeverity(l slog.Level) int {
	switch {
	case l >= LevelEmergency:
		return 0
	case l >= LevelAlert:
		return 1
	case l >= LevelCritical:
		return 2
	case l >= LevelError:
		return 3
	case l >= LevelWarning:
		return 4
	case l >= LevelNotice:
		return 5
	case l >= LevelInfo:
		return 6
	default:
		return 7
	}
}

// syslogSender writes RFC 5424 messages to a remote syslog server, such as
// Papertrail: Monolog's SyslogUdpHandler, and for the tcp and tls
// transports the same lines framed by newlines.
type syslogSender struct {
	network  string // udp, tcp or tls
	addr     string
	facility int
	ident    string
	hostname string
	pid      int
	timeout  time.Duration
	tls      *tls.Config // nil: verify against the system roots

	mu   sync.Mutex
	conn net.Conn
}

// papertrail builds the "papertrail" driver. The source framework's
// skeleton configures Papertrail as a monolog channel with
// SyslogUdpHandler (host, port); Golara offers it as a driver. Options:
// host and port (required), transport (udp, the default, tcp or tls),
// facility (user), ident (the channel name option, else "golara"), level
// (debug).
func (m *Manager) papertrail(cfg map[string]any) (slog.Handler, error) {
	host := str(cfg, "host", "")
	port := num(cfg, "port", 0)
	if host == "" || port <= 0 {
		return nil, errors.New("log: the papertrail driver needs a host and a port")
	}
	level, err := ParseLevel(str(cfg, keyLevel, "debug"))
	if err != nil {
		return nil, err
	}
	network := strings.ToLower(str(cfg, "transport", "udp"))
	if network != "udp" && network != "tcp" && network != "tls" {
		return nil, fmt.Errorf("log: papertrail transport [%s] is not udp, tcp or tls", network)
	}
	facility, ok := syslogFacilities[strings.ToLower(str(cfg, "facility", "user"))]
	if !ok {
		return nil, fmt.Errorf("log: unknown syslog facility [%s]", str(cfg, "facility", ""))
	}
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "-"
	}
	s := &syslogSender{
		network:  network,
		addr:     net.JoinHostPort(host, strconv.Itoa(port)),
		facility: facility,
		ident:    str(cfg, "ident", str(cfg, keyName, "golara")),
		hostname: hostname,
		pid:      os.Getpid(),
		timeout:  10 * time.Second,
	}
	m.OnClose(s)
	return &remoteHandler{level: level, channel: m.channelName(cfg), send: s.send}, nil
}

// header is SyslogUdpHandler::makeCommonSyslogHeader for RFC 5424.
func (s *syslogSender) header(l slog.Level, t time.Time) string {
	return "<" + strconv.Itoa(s.facility+syslogSeverity(l)) + ">1 " +
		t.Format("2006-01-02T15:04:05-07:00") + " " + s.hostname + " " + s.ident + " " +
		strconv.Itoa(s.pid) + " - - "
}

func (s *syslogSender) send(ctx context.Context, r remoteRecord) error {
	header := s.header(r.level, r.time)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, line := range strings.Split(r.line(), "\n") {
		if line == "" {
			continue
		}
		msg := header + line
		if s.network == "udp" {
			if len(msg) > syslogMaxDatagram {
				msg = msg[:syslogMaxDatagram]
			}
		} else {
			msg += "\n"
		}
		err := s.write(ctx, msg)
		if err != nil && s.network == "udp" && len(msg) > syslogSafeDatagram && errors.Is(err, syscall.EMSGSIZE) {
			// The system caps datagrams below the source's limit (macOS
			// allows about 9 KB): send the message cut to a size every
			// system accepts rather than lose it.
			err = s.write(ctx, msg[:syslogSafeDatagram])
		}
		if err != nil {
			return fmt.Errorf("log: papertrail: %w", err)
		}
	}
	return nil
}

// write sends msg, dialing on first use and once more after a failed write
// on a stream connection.
func (s *syslogSender) write(ctx context.Context, msg string) error {
	for attempt := 0; ; attempt++ {
		if s.conn == nil {
			conn, err := s.dial(ctx)
			if err != nil {
				return err
			}
			s.conn = conn
		}
		if s.network != "udp" {
			_ = s.conn.SetWriteDeadline(time.Now().Add(s.timeout))
		}
		_, err := s.conn.Write([]byte(msg))
		if err == nil {
			return nil
		}
		_ = s.conn.Close()
		s.conn = nil
		if attempt > 0 || s.network == "udp" {
			return err
		}
	}
}

func (s *syslogSender) dial(ctx context.Context) (net.Conn, error) {
	d := &net.Dialer{Timeout: s.timeout}
	switch s.network {
	case "tls":
		host, _, _ := net.SplitHostPort(s.addr)
		cfg := s.tls
		if cfg == nil {
			cfg = &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
		}
		td := &tls.Dialer{NetDialer: d, Config: cfg}
		return td.DialContext(ctx, "tcp", s.addr)
	default:
		return d.DialContext(ctx, s.network, s.addr)
	}
}

// Close closes the connection.
func (s *syslogSender) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil {
		return nil
	}
	err := s.conn.Close()
	s.conn = nil
	return err
}

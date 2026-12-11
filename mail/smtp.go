package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	gomail "github.com/wneessen/go-mail"
)

// SMTPConfig configures an SMTP transport (the source framework's smtp
// mailer configuration).
type SMTPConfig struct {
	// Scheme is "smtp" (STARTTLS when the server offers it) or "smtps"
	// (implicit TLS); "" means smtps on port 465, else smtp.
	Scheme string
	Host   string
	// Port defaults to 465 for smtps, else 25 (587 when Scheme is "").
	Port     int
	Username string
	Password string
	// Timeout bounds the connection and each command.
	Timeout time.Duration
	// LocalDomain is the HELO/EHLO name.
	LocalDomain string
	// RequireTLS refuses servers without STARTTLS (the source
	// framework's require_tls).
	RequireTLS bool
	// AutoTLS, when false, never upgrades with STARTTLS (auto_tls).
	AutoTLS *bool
	// VerifyPeer, when false, accepts any server certificate
	// (verify_peer).
	VerifyPeer *bool
	// Dial replaces the network dialer.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
}

// ParseSMTPURL fills an SMTPConfig from a DSN such as
// "smtp://user:pass@host:587?local_domain=example.com" (the mailer's
// url key, the source framework's mailer DSN).
func ParseSMTPURL(raw string) (SMTPConfig, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return SMTPConfig{}, fmt.Errorf("mail: smtp url: %w", err)
	}
	c := SMTPConfig{Scheme: u.Scheme, Host: u.Hostname()}
	if p := u.Port(); p != "" {
		if c.Port, err = strconv.Atoi(p); err != nil {
			return SMTPConfig{}, fmt.Errorf("mail: smtp url port: %w", err)
		}
	}
	if u.User != nil {
		c.Username = u.User.Username()
		c.Password, _ = u.User.Password()
	}
	q := u.Query()
	c.LocalDomain = q.Get("local_domain")
	if v := q.Get("timeout"); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return SMTPConfig{}, fmt.Errorf("mail: smtp url timeout: %w", err)
		}
		c.Timeout = time.Duration(f * float64(time.Second))
	}
	c.RequireTLS = q.Get("require_tls") == "true" || q.Get("require_tls") == "1"
	if v := q.Get("auto_tls"); v != "" {
		b := v == "true" || v == "1"
		c.AutoTLS = &b
	}
	if v := q.Get("verify_peer"); v != "" {
		b := v == "true" || v == "1"
		c.VerifyPeer = &b
	}
	return c, nil
}

// SMTPTransport sends over SMTP with go-mail, one connection per message.
type SMTPTransport struct {
	cfg    SMTPConfig
	client *gomail.Client
}

// NewSMTPTransport returns an SMTP transport.
func NewSMTPTransport(cfg SMTPConfig) (*SMTPTransport, error) {
	switch cfg.Scheme {
	case "":
		cfg.Scheme = "smtp"
		if cfg.Port == 465 {
			cfg.Scheme = "smtps"
		}
	case "smtp", "smtps":
	default:
		return nil, fmt.Errorf("mail: smtp scheme %q is not supported (smtp or smtps)", cfg.Scheme)
	}
	if cfg.Host == "" {
		cfg.Host = "localhost"
	}
	if cfg.Port == 0 {
		cfg.Port = 25
		if cfg.Scheme == "smtps" {
			cfg.Port = 465
		}
	}
	opts := []gomail.Option{gomail.WithPort(cfg.Port)}
	if cfg.Timeout > 0 {
		opts = append(opts, gomail.WithTimeout(cfg.Timeout))
	}
	tlsCfg := &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}
	if cfg.VerifyPeer != nil && !*cfg.VerifyPeer {
		tlsCfg.InsecureSkipVerify = true //nolint:gosec // opted out with verify_peer
	}
	opts = append(opts, gomail.WithTLSConfig(tlsCfg))
	switch {
	case cfg.Scheme == "smtps":
		opts = append(opts, gomail.WithSSL())
	case cfg.RequireTLS:
		opts = append(opts, gomail.WithTLSPolicy(gomail.TLSMandatory))
	case cfg.AutoTLS != nil && !*cfg.AutoTLS:
		opts = append(opts, gomail.WithTLSPolicy(gomail.NoTLS))
	default:
		opts = append(opts, gomail.WithTLSPolicy(gomail.TLSOpportunistic))
	}
	if cfg.Username != "" {
		// Symfony's EsmtpTransport tries CRAM-MD5, LOGIN, PLAIN and
		// XOAUTH2, whichever the server offers, with or without TLS.
		opts = append(opts, gomail.WithOpportunisticSMTPAuth(gomail.SMTPAuthCramMD5, gomail.SMTPAuthLoginNoEnc,
			gomail.SMTPAuthPlainNoEnc, gomail.SMTPAuthXOAUTH2),
			gomail.WithUsername(cfg.Username), gomail.WithPassword(cfg.Password))
	}
	if cfg.LocalDomain != "" {
		opts = append(opts, gomail.WithHELO(cfg.LocalDomain))
	}
	if cfg.Dial != nil {
		opts = append(opts, gomail.WithDialContextFunc(cfg.Dial))
	}
	c, err := gomail.NewClient(cfg.Host, opts...)
	if err != nil {
		return nil, fmt.Errorf("mail: smtp: %w", err)
	}
	return &SMTPTransport{cfg: cfg, client: c}, nil
}

// Send delivers msg.
func (t *SMTPTransport) Send(ctx context.Context, msg *Message) (*SentMessage, error) {
	s, err := NewSentMessage(msg)
	if err != nil {
		return nil, err
	}
	m, err := msg.Msg()
	if err != nil {
		return nil, err
	}
	if err := t.client.DialAndSendWithContext(ctx, m); err != nil {
		return nil, &TransportError{Transport: t.String(), Err: err}
	}
	return s, nil
}

func (t *SMTPTransport) String() string {
	return t.cfg.Scheme + "://" + net.JoinHostPort(t.cfg.Host, strconv.Itoa(t.cfg.Port))
}

// TransportError is a delivery failure of a transport (Symfony's
// TransportException).
type TransportError struct {
	Transport string
	Err       error
}

func (e *TransportError) Error() string {
	return "mail: " + e.Transport + ": " + strings.TrimPrefix(e.Err.Error(), "mail: ")
}

func (e *TransportError) Unwrap() error { return e.Err }

// IsTransportError reports whether err is a delivery failure.
func IsTransportError(err error) bool {
	var te *TransportError
	return errors.As(err, &te)
}

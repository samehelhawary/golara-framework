package mail

import (
	"bufio"
	"context"
	"io"
	"net"
	"strings"
	"sync"
	"testing"

	_ "github.com/samehelhawary/golara-framework/mail/internal/testviews"
	"github.com/samehelhawary/golara-framework/translation"
)

// smtpSession is what a fake SMTP server received.
type smtpSession struct {
	From string
	Rcpt []string
	Data string
	Helo string
}

// serveSMTP speaks just enough SMTP on rw to accept one or more
// messages, appending each to out.
func serveSMTP(rw io.ReadWriter, mu *sync.Mutex, out *[]smtpSession) {
	r := bufio.NewReader(rw)
	write := func(s string) { _, _ = io.WriteString(rw, s+"\r\n") }
	write("220 fake ESMTP")
	var cur smtpSession
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		cmd := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
			cur.Helo = strings.TrimSpace(line[4:])
			write("250-fake")
			write("250-AUTH PLAIN LOGIN")
			write("250 8BITMIME")
		case strings.HasPrefix(cmd, "AUTH"):
			write("235 ok")
		case strings.HasPrefix(cmd, "MAIL FROM:"):
			cur.From = strings.Trim(strings.Fields(line[10:])[0], "<>")
			write("250 ok")
		case strings.HasPrefix(cmd, "RCPT TO:"):
			cur.Rcpt = append(cur.Rcpt, strings.Trim(strings.Fields(line[8:])[0], "<>"))
			write("250 ok")
		case cmd == "DATA":
			write("354 go")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" || l == ".\n" {
					break
				}
				b.WriteString(l)
			}
			cur.Data = b.String()
			mu.Lock()
			*out = append(*out, cur)
			mu.Unlock()
			cur = smtpSession{Helo: cur.Helo}
			write("250 queued")
		case cmd == "QUIT":
			write("221 bye")
			return
		default:
			write("250 ok")
		}
	}
}

// fakeSMTPServer listens on localhost and records sessions.
type fakeSMTPServer struct {
	ln       net.Listener
	mu       sync.Mutex
	sessions []smtpSession
}

func newFakeSMTPServer(t *testing.T) *fakeSMTPServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeSMTPServer{ln: ln}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				serveSMTP(c, &s.mu, &s.sessions)
			}()
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return s
}

func (s *fakeSMTPServer) port() int { return s.ln.Addr().(*net.TCPAddr).Port }

func (s *fakeSMTPServer) received() []smtpSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]smtpSession(nil), s.sessions...)
}

// memDisk is an in-memory StorageDisk.
type memDisk map[string]string

func (d memDisk) Get(_ context.Context, path string) ([]byte, error) {
	v, ok := d[path]
	if !ok {
		return nil, io.ErrUnexpectedEOF
	}
	return []byte(v), nil
}

func (memDisk) MimeType(context.Context, string) (string, error) { return "text/csv", nil }

// arrayMailer returns a mailer with an array transport.
func arrayMailer(opts ...MailerOption) (*Mailer, *ArrayTransport) {
	t := NewArrayTransport()
	m := NewMailer("array", t, opts...)
	m.AlwaysFrom("hello@example.com", "Example")
	return m, t
}

func localeOf(ctx context.Context) string {
	l, _ := translation.LocaleFrom(ctx)
	return l
}

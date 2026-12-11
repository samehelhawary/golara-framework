package mail

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/smtp"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// DefaultSendmailPath is the sendmail command used when none is
// configured (the source framework's default).
const DefaultSendmailPath = "/usr/sbin/sendmail -bs -i"

// SendmailTransport sends through a local sendmail binary (Symfony's
// SendmailTransport): with -bs it speaks SMTP over the process's stdin
// and stdout, with -t it writes the message to stdin with the envelope
// as arguments. The command is split on spaces, not run by a shell.
type SendmailTransport struct {
	command []string
}

// NewSendmailTransport returns a sendmail transport running command
// (DefaultSendmailPath when ""), which must use -bs or -t.
func NewSendmailTransport(command string) (*SendmailTransport, error) {
	if command == "" {
		command = DefaultSendmailPath
	}
	args := strings.Fields(command)
	if !slices.Contains(args, "-bs") && !slices.Contains(args, "-t") {
		return nil, fmt.Errorf("mail: sendmail command %q must use -bs or -t", command)
	}
	return &SendmailTransport{command: args}, nil
}

// Send delivers msg.
func (t *SendmailTransport) Send(ctx context.Context, msg *Message) (*SentMessage, error) {
	s, err := NewSentMessage(msg)
	if err != nil {
		return nil, err
	}
	raw, err := msg.Bytes()
	if err != nil {
		return nil, err
	}
	if slices.Contains(t.command, "-bs") {
		err = t.sendSMTP(ctx, s, raw)
	} else {
		err = t.sendPipe(ctx, s, raw)
	}
	if err != nil {
		return nil, &TransportError{Transport: t.String(), Err: err}
	}
	return s, nil
}

// sendPipe runs sendmail -t (or with the recipients as arguments).
func (t *SendmailTransport) sendPipe(ctx context.Context, s *SentMessage, raw []byte) error {
	args := slices.Clone(t.command[1:])
	if len(s.Recipients) > 0 {
		args = slices.DeleteFunc(args, func(a string) bool { return a == "-t" })
	}
	if !slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "-f") }) {
		args = append(args, "-f"+s.Sender.Address)
	}
	data := bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	if !slices.Contains(args, "-i") && !slices.Contains(args, "-oi") {
		data = bytes.ReplaceAll(data, []byte("\n."), []byte("\n.."))
	}
	for _, r := range s.Recipients {
		args = append(args, r.Address)
	}
	cmd := exec.CommandContext(ctx, t.command[0], args...) //nolint:gosec // the configured sendmail path
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// sendSMTP runs sendmail -bs and speaks SMTP with it.
func (t *SendmailTransport) sendSMTP(ctx context.Context, s *SentMessage, raw []byte) (err error) {
	cmd := exec.CommandContext(ctx, t.command[0], t.command[1:]...) //nolint:gosec // the configured sendmail path
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() {
		_ = stdin.Close()
		if werr := cmd.Wait(); err == nil && werr != nil {
			err = werr
		}
	}()
	c, err := smtp.NewClient(&pipeConn{r: stdout, w: stdin}, "localhost")
	if err != nil {
		return err
	}
	if err := c.Mail(s.Sender.Address); err != nil {
		return err
	}
	for _, r := range s.Recipients {
		if err := c.Rcpt(r.Address); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(raw); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func (t *SendmailTransport) String() string { return "sendmail://" + strings.Join(t.command, " ") }

// pipeConn is a net.Conn over a process's pipes.
type pipeConn struct {
	r io.Reader
	w io.WriteCloser
}

func (p *pipeConn) Read(b []byte) (int, error)     { return p.r.Read(b) }
func (p *pipeConn) Write(b []byte) (int, error)    { return p.w.Write(b) }
func (p *pipeConn) Close() error                   { return p.w.Close() }
func (*pipeConn) LocalAddr() net.Addr              { return pipeAddr{} }
func (*pipeConn) RemoteAddr() net.Addr             { return pipeAddr{} }
func (*pipeConn) SetDeadline(time.Time) error      { return nil }
func (*pipeConn) SetReadDeadline(time.Time) error  { return nil }
func (*pipeConn) SetWriteDeadline(time.Time) error { return nil }

type pipeAddr struct{}

func (pipeAddr) Network() string { return "pipe" }
func (pipeAddr) String() string  { return "sendmail" }

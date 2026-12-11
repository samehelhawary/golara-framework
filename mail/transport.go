package mail

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"mime/quotedprintable"
	"strings"
	"sync"
	"time"
)

// Transport delivers messages (the source framework's use of Symfony
// Mailer transports). Transports are safe for concurrent use.
type Transport interface {
	// Send delivers msg to its envelope recipients.
	Send(ctx context.Context, msg *Message) (*SentMessage, error)
	// String names the transport, such as "smtp://host:587".
	String() string
}

// SentMessage is a delivered message (the source framework's
// Illuminate\Mail\SentMessage).
type SentMessage struct {
	// Message is the message as sent.
	Message *Message
	// MessageID is the Message-ID, or the provider's ID for API
	// transports.
	MessageID string
	// Sender and Recipients are the envelope.
	Sender     Address
	Recipients []Address
	// Debug is the transport's debug output (an SMTP transcript, …).
	Debug string
	// Transport names the transport that sent it (with failover).
	Transport string
}

// NewSentMessage returns the SentMessage of msg with its envelope, for
// transports; it sets the message's Message-ID and Date when unset.
func NewSentMessage(msg *Message) (*SentMessage, error) {
	msg.prepare()
	sender, rcpts, err := msg.Envelope()
	if err != nil {
		return nil, err
	}
	return &SentMessage{Message: msg, MessageID: msg.MessageID, Sender: sender, Recipients: rcpts}, nil
}

// TransportFunc adapts a function to a Transport, for tests and custom
// transports.
type TransportFunc struct {
	Name string
	Fn   func(ctx context.Context, msg *Message) (*SentMessage, error)
}

// Send calls Fn.
func (t TransportFunc) Send(ctx context.Context, msg *Message) (*SentMessage, error) {
	return t.Fn(ctx, msg)
}

func (t TransportFunc) String() string { return t.Name }

// ArrayTransport keeps the messages it sends in memory (the source
// framework's ArrayTransport).
type ArrayTransport struct {
	mu   sync.Mutex
	sent []*SentMessage
}

// NewArrayTransport returns an empty ArrayTransport.
func NewArrayTransport() *ArrayTransport { return &ArrayTransport{} }

// Send records msg.
func (t *ArrayTransport) Send(_ context.Context, msg *Message) (*SentMessage, error) {
	s, err := NewSentMessage(msg)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	t.sent = append(t.sent, s)
	t.mu.Unlock()
	return s, nil
}

// Messages returns the messages sent.
func (t *ArrayTransport) Messages() []*SentMessage {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]*SentMessage(nil), t.sent...)
}

// Flush forgets the messages sent.
func (t *ArrayTransport) Flush() {
	t.mu.Lock()
	t.sent = nil
	t.mu.Unlock()
}

func (*ArrayTransport) String() string { return "array" }

// LogTransport writes each message, as MIME with its quoted-printable
// parts decoded, to a logger at debug level (the source framework's
// LogTransport).
type LogTransport struct {
	Logger *slog.Logger
}

// NewLogTransport returns a LogTransport writing to logger
// (slog.Default when nil).
func NewLogTransport(logger *slog.Logger) *LogTransport { return &LogTransport{Logger: logger} }

// Send logs msg.
func (t *LogTransport) Send(ctx context.Context, msg *Message) (*SentMessage, error) {
	s, err := NewSentMessage(msg)
	if err != nil {
		return nil, err
	}
	raw, err := msg.Bytes()
	if err != nil {
		return nil, err
	}
	l := t.Logger
	if l == nil {
		l = slog.Default()
	}
	l.DebugContext(ctx, decodeQuotedPrintable(string(raw)))
	return s, nil
}

func (*LogTransport) String() string { return "log" }

// decodeQuotedPrintable decodes the quoted-printable bodies of a MIME
// message for reading, as LogTransport::decodeQuotedPrintableContent.
func decodeQuotedPrintable(raw string) string {
	if !strings.Contains(raw, "Content-Transfer-Encoding: quoted-printable") {
		return raw
	}
	parts := strings.Split(raw, "Content-Transfer-Encoding: quoted-printable")
	for i := 1; i < len(parts); i++ {
		head, body, ok := strings.Cut(parts[i], "\r\n\r\n")
		if !ok {
			continue
		}
		end := len(body)
		if j := strings.Index(body, "\r\n--"); j >= 0 {
			end = j
		}
		dec, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(body[:end])))
		if err != nil {
			continue
		}
		parts[i] = head + "\r\n\r\n" + string(dec) + body[end:]
	}
	return strings.Join(parts, "Content-Transfer-Encoding: quoted-printable")
}

// ErrAllTransportsFailed is returned (wrapped with each transport's
// error) when every transport of a failover or round-robin transport
// failed.
var ErrAllTransportsFailed = errors.New("mail: all transports failed")

// RoundRobinTransport sends each message with the next transport in
// turn, starting at a random one; a transport that fails is skipped for
// RetryAfter and the next one is tried (Symfony's RoundRobinTransport).
type RoundRobinTransport struct {
	transports []Transport
	retryAfter time.Duration
	now        func() time.Time
	failover   bool

	mu     sync.Mutex
	dead   map[int]time.Time
	cursor int
	inited bool
}

// DefaultRetryAfter is how long a failed transport is skipped.
const DefaultRetryAfter = 60 * time.Second

// NewRoundRobinTransport returns a round-robin transport over
// transports; retryAfter ≤ 0 means DefaultRetryAfter.
func NewRoundRobinTransport(transports []Transport, retryAfter time.Duration) *RoundRobinTransport {
	if retryAfter <= 0 {
		retryAfter = DefaultRetryAfter
	}
	return &RoundRobinTransport{transports: transports, retryAfter: retryAfter, now: time.Now, dead: map[int]time.Time{}}
}

// NewFailoverTransport returns a transport that sends with the first
// transport and moves to the next only when it fails (Symfony's
// FailoverTransport).
func NewFailoverTransport(transports []Transport, retryAfter time.Duration) *RoundRobinTransport {
	t := NewRoundRobinTransport(transports, retryAfter)
	t.failover = true
	return t
}

// Send sends msg with the next live transport.
func (t *RoundRobinTransport) Send(ctx context.Context, msg *Message) (*SentMessage, error) {
	var errs []error
	for {
		i, tr, ok := t.next()
		if !ok {
			break
		}
		s, err := tr.Send(ctx, msg)
		if err == nil {
			if s.Transport == "" {
				s.Transport = tr.String()
			}
			return s, nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", tr, err))
		t.kill(i)
		if ctx.Err() != nil {
			break
		}
	}
	return nil, fmt.Errorf("%w: %w", ErrAllTransportsFailed, errors.Join(errs...))
}

// next returns the transport to use, or false when all are dead.
func (t *RoundRobinTransport) next() (int, Transport, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := len(t.transports)
	if n == 0 {
		return 0, nil, false
	}
	if !t.inited {
		t.inited = true
		if !t.failover {
			t.cursor = rand.IntN(n) //nolint:gosec // load spreading, not security
		}
	}
	now := t.now()
	for range n {
		i := t.cursor
		if !t.failover {
			t.cursor = (t.cursor + 1) % n
		}
		if until, dead := t.dead[i]; !dead || !now.Before(until) {
			delete(t.dead, i)
			return i, t.transports[i], true
		}
		if t.failover {
			t.cursor = (t.cursor + 1) % n
		}
	}
	return 0, nil, false
}

func (t *RoundRobinTransport) kill(i int) {
	t.mu.Lock()
	t.dead[i] = t.now().Add(t.retryAfter)
	if t.failover && t.cursor == i {
		t.cursor = (t.cursor + 1) % len(t.transports)
	}
	t.mu.Unlock()
}

func (t *RoundRobinTransport) String() string {
	name := "roundrobin"
	if t.failover {
		name = "failover"
	}
	parts := make([]string, len(t.transports))
	for i, tr := range t.transports {
		parts[i] = tr.String()
	}
	return name + "(" + strings.Join(parts, " ") + ")"
}

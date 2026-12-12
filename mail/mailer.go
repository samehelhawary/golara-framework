package mail

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/translation"
)

// MessageSending is dispatched before a message is sent; a listener
// registered with events.Respond that returns false cancels the send
// (the source framework's MessageSending event).
type MessageSending struct {
	Message *Message
	// Mail is the prepared mailable (nil for Raw, HTML and Plain).
	Mail *Mail
	// Data is the view data, with "mailable" naming the mailable's type
	// (the source framework's __laravel_mailable); notifications add
	// their own keys.
	Data   map[string]any
	Mailer string
}

// MessageSent is dispatched after a message was sent (the source
// framework's MessageSent event).
type MessageSent struct {
	Sent   *SentMessage
	Mail   *Mail
	Data   map[string]any
	Mailer string
}

// Mailer sends mail through one transport (the source framework's
// Illuminate\Mail\Mailer).
type Mailer struct {
	name      string
	transport Transport
	events    *events.Dispatcher
	markdown  *Markdown
	disks     func(name string) (StorageDisk, error)
	bus       *bus.Dispatcher
	manager   *Manager

	mu                  sync.RWMutex
	from, replyTo, to   *Address
	returnPath          string
	queueName, connName string
}

// MailerOption configures a Mailer.
type MailerOption func(*Mailer)

// WithEvents sets the dispatcher of MessageSending and MessageSent
// (events.From(ctx) when unset).
func WithEvents(d *events.Dispatcher) MailerOption { return func(m *Mailer) { m.events = d } }

// WithMarkdown sets the Markdown renderer (a default one when unset).
func WithMarkdown(md *Markdown) MailerOption { return func(m *Mailer) { m.markdown = md } }

// WithStorage sets how storage attachments find their disk ("" is the
// default disk).
func WithStorage(disks func(name string) (StorageDisk, error)) MailerOption {
	return func(m *Mailer) { m.disks = disks }
}

// WithBus sets the bus queued mail is dispatched on (bus.From(ctx) when
// unset).
func WithBus(d *bus.Dispatcher) MailerOption { return func(m *Mailer) { m.bus = d } }

// NewMailer returns a mailer named name sending through t.
func NewMailer(name string, t Transport, opts ...MailerOption) *Mailer {
	m := &Mailer{name: name, transport: t}
	for _, o := range opts {
		o(m)
	}
	if m.markdown == nil {
		m.markdown = NewMarkdown(MarkdownOptions{})
	}
	return m
}

// Name is the mailer's name.
func (m *Mailer) Name() string { return m.name }

// Transport returns the transport.
func (m *Mailer) Transport() Transport { return m.transport }

// SetTransport replaces the transport.
func (m *Mailer) SetTransport(t Transport) { m.transport = t }

// Markdown returns the Markdown renderer.
func (m *Mailer) Markdown() *Markdown { return m.markdown }

// AlwaysFrom sets the sender of every message (the source framework's
// alwaysFrom; set from mail.from).
func (m *Mailer) AlwaysFrom(address string, name ...string) {
	a := Addr(address, name...)
	m.mu.Lock()
	m.from = &a
	m.mu.Unlock()
}

// AlwaysReplyTo sets the reply-to address of every message.
func (m *Mailer) AlwaysReplyTo(address string, name ...string) {
	a := Addr(address, name...)
	m.mu.Lock()
	m.replyTo = &a
	m.mu.Unlock()
}

// AlwaysTo sends every message to address only, dropping its other
// recipients and its Cc and Bcc (for development).
func (m *Mailer) AlwaysTo(address string, name ...string) {
	a := Addr(address, name...)
	m.mu.Lock()
	m.to = &a
	m.mu.Unlock()
}

// AlwaysReturnPath sets the return path of every message.
func (m *Mailer) AlwaysReturnPath(address string) {
	m.mu.Lock()
	m.returnPath = address
	m.mu.Unlock()
}

// SetQueue sets the queue and connection queued mail goes to when the
// mailable names none.
func (m *Mailer) SetQueue(connection, queue string) {
	m.mu.Lock()
	m.connName, m.queueName = connection, queue
	m.mu.Unlock()
}

// To starts a mail to recipients (see Addresses).
func (m *Mailer) To(recipients ...any) *PendingMail {
	return (&PendingMail{mailer: m}).To(recipients...)
}

// Cc starts a mail with carbon-copy recipients.
func (m *Mailer) Cc(recipients ...any) *PendingMail {
	return (&PendingMail{mailer: m}).Cc(recipients...)
}

// Bcc starts a mail with blind carbon-copy recipients.
func (m *Mailer) Bcc(recipients ...any) *PendingMail {
	return (&PendingMail{mailer: m}).Bcc(recipients...)
}

// Send sends mb, or queues it when it implements ShouldQueue (then the
// SentMessage is nil). It returns nil, nil when a MessageSending
// listener cancelled it.
func (m *Mailer) Send(ctx context.Context, mb Mailable) (*SentMessage, error) {
	if _, ok := mb.(ShouldQueue); ok {
		return nil, m.Queue(ctx, mb)
	}
	return m.SendNow(ctx, mb)
}

// SendNow sends mb at once, even when it implements ShouldQueue.
func (m *Mailer) SendNow(ctx context.Context, mb Mailable) (*SentMessage, error) {
	return m.sendPrepared(ctx, Prepare(mb))
}

func (m *Mailer) sendPrepared(ctx context.Context, p *Mail) (*SentMessage, error) {
	if f := m.fake(); f != nil {
		f.record(p, m.name, false, nil)
		return nil, nil
	}
	if p.locale != "" {
		ctx = translation.WithLocale(ctx, p.locale)
	}
	msg := m.newMessage()
	if err := p.fill(ctx, msg, m.markdown, m.disks); err != nil {
		return nil, err
	}
	return m.sendMessage(ctx, msg, p, mailableData(p))
}

// Render renders the HTML of mb (the source framework's render, for
// previews).
func (m *Mailer) Render(ctx context.Context, mb Mailable) (string, error) {
	p := Prepare(mb)
	if p.locale != "" {
		ctx = translation.WithLocale(ctx, p.locale)
	}
	html, _, err := p.render(ctx, m.markdown, nil)
	return html, err
}

// Raw sends a plain-text message; fn sets its recipients and subject.
func (m *Mailer) Raw(ctx context.Context, text string, fn func(*Message)) (*SentMessage, error) {
	msg := m.newMessage()
	msg.Text = text
	return m.sendCallback(ctx, msg, fn)
}

// HTML sends an HTML message; fn sets its recipients and subject.
func (m *Mailer) HTML(ctx context.Context, html string, fn func(*Message)) (*SentMessage, error) {
	msg := m.newMessage()
	msg.HTML = html
	return m.sendCallback(ctx, msg, fn)
}

// Plain sends the plain-text view t; fn sets its recipients and
// subject.
func (m *Mailer) Plain(ctx context.Context, t Template, fn func(*Message)) (*SentMessage, error) {
	text, err := renderTemplate(ctx, t, nil)
	if err != nil {
		return nil, err
	}
	return m.Raw(ctx, text, fn)
}

// SendMessage sends a message built by the caller: the mailer's
// always-from, reply-to and return path fill what it lacks, AlwaysTo
// applies, and MessageSending and MessageSent are dispatched with data.
// Notifications send their rendered mail with it.
func (m *Mailer) SendMessage(ctx context.Context, msg *Message, data map[string]any) (*SentMessage, error) {
	m.mu.RLock()
	if len(msg.From) == 0 && m.from != nil {
		msg.From = []Address{*m.from}
	}
	if len(msg.ReplyTo) == 0 && m.replyTo != nil {
		msg.ReplyTo = []Address{*m.replyTo}
	}
	if msg.ReturnPath == "" {
		msg.ReturnPath = m.returnPath
	}
	m.mu.RUnlock()
	return m.sendMessage(ctx, msg, nil, data)
}

func (m *Mailer) sendCallback(ctx context.Context, msg *Message, fn func(*Message)) (*SentMessage, error) {
	if fn != nil {
		fn(msg)
	}
	return m.sendMessage(ctx, msg, nil, map[string]any{})
}

// newMessage returns a message with the always-from, reply-to and
// return path (createMessage).
func (m *Mailer) newMessage() *Message {
	msg := NewMessage()
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.from != nil {
		msg.From = []Address{*m.from}
	}
	if m.replyTo != nil {
		msg.ReplyTo = []Address{*m.replyTo}
	}
	msg.ReturnPath = m.returnPath
	return msg
}

// ErrNoTransport is returned by a mailer without a transport.
var ErrNoTransport = errors.New("mail: the mailer has no transport")

// sendMessage applies AlwaysTo, dispatches MessageSending, sends and
// dispatches MessageSent.
func (m *Mailer) sendMessage(ctx context.Context, msg *Message, p *Mail, data map[string]any) (*SentMessage, error) {
	m.mu.RLock()
	to := m.to
	m.mu.RUnlock()
	if to != nil {
		msg.To = []Address{*to}
		msg.Cc, msg.Bcc = nil, nil
	}
	d := m.dispatcher(ctx)
	if d != nil {
		ok, found, err := events.Until[bool](ctx, d, MessageSending{Message: msg, Mail: p, Data: data, Mailer: m.name})
		if err != nil {
			return nil, err
		}
		if found && !ok {
			return nil, nil
		}
	}
	if m.transport == nil {
		return nil, ErrNoTransport
	}
	msg.prepare()
	sent, err := m.transport.Send(ctx, msg)
	if err != nil {
		return nil, err
	}
	if d != nil {
		if err := events.DispatchTo(ctx, d, MessageSent{Sent: sent, Mail: p, Data: data, Mailer: m.name}); err != nil {
			return sent, err
		}
	}
	return sent, nil
}

func (m *Mailer) dispatcher(ctx context.Context) *events.Dispatcher {
	if m.events != nil {
		return m.events
	}
	return events.From(ctx)
}

func (m *Mailer) fake() *MailFake {
	if m.manager == nil {
		return nil
	}
	return m.manager.fake.Load()
}

// mailableData is the event data of a prepared mailable.
func mailableData(p *Mail) map[string]any {
	data := map[string]any{}
	for k, v := range p.with {
		data[k] = v
	}
	data["mailable"] = typeName(p.Source())
	return data
}

// Queue queues mb on the bus (the source framework's queue). The
// mailable must be registered with Register, unless the bus runs it at
// once (the sync connection).
func (m *Mailer) Queue(ctx context.Context, mb Mailable, opts ...bus.Option) error {
	return m.queuePrepared(ctx, Prepare(mb), nil, opts)
}

// Later queues mb to be sent after delay.
func (m *Mailer) Later(ctx context.Context, delay time.Duration, mb Mailable, opts ...bus.Option) error {
	return m.Queue(ctx, mb, append(slices.Clone(opts), bus.Delay(delay))...)
}

func (m *Mailer) queuePrepared(ctx context.Context, p *Mail, extra *PendingMail, opts []bus.Option) error {
	if f := m.fake(); f != nil {
		f.record(p, m.name, true, opts)
		return nil
	}
	job, err := newQueuedMailable(p, extra, m.name)
	if err != nil {
		return err
	}
	m.mu.RLock()
	conn, q := m.connName, m.queueName
	m.mu.RUnlock()
	all := make([]bus.Option, 0, len(opts)+3)
	if o := job.Options(); o.Connection == "" && conn != "" {
		all = append(all, bus.OnConnection(conn))
	}
	if o := job.Options(); o.Queue == "" && q != "" {
		all = append(all, bus.OnQueue(q))
	}
	if afterCommit(p.Source()) {
		all = append(all, bus.AfterCommit())
	}
	all = append(all, opts...)
	d := m.bus
	if d == nil {
		d = bus.From(ctx)
	}
	if d == nil {
		return bus.ErrNoDispatcher
	}
	return d.Dispatch(ctx, job, all...)
}

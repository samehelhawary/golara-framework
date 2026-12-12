package mail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/samehelhawary/golara-framework/queue"
)

// QueuedJobName is the queue job name of queued mail (the source
// framework's class name, so payloads read the same).
const QueuedJobName = `Illuminate\Mail\SendQueuedMailable`

func init() { queue.Register[SendQueuedMailable](QueuedJobName) }

// ErrNotQueueable is returned when queuing a mailable whose type was not
// registered with Register (a mailable built with New cannot be
// queued: its views are functions).
var ErrNotQueueable = errors.New("mail: the mailable type is not registered for queueing (see mail.Register)")

type mailableType struct {
	name   string
	decode func(data []byte) (Mailable, error)
	is     func(mb Mailable) bool
}

var mailables = struct {
	sync.RWMutex
	byName map[string]*mailableType
	list   []*mailableType
}{byName: map[string]*mailableType{}}

// Register registers the mailable type T under name so queued mail of
// that type can be decoded by the worker; T is encoded with
// encoding/json, so the fields it renders from must be exported. Call
// it in an init function; registering a name twice panics.
func Register[T Mailable](name string) {
	t := &mailableType{
		name: name,
		decode: func(data []byte) (Mailable, error) {
			var v T
			if err := json.Unmarshal(data, &v); err != nil {
				return nil, err
			}
			return v, nil
		},
		is: func(mb Mailable) bool { _, ok := mb.(T); return ok },
	}
	mailables.Lock()
	defer mailables.Unlock()
	if _, dup := mailables.byName[name]; dup {
		panic("mail: mailable " + name + " registered twice")
	}
	mailables.byName[name] = t
	mailables.list = append(mailables.list, t)
}

func registeredName(mb Mailable) (string, bool) {
	mailables.RLock()
	defer mailables.RUnlock()
	for _, t := range mailables.list {
		if t.is(mb) {
			return t.name, true
		}
	}
	return "", false
}

// SendQueuedMailable is the queue job that sends queued mail (the
// source framework's SendQueuedMailable). Its queue options are the
// mailable's (queue.Configurable).
type SendQueuedMailable struct {
	Mailable Mailable
	// To, Cc and Bcc are recipients added with To(…) before queueing.
	To, Cc, Bcc []Address
	Locale      string
	// Mailer names the mailer that sends it.
	Mailer string
}

type queuedPayload struct {
	Type   string          `json:"mailable"`
	Data   json.RawMessage `json:"data"`
	To     []Address       `json:"to,omitempty"`
	Cc     []Address       `json:"cc,omitempty"`
	Bcc    []Address       `json:"bcc,omitempty"`
	Locale string          `json:"locale,omitempty"`
	Mailer string          `json:"mailer,omitempty"`
}

func newQueuedMailable(p *Mail, extra *PendingMail, mailer string) (SendQueuedMailable, error) {
	src := p.Source()
	if _, ok := registeredName(src); !ok {
		return SendQueuedMailable{}, fmt.Errorf("%w: %s", ErrNotQueueable, typeName(src))
	}
	j := SendQueuedMailable{Mailable: src, Mailer: mailer}
	if p.mailer != "" {
		j.Mailer = p.mailer
	}
	if extra != nil {
		j.To, j.Cc, j.Bcc, j.Locale = extra.to, extra.cc, extra.bcc, extra.locale
	}
	return j, nil
}

// MarshalJSON encodes the job with its mailable's registered name.
func (j SendQueuedMailable) MarshalJSON() ([]byte, error) {
	name, ok := registeredName(j.Mailable)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotQueueable, typeName(j.Mailable))
	}
	data, err := json.Marshal(j.Mailable)
	if err != nil {
		return nil, err
	}
	return json.Marshal(queuedPayload{Type: name, Data: data, To: j.To, Cc: j.Cc, Bcc: j.Bcc, Locale: j.Locale, Mailer: j.Mailer})
}

// UnmarshalJSON decodes the job and its registered mailable.
func (j *SendQueuedMailable) UnmarshalJSON(b []byte) error {
	var p queuedPayload
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	mailables.RLock()
	t := mailables.byName[p.Type]
	mailables.RUnlock()
	if t == nil {
		return fmt.Errorf("%w: %s", ErrNotQueueable, p.Type)
	}
	mb, err := t.decode(p.Data)
	if err != nil {
		return fmt.Errorf("mail: decode %s: %w", p.Type, err)
	}
	*j = SendQueuedMailable{Mailable: mb, To: p.To, Cc: p.Cc, Bcc: p.Bcc, Locale: p.Locale, Mailer: p.Mailer}
	return nil
}

// ErrNoManager is returned when a queued mail runs without a default
// manager (see SetDefault).
var ErrNoManager = errors.New("mail: no mail manager (see mail.SetDefault)")

// Handle sends the mail.
func (j SendQueuedMailable) Handle(ctx context.Context) error {
	m := Default()
	if m == nil {
		return ErrNoManager
	}
	mailer, err := m.Mailer(j.Mailer)
	if err != nil {
		return err
	}
	p := &PendingMail{mailer: mailer, to: j.To, cc: j.Cc, bcc: j.Bcc, locale: j.Locale}
	_, err = p.SendNow(ctx, j.Mailable)
	return err
}

// Options are the mailable's queue options.
func (j SendQueuedMailable) Options() queue.Options {
	if c, ok := j.Mailable.(queue.Configurable); ok {
		return c.Options()
	}
	return queue.Options{}
}

// DisplayName is the mailable's type name.
func (j SendQueuedMailable) DisplayName() string {
	if name, ok := registeredName(j.Mailable); ok {
		return name
	}
	return typeName(j.Mailable)
}

// Failed calls the mailable's Failed method, when it has one.
func (j SendQueuedMailable) Failed(ctx context.Context, err error) {
	if f, ok := j.Mailable.(queue.FailedHandler); ok {
		f.Failed(ctx, err)
	}
}

// afterCommit reports whether mb is queued after the transaction
// commits.
func afterCommit(mb Mailable) bool {
	if c, ok := mb.(queue.Configurable); ok && c.Options().AfterCommit != nil {
		return false // the job's options decide
	}
	_, ok := mb.(queue.ShouldQueueAfterCommit)
	return ok
}

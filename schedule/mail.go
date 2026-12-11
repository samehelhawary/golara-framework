package schedule

import (
	"context"
	"errors"
	"strings"
)

// OutputMailer sends the output of scheduled tasks by email; the
// application adapts its mail manager to it (see WithMailer), so the
// schedule package does not depend on mail.
type OutputMailer interface {
	// SendOutput sends text as a plain-text message to the addresses.
	SendOutput(ctx context.Context, to []string, subject, text string) error
}

// OutputMailerFunc adapts a function to OutputMailer.
type OutputMailerFunc func(ctx context.Context, to []string, subject, text string) error

// SendOutput calls f.
func (f OutputMailerFunc) SendOutput(ctx context.Context, to []string, subject, text string) error {
	return f(ctx, to, subject, text)
}

// WithMailer sets the mailer of EmailOutputTo and EmailOutputOnFailure.
func WithMailer(fn func() OutputMailer) Option { return func(s *Schedule) { s.mailer = fn } }

// ErrNoMailer is returned by an event emailing its output when the
// schedule has no mailer (see WithMailer).
var ErrNoMailer = errors.New("schedule: no mailer for the output (see schedule.WithMailer)")

// EmailOutputTo emails the event's output to the addresses after it
// runs; with onlyIfOutputExists (the default, as in the source
// framework) only when there is output. The subject is the description,
// else "Scheduled Job Output For [command]".
func (e *Event) EmailOutputTo(addresses []string, onlyIfOutputExists ...bool) *Event {
	only := len(onlyIfOutputExists) == 0 || onlyIfOutputExists[0]
	e.a.capture = true
	return e.Then(e.emailOutput(addresses, only))
}

// EmailWrittenOutputTo emails the event's output when there is some.
func (e *Event) EmailWrittenOutputTo(addresses []string) *Event {
	return e.EmailOutputTo(addresses, true)
}

// EmailOutputOnFailure emails the event's output when it fails.
func (e *Event) EmailOutputOnFailure(addresses []string) *Event {
	e.a.capture = true
	return e.OnFailure(e.emailOutput(addresses, false))
}

func (e *Event) emailOutput(addresses []string, onlyIfOutputExists bool) Hook {
	return func(ctx context.Context, x *Execution) error {
		if onlyIfOutputExists && strings.TrimSpace(x.Output) == "" {
			return nil
		}
		if e.s.mailer == nil {
			return ErrNoMailer
		}
		m := e.s.mailer()
		if m == nil {
			return ErrNoMailer
		}
		return m.SendOutput(ctx, addresses, e.emailSubject(), x.Output)
	}
}

// emailSubject is the source framework's getEmailSubject.
func (e *Event) emailSubject() string {
	if d := e.Description(); d != "" {
		return d
	}
	return "Scheduled Job Output For [" + e.command + "]"
}

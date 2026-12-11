package mail

import (
	"context"
	"slices"
	"time"

	"github.com/samehelhawary/golara-framework/bus"
)

// PendingMail is a mail being addressed before it is sent (the source
// framework's PendingMail): mail.To(user).Cc(…).Send(ctx, mailable).
type PendingMail struct {
	mailer      *Mailer
	manager     *Manager
	to, cc, bcc []Address
	locale      string
	err         error
}

func (p *PendingMail) add(dst *[]Address, recipients []any) *PendingMail {
	as, err := Addresses(recipients...)
	if err != nil && p.err == nil {
		p.err = err
	}
	*dst = append(*dst, as...)
	return p
}

// To adds recipients. The first recipient implementing LocalePreferrer
// sets the locale unless one was set (the source framework's
// HasLocalePreference).
func (p *PendingMail) To(recipients ...any) *PendingMail {
	if p.locale == "" {
		for _, r := range recipients {
			if lp, ok := r.(LocalePreferrer); ok && lp.PreferredLocale() != "" {
				p.locale = lp.PreferredLocale()
				break
			}
		}
	}
	return p.add(&p.to, recipients)
}

// Cc adds carbon-copy recipients.
func (p *PendingMail) Cc(recipients ...any) *PendingMail { return p.add(&p.cc, recipients) }

// Bcc adds blind carbon-copy recipients.
func (p *PendingMail) Bcc(recipients ...any) *PendingMail { return p.add(&p.bcc, recipients) }

// Locale sets the locale the mail renders in.
func (p *PendingMail) Locale(locale string) *PendingMail {
	p.locale = locale
	return p
}

// fill prepares mb with the pending recipients and locale.
func (p *PendingMail) fill(mb Mailable) (*Mail, error) {
	if p.err != nil {
		return nil, p.err
	}
	m := Prepare(mb)
	p.apply(m)
	return m, nil
}

func (p *PendingMail) apply(m *Mail) {
	m.to = append(m.to, p.to...)
	m.cc = append(m.cc, p.cc...)
	m.bcc = append(m.bcc, p.bcc...)
	if p.locale != "" {
		m.locale = p.locale
	}
}

func (p *PendingMail) target(mb Mailable) (*Mailer, error) {
	switch {
	case p.err != nil:
		return nil, p.err
	case p.mailer != nil:
		return p.mailer, nil
	case p.manager == nil:
		return nil, ErrNoManager
	}
	return p.manager.mailerFor(mb)
}

// Send sends mb to the recipients, or queues it when it implements
// ShouldQueue.
func (p *PendingMail) Send(ctx context.Context, mb Mailable) (*SentMessage, error) {
	if _, ok := mb.(ShouldQueue); ok {
		return nil, p.Queue(ctx, mb)
	}
	return p.SendNow(ctx, mb)
}

// SendNow sends mb at once.
func (p *PendingMail) SendNow(ctx context.Context, mb Mailable) (*SentMessage, error) {
	m, err := p.target(mb)
	if err != nil {
		return nil, err
	}
	prepared, err := p.fill(mb)
	if err != nil {
		return nil, err
	}
	return m.sendPrepared(ctx, prepared)
}

// Queue queues mb for the recipients.
func (p *PendingMail) Queue(ctx context.Context, mb Mailable, opts ...bus.Option) error {
	m, err := p.target(mb)
	if err != nil {
		return err
	}
	prepared, err := p.fill(mb)
	if err != nil {
		return err
	}
	return m.queuePrepared(ctx, prepared, p, opts)
}

// Later queues mb to be sent after delay.
func (p *PendingMail) Later(ctx context.Context, delay time.Duration, mb Mailable, opts ...bus.Option) error {
	return p.Queue(ctx, mb, append(slices.Clone(opts), bus.Delay(delay))...)
}

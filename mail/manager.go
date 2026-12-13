package mail

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/events"
)

// TransportFactory builds a transport from a mailer's configuration
// (the mailers.<name> map, with "url" already merged in). Contrib
// transports register one with Manager.Extend.
type TransportFactory func(m *Manager, cfg map[string]any) (Transport, error)

// Manager builds and caches the configured mailers (the source
// framework's MailManager), from the mail.* configuration:
//
//	mail.default        the default mailer name
//	mail.mailers.<name> {transport, url, …transport options}
//	mail.from           {address, name}; also reply_to, to, return_path,
//	                    each overridable per mailer
//	mail.markdown       {theme, paths}
//	mail.log_channel    the log channel of the log transport
type Manager struct {
	cfg       *config.Repository
	events    *events.Dispatcher
	bus       *bus.Dispatcher
	logs      func(channel string) (*slog.Logger, error)
	disks     func(name string) (StorageDisk, error)
	markdown  *Markdown
	fake      atomic.Pointer[MailFake]
	mu        sync.Mutex
	mailers   map[string]*Mailer
	factories map[string]TransportFactory
	def       string
}

// ManagerOption configures a Manager.
type ManagerOption func(*Manager)

// ManagerEvents sets the event dispatcher of the mailers.
func ManagerEvents(d *events.Dispatcher) ManagerOption { return func(m *Manager) { m.events = d } }

// ManagerBus sets the bus queued mail goes to.
func ManagerBus(d *bus.Dispatcher) ManagerOption { return func(m *Manager) { m.bus = d } }

// ManagerLogs sets how the log transport finds its channel ("" for the
// default channel).
func ManagerLogs(fn func(channel string) (*slog.Logger, error)) ManagerOption {
	return func(m *Manager) { m.logs = fn }
}

// ManagerStorage sets how storage attachments find their disk.
func ManagerStorage(fn func(name string) (StorageDisk, error)) ManagerOption {
	return func(m *Manager) { m.disks = fn }
}

// ManagerApp sets what the mail components show of the application.
func ManagerApp(app App) ManagerOption {
	return func(m *Manager) { m.markdown.app = app }
}

// NewManager returns a manager reading cfg (an empty configuration when
// nil).
func NewManager(cfg *config.Repository, opts ...ManagerOption) *Manager {
	if cfg == nil {
		cfg = config.New(nil)
	}
	m := &Manager{cfg: cfg, mailers: map[string]*Mailer{}, factories: map[string]TransportFactory{}}
	md := MarkdownOptions{Theme: str(cfg.Get("mail.markdown.theme"))}
	if paths, ok := cfg.Get("mail.markdown.paths").([]any); ok {
		md.Paths = make([]string, 0, len(paths))
		for _, p := range paths {
			md.Paths = append(md.Paths, str(p))
		}
	} else if paths, ok := cfg.Get("mail.markdown.paths").([]string); ok {
		md.Paths = paths
	}
	m.markdown = NewMarkdown(md)
	for _, o := range opts {
		o(m)
	}
	return m
}

// Config is the configuration the manager reads (for transports that
// read services.* keys).
func (m *Manager) Config() *config.Repository { return m.cfg }

// Markdown is the Markdown renderer the mailers share.
func (m *Manager) Markdown() *Markdown { return m.markdown }

// DefaultMailer returns the default mailer name (mail.default, else
// "smtp").
func (m *Manager) DefaultMailer() string {
	m.mu.Lock()
	def := m.def
	m.mu.Unlock()
	if def != "" {
		return def
	}
	if d := str(m.cfg.Get("mail.default")); d != "" {
		return d
	}
	return "smtp"
}

// SetDefaultMailer changes the default mailer.
func (m *Manager) SetDefaultMailer(name string) {
	m.mu.Lock()
	m.def = name
	m.mu.Unlock()
}

// Extend registers a transport factory for a transport name.
func (m *Manager) Extend(transport string, f TransportFactory) {
	m.mu.Lock()
	m.factories[transport] = f
	m.mu.Unlock()
}

// Mailer returns the named mailer ("" or none for the default),
// building it on first use.
func (m *Manager) Mailer(name ...string) (*Mailer, error) {
	n := ""
	if len(name) > 0 {
		n = name[0]
	}
	if n == "" {
		n = m.DefaultMailer()
	}
	m.mu.Lock()
	if mm, ok := m.mailers[n]; ok {
		m.mu.Unlock()
		return mm, nil
	}
	m.mu.Unlock()
	mm, err := m.resolve(n)
	if err != nil {
		if m.fake.Load() != nil {
			// A faked manager records mail for mailers that are not
			// configured, as the source framework's MailFake does.
			mm = NewMailer(n, nil, WithMarkdown(m.markdown))
			mm.manager = m
			return mm, nil
		}
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if existing, ok := m.mailers[n]; ok {
		return existing, nil
	}
	m.mailers[n] = mm
	return mm, nil
}

// MustMailer is Mailer that panics on error.
func (m *Manager) MustMailer(name ...string) *Mailer {
	mm, err := m.Mailer(name...)
	if err != nil {
		panic(err)
	}
	return mm
}

// Purge forgets a built mailer so it is built again ("" for the
// default).
func (m *Manager) Purge(name string) {
	if name == "" {
		name = m.DefaultMailer()
	}
	m.mu.Lock()
	delete(m.mailers, name)
	m.mu.Unlock()
}

// Build returns a mailer for a configuration that is not in mail.mailers
// (the source framework's Mail::build).
func (m *Manager) Build(cfg map[string]any) (*Mailer, error) {
	name := str(cfg["name"])
	if name == "" {
		name = "ondemand"
	}
	return m.newMailer(name, cfg)
}

// ErrUnknownMailer is returned (wrapped) for a mailer that is not
// configured.
var ErrUnknownMailer = errors.New("mail: mailer is not defined")

// ErrUnknownTransport is returned (wrapped) for an unsupported transport.
var ErrUnknownTransport = errors.New("mail: unsupported mail transport")

func (m *Manager) mailerConfig(name string) (map[string]any, error) {
	cfg, ok := m.cfg.Get("mail.mailers." + name).(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownMailer, name)
	}
	return cfg, nil
}

func (m *Manager) resolve(name string) (*Mailer, error) {
	cfg, err := m.mailerConfig(name)
	if err != nil {
		return nil, err
	}
	return m.newMailer(name, cfg)
}

func (m *Manager) newMailer(name string, cfg map[string]any) (*Mailer, error) {
	t, err := m.Transport(cfg)
	if err != nil {
		return nil, fmt.Errorf("mail: mailer %s: %w", name, err)
	}
	mm := NewMailer(name, t, WithEvents(m.events), WithMarkdown(m.markdown), WithStorage(m.disks), WithBus(m.bus))
	mm.manager = m
	if a, ok := m.address(cfg, "from"); ok {
		mm.AlwaysFrom(a.Address, a.Name)
	}
	if a, ok := m.address(cfg, "reply_to"); ok {
		mm.AlwaysReplyTo(a.Address, a.Name)
	}
	if a, ok := m.address(cfg, "to"); ok {
		mm.AlwaysTo(a.Address, a.Name)
	}
	if a, ok := m.address(cfg, "return_path"); ok {
		mm.AlwaysReturnPath(a.Address)
	}
	return mm, nil
}

// address reads a global address: the mailer's own key, else mail.<key>
// (setGlobalAddress); a return path may be a plain string.
func (m *Manager) address(cfg map[string]any, key string) (Address, bool) {
	v, ok := cfg[key]
	if !ok {
		v = m.cfg.Get("mail." + key)
	}
	switch x := v.(type) {
	case string:
		return Address{Address: x}, x != ""
	case map[string]any:
		a := Address{Address: str(x["address"]), Name: str(x["name"])}
		return a, a.Address != ""
	case map[string]string:
		return Address{Address: x["address"], Name: x["name"]}, x["address"] != ""
	}
	return Address{}, false
}

// Transport builds the transport of a mailer configuration
// (createSymfonyTransport). A "url" key is merged in: its scheme is the
// transport when none is set.
func (m *Manager) Transport(cfg map[string]any) (Transport, error) {
	name := str(cfg["transport"])
	if u := str(cfg["url"]); u != "" && name == "" {
		pu, err := url.Parse(u)
		if err != nil {
			return nil, fmt.Errorf("mail: url: %w", err)
		}
		name = pu.Scheme
		if name == "smtps" {
			name = "smtp"
		}
	}
	m.mu.Lock()
	f, ok := m.factories[name]
	m.mu.Unlock()
	if ok {
		return f(m, cfg)
	}
	switch name {
	case "smtp":
		return m.smtp(cfg)
	case "sendmail", "mail":
		// The source framework's "mail" transport (PHP's mail()) is
		// sendmail.
		return NewSendmailTransport(str(cfg["path"]))
	case "log":
		return m.logTransport(cfg)
	case "array":
		return NewArrayTransport(), nil
	case "failover", "roundrobin":
		var ts []Transport
		for _, n := range strings1(cfg["mailers"]) {
			mc, err := m.mailerConfig(n)
			if err != nil {
				return nil, err
			}
			t, err := m.Transport(mc)
			if err != nil {
				return nil, err
			}
			ts = append(ts, t)
		}
		retry := Duration(cfg["retry_after"])
		if name == "failover" {
			return NewFailoverTransport(ts, retry), nil
		}
		return NewRoundRobinTransport(ts, retry), nil
	}
	return nil, fmt.Errorf("%w: %q%s", ErrUnknownTransport, name, contribHint(name))
}

// contribHint says where a transport that is not built in comes from.
func contribHint(name string) string {
	switch name {
	case "mailgun", "postmark", "resend", "cloudflare":
		return " (register it with contrib/mailproviders: mailproviders.Register)"
	case "ses", "ses-v2":
		return " (register it with contrib/aws/ses: ses.Register)"
	}
	return ""
}

func (m *Manager) smtp(cfg map[string]any) (Transport, error) {
	var c SMTPConfig
	if u := str(cfg["url"]); u != "" {
		var err error
		if c, err = ParseSMTPURL(u); err != nil {
			return nil, err
		}
	}
	if v := str(cfg["scheme"]); v != "" {
		c.Scheme = v
	} else if enc := str(cfg["encryption"]); enc == "ssl" || enc == "smtps" {
		c.Scheme = "smtps"
	}
	if v := str(cfg["host"]); v != "" {
		c.Host = v
	}
	if v := Int(cfg["port"]); v != 0 {
		c.Port = v
	}
	if v := str(cfg["username"]); v != "" {
		c.Username = v
	}
	if v := str(cfg["password"]); v != "" {
		c.Password = v
	}
	if v := Duration(cfg["timeout"]); v != 0 {
		c.Timeout = v
	}
	if v := str(cfg["local_domain"]); v != "" {
		c.LocalDomain = v
	}
	if b, ok := cfg["require_tls"].(bool); ok {
		c.RequireTLS = b
	}
	if b, ok := cfg["auto_tls"].(bool); ok {
		c.AutoTLS = &b
	}
	if b, ok := cfg["verify_peer"].(bool); ok {
		c.VerifyPeer = &b
	}
	return NewSMTPTransport(c)
}

func (m *Manager) logTransport(cfg map[string]any) (Transport, error) {
	channel := str(cfg["channel"])
	if channel == "" {
		channel = str(m.cfg.Get("mail.log_channel"))
	}
	if m.logs == nil {
		return NewLogTransport(nil), nil
	}
	l, err := m.logs(channel)
	if err != nil {
		return nil, err
	}
	return NewLogTransport(l), nil
}

// mailerFor returns the mailer a mailable names, else the default.
func (m *Manager) mailerFor(mb Mailable) (*Mailer, error) {
	if u, ok := mb.(UsesMailer); ok && u.MailerName() != "" {
		return m.Mailer(u.MailerName())
	}
	return m.Mailer()
}

// To starts a mail to recipients with the default mailer (or the one
// the mailable names).
func (m *Manager) To(recipients ...any) *PendingMail {
	return (&PendingMail{manager: m}).To(recipients...)
}

// Cc starts a mail with carbon-copy recipients.
func (m *Manager) Cc(recipients ...any) *PendingMail {
	return (&PendingMail{manager: m}).Cc(recipients...)
}

// Bcc starts a mail with blind carbon-copy recipients.
func (m *Manager) Bcc(recipients ...any) *PendingMail {
	return (&PendingMail{manager: m}).Bcc(recipients...)
}

// Send sends mb with its mailer (see Mailer.Send).
func (m *Manager) Send(ctx context.Context, mb Mailable) (*SentMessage, error) {
	return (&PendingMail{manager: m}).Send(ctx, mb)
}

// SendNow sends mb at once.
func (m *Manager) SendNow(ctx context.Context, mb Mailable) (*SentMessage, error) {
	return (&PendingMail{manager: m}).SendNow(ctx, mb)
}

// Queue queues mb.
func (m *Manager) Queue(ctx context.Context, mb Mailable, opts ...bus.Option) error {
	return (&PendingMail{manager: m}).Queue(ctx, mb, opts...)
}

// Later queues mb to be sent after delay.
func (m *Manager) Later(ctx context.Context, delay time.Duration, mb Mailable, opts ...bus.Option) error {
	return (&PendingMail{manager: m}).Later(ctx, delay, mb, opts...)
}

// Raw sends a plain-text message with the default mailer.
func (m *Manager) Raw(ctx context.Context, text string, fn func(*Message)) (*SentMessage, error) {
	mm, err := m.Mailer()
	if err != nil {
		return nil, err
	}
	return mm.Raw(ctx, text, fn)
}

// Render renders the HTML of mb.
func (m *Manager) Render(ctx context.Context, mb Mailable) (string, error) {
	mm, err := m.mailerFor(mb)
	if err != nil {
		return "", err
	}
	return mm.Render(ctx, mb)
}

// str, Int and Duration read configuration values.
func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	case fmt.Stringer:
		return x.String()
	}
	return fmt.Sprint(v)
}

// Int reads an integer configuration value (int, float or numeric
// string), for transports.
func Int(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(x)
		return n
	}
	return 0
}

// Duration reads a duration configuration value: a time.Duration, a
// number of seconds or a duration string such as "30s".
func Duration(v any) time.Duration {
	switch x := v.(type) {
	case time.Duration:
		return x
	case int:
		return time.Duration(x) * time.Second
	case int64:
		return time.Duration(x) * time.Second
	case float64:
		return time.Duration(x * float64(time.Second))
	case string:
		if d, err := time.ParseDuration(x); err == nil {
			return d
		}
		if f, err := strconv.ParseFloat(x, 64); err == nil {
			return time.Duration(f * float64(time.Second))
		}
	}
	return 0
}

// String reads a string configuration value, for transports.
func String(v any) string { return str(v) }

func strings1(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, s := range x {
			out = append(out, str(s))
		}
		return out
	case string:
		return strings.Split(x, ",")
	}
	return nil
}

var def atomic.Pointer[Manager]

// SetDefault makes m the default manager of the package functions and queued
// mail; the application sets it at boot.
// It returns the previous default, so a test can put it back.
func SetDefault(m *Manager) *Manager { return def.Swap(m) }

// Default returns the default manager (nil before SetDefault).
func Default() *Manager { return def.Load() }

// To starts a mail to recipients with the default manager.
func To(recipients ...any) *PendingMail {
	p := &PendingMail{manager: Default()}
	if p.manager == nil {
		p.err = ErrNoManager
	}
	return p.To(recipients...)
}

// Send sends mb with the default manager.
func Send(ctx context.Context, mb Mailable) (*SentMessage, error) {
	m := Default()
	if m == nil {
		return nil, ErrNoManager
	}
	return m.Send(ctx, mb)
}

// Queue queues mb with the default manager.
func Queue(ctx context.Context, mb Mailable, opts ...bus.Option) error {
	m := Default()
	if m == nil {
		return ErrNoManager
	}
	return m.Queue(ctx, mb, opts...)
}

// Later queues mb with the default manager, to be sent after delay.
func Later(ctx context.Context, delay time.Duration, mb Mailable, opts ...bus.Option) error {
	m := Default()
	if m == nil {
		return ErrNoManager
	}
	return m.Later(ctx, delay, mb, opts...)
}

// Raw sends a plain-text message with the default manager.
func Raw(ctx context.Context, text string, fn func(*Message)) (*SentMessage, error) {
	m := Default()
	if m == nil {
		return nil, ErrNoManager
	}
	return m.Raw(ctx, text, fn)
}

// MailerNamed returns a mailer of the default manager.
func MailerNamed(name string) (*Mailer, error) {
	m := Default()
	if m == nil {
		return nil, ErrNoManager
	}
	return m.Mailer(name)
}

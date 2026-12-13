package session

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/crypt"
	"github.com/samehelhawary/golara-framework/support"
	"github.com/samehelhawary/golara-framework/support/manager"
	"github.com/samehelhawary/golara-framework/support/str"
)

// Config mirrors the source framework's config/session.php.
type Config struct {
	Driver        string // file, array, null, cookie, database (session/dbsession) or a cache store such as redis (session/cachesession)
	Lifetime      int    // minutes
	ExpireOnClose bool
	Encrypt       bool
	Files         string // directory for the file driver
	Connection    string
	Table         string
	Store         string
	Lottery       [2]int // GC odds: Lottery[0] chances out of Lottery[1]
	Cookie        string // session cookie name
	Path          string
	Domain        string
	Secure        bool
	HTTPOnly      bool
	SameSite      string // lax, strict, none or ""
	Partitioned   bool
}

// DefaultConfig returns the source framework's defaults, with the cookie
// named "golara_session".
func DefaultConfig() Config {
	return Config{
		Driver:   "file",
		Lifetime: 120,
		Table:    "sessions",
		Lottery:  [2]int{2, 100},
		Cookie:   "golara_session",
		Path:     "/",
		HTTPOnly: true,
		SameSite: "lax",
	}
}

// ConfigFromRepository reads the "session" section over DefaultConfig. When
// session.cookie is not set, the name is derived from app.name as in the
// source (slug + "_session").
func ConfigFromRepository(r *config.Repository) Config {
	c := DefaultConfig()
	if name, err := r.String("app.name"); err == nil && name != "" {
		c.Cookie = str.Slug(name, "_") + "_session"
	}
	strOpt := func(key string, dst *string) {
		if v, err := r.String("session." + key); err == nil {
			*dst = v
		}
	}
	boolean := func(key string, dst *bool) {
		if v, err := r.Boolean("session." + key); err == nil {
			*dst = v
		}
	}
	strOpt("driver", &c.Driver)
	strOpt("files", &c.Files)
	strOpt("connection", &c.Connection)
	strOpt("table", &c.Table)
	strOpt("store", &c.Store)
	strOpt("cookie", &c.Cookie)
	strOpt("path", &c.Path)
	strOpt("domain", &c.Domain)
	strOpt("same_site", &c.SameSite)
	boolean("expire_on_close", &c.ExpireOnClose)
	boolean("encrypt", &c.Encrypt)
	boolean("secure", &c.Secure)
	boolean("http_only", &c.HTTPOnly)
	boolean("partitioned", &c.Partitioned)
	if v, err := r.Integer("session.lifetime"); err == nil {
		c.Lifetime = v
	} else if f, err := r.Float("session.lifetime"); err == nil {
		c.Lifetime = int(f)
	}
	if l, ok := r.Get("session.lottery").([]any); ok && len(l) == 2 {
		c.Lottery = [2]int{int(toFloat(l[0])), int(toFloat(l[1]))}
	}
	return c
}

// HandlerFactory builds a handler for a custom driver.
type HandlerFactory func(cfg Config) (Handler, error)

// Manager builds session handlers and stores from a Config.
type Manager struct {
	cfg     Config
	enc     *crypt.Encrypter
	drivers *manager.Manager[Handler]
}

// NewManager returns a Manager. enc is required when cfg.Encrypt is set.
func NewManager(cfg Config, enc *crypt.Encrypter) *Manager {
	m := &Manager{cfg: cfg, enc: enc}
	m.drivers = manager.New[Handler](func() string { return m.cfg.Driver })
	m.Extend("file", func(c Config) (Handler, error) {
		if c.Files == "" {
			return nil, fmt.Errorf("session: the file driver needs session.files")
		}
		return NewFileHandler(c.Files, c.Lifetime), nil
	})
	m.Extend("array", func(c Config) (Handler, error) { return NewMemoryHandler(c.Lifetime), nil })
	m.Extend("null", func(Config) (Handler, error) { return NewNullHandler(), nil })
	m.Extend("cookie", func(c Config) (Handler, error) {
		return NewCookieHandler(c.Lifetime, c.ExpireOnClose), nil
	})
	m.Extend("database", func(Config) (Handler, error) {
		return nil, fmt.Errorf("%w: the database session driver needs a database: register it with dbsession.Register", manager.ErrDriverNotSupported)
	})
	for _, d := range []string{"redis", "memcached", "dynamodb", "apc", "cache"} {
		m.Extend(d, func(Config) (Handler, error) {
			return nil, fmt.Errorf("%w: the %q session driver is not available yet", manager.ErrDriverNotSupported, d)
		})
	}
	return m
}

// Config returns the configuration.
func (m *Manager) Config() Config { return m.cfg }

// Extend registers a custom driver.
func (m *Manager) Extend(driver string, f HandlerFactory) {
	m.drivers.Extend(driver, func(string, map[string]any) (Handler, error) { return f(m.cfg) })
}

// Handler returns the handler for driver, or for the configured driver.
// Handlers are built once and shared. For the cookie driver, the returned
// *CookieHandler is a template: see CookieHandler.ForRequest.
func (m *Manager) Handler(driver ...string) (Handler, error) {
	return m.drivers.Driver(driver...)
}

// BuildStore returns a store for one request using handler h. The store is
// encrypted when the configuration says so.
func (m *Manager) BuildStore(h Handler, id string) (*Store, error) {
	if m.cfg.Encrypt {
		if m.enc == nil {
			return nil, fmt.Errorf("session: encrypt is set but no encrypter was given")
		}
		return NewEncryptedStore(m.cfg.Cookie, h, m.enc, id), nil
	}
	return NewStore(m.cfg.Cookie, h, id), nil
}

// NewStore returns a store backed by the configured driver. Do not use it
// for the cookie driver; use BuildStore with CookieHandler.ForRequest.
func (m *Manager) NewStore(id string) (*Store, error) {
	h, err := m.Handler()
	if err != nil {
		return nil, err
	}
	return m.BuildStore(h, id)
}

// UsingCookieSessions reports whether the configured driver is the cookie
// driver.
func (m *Manager) UsingCookieSessions() bool { return strings.EqualFold(m.cfg.Driver, "cookie") }

// MaybeGC runs the handler's garbage collection with the configured lottery
// odds, as the StartSession middleware does after a request. It reports
// whether GC ran.
func (m *Manager) MaybeGC(ctx context.Context) (bool, error) {
	l, err := support.Odds[bool](m.cfg.Lottery[0], m.cfg.Lottery[1])
	if err != nil || !l.Wins() {
		return false, nil
	}
	h, err := m.Handler()
	if err != nil {
		return false, err
	}
	_, err = h.GC(ctx, time.Duration(m.cfg.Lifetime)*time.Minute)
	return true, err
}

package hash

import (
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/support/manager"
)

// Config is the source framework's config/hashing.php.
type Config struct {
	// Driver is the default driver: bcrypt, argon or argon2id.
	Driver string
	Bcrypt BcryptConfig
	Argon  ArgonConfig
	// RehashOnLogin makes the authentication guards rehash a password
	// whose hash NeedsRehash after a successful login.
	RehashOnLogin bool
}

// BcryptConfig is the bcrypt section of config/hashing.php.
type BcryptConfig struct {
	Rounds int
	Verify bool
	Limit  int
}

// ArgonConfig is the argon section of config/hashing.php, shared by the
// argon and argon2id drivers.
type ArgonConfig struct {
	Memory  int
	Time    int
	Threads int
	Verify  bool
}

// DefaultConfig returns config/hashing.php's defaults.
func DefaultConfig() Config {
	return Config{
		Driver:        "bcrypt",
		Bcrypt:        BcryptConfig{Rounds: 12, Verify: true},
		Argon:         ArgonConfig{Memory: 65536, Time: 4, Threads: 1, Verify: true},
		RehashOnLogin: true,
	}
}

// ConfigFromRepository reads the hashing section of r, with the defaults
// of DefaultConfig for missing keys.
func ConfigFromRepository(r *config.Repository) Config {
	c := DefaultConfig()
	str := func(key string, def string) string {
		if v, err := r.String(key, def); err == nil {
			return v
		}
		return def
	}
	num := func(key string, def int) int {
		if v, err := r.Integer(key, def); err == nil {
			return v
		}
		return def
	}
	flag := func(key string, def bool) bool {
		if v, err := r.Boolean(key, def); err == nil {
			return v
		}
		return def
	}
	c.Driver = str("hashing.driver", c.Driver)
	c.Bcrypt.Rounds = num("hashing.bcrypt.rounds", c.Bcrypt.Rounds)
	c.Bcrypt.Verify = flag("hashing.bcrypt.verify", c.Bcrypt.Verify)
	c.Bcrypt.Limit = num("hashing.bcrypt.limit", c.Bcrypt.Limit)
	c.Argon.Memory = num("hashing.argon.memory", c.Argon.Memory)
	c.Argon.Time = num("hashing.argon.time", c.Argon.Time)
	c.Argon.Threads = num("hashing.argon.threads", c.Argon.Threads)
	c.Argon.Verify = flag("hashing.argon.verify", c.Argon.Verify)
	c.RehashOnLogin = flag("hashing.rehash_on_login", c.RehashOnLogin)
	return c
}

// Factory builds a custom driver from the configuration.
type Factory func(cfg Config) (Hasher, error)

// Manager builds the hashing drivers and hashes with the default one. It
// is the source framework's HashManager, and implements Hasher itself.
type Manager struct {
	cfg     Config
	drivers *manager.Manager[Hasher]
}

var _ Hasher = (*Manager)(nil)

// NewManager returns a Manager with the bcrypt, argon and argon2id
// drivers.
func NewManager(cfg Config) *Manager {
	m := &Manager{cfg: cfg}
	m.drivers = manager.New[Hasher](func() string {
		if m.cfg.Driver == "" {
			return "bcrypt"
		}
		return m.cfg.Driver
	})
	m.Extend("bcrypt", func(c Config) (Hasher, error) {
		return &BcryptHasher{Rounds: c.Bcrypt.Rounds, VerifyAlgorithm: c.Bcrypt.Verify, Limit: c.Bcrypt.Limit}, nil
	})
	argon := func(algo string) Factory {
		return func(c Config) (Hasher, error) {
			return &ArgonHasher{
				Algorithm: algo, Memory: c.Argon.Memory, Time: c.Argon.Time,
				Threads: c.Argon.Threads, VerifyAlgorithm: c.Argon.Verify,
			}, nil
		}
	}
	m.Extend("argon", argon(Argon2i))
	m.Extend("argon2id", argon(Argon2id))
	return m
}

// Config returns the configuration.
func (m *Manager) Config() Config { return m.cfg }

// Extend registers a custom driver.
func (m *Manager) Extend(driver string, f Factory) {
	m.drivers.Extend(driver, func(string, map[string]any) (Hasher, error) { return f(m.cfg) })
}

// Driver returns the named driver, or the default one.
func (m *Manager) Driver(name ...string) (Hasher, error) { return m.drivers.Driver(name...) }

// DefaultDriver returns the default driver's name.
func (m *Manager) DefaultDriver() string { return m.drivers.DefaultName() }

// SetDefaultDriver changes the default driver.
func (m *Manager) SetDefaultDriver(name string) { m.drivers.SetDefault(name) }

// RehashOnLogin reports whether guards rehash passwords after a login.
func (m *Manager) RehashOnLogin() bool { return m.cfg.RehashOnLogin }

// Info describes hashed: see GetInfo.
func (m *Manager) Info(hashed string) Info { return GetInfo(hashed) }

// IsHashed reports whether value is a recognised hash.
func (m *Manager) IsHashed(value string) bool { return IsHashed(value) }

// Make hashes plain with the default driver.
func (m *Manager) Make(plain string) (string, error) { return m.MakeWith(plain, Options{}) }

// MakeWith hashes plain with the default driver and opts.
func (m *Manager) MakeWith(plain string, opts Options) (string, error) {
	d, err := m.Driver()
	if err != nil {
		return "", err
	}
	return d.MakeWith(plain, opts)
}

// Check reports whether plain matches hashed, with the default driver.
// It is false when the default driver cannot be built.
func (m *Manager) Check(plain, hashed string) bool {
	ok, _ := m.Verify(plain, hashed)
	return ok
}

// Verify is Check with the default driver's error.
func (m *Manager) Verify(plain, hashed string) (bool, error) {
	d, err := m.Driver()
	if err != nil {
		return false, err
	}
	return d.Verify(plain, hashed)
}

// NeedsRehash reports whether hashed needs rehashing with the default
// driver. It is true when the default driver cannot be built.
func (m *Manager) NeedsRehash(hashed string) bool { return m.NeedsRehashWith(hashed, Options{}) }

// NeedsRehashWith is NeedsRehash with overridden options.
func (m *Manager) NeedsRehashWith(hashed string, opts Options) bool {
	d, err := m.Driver()
	if err != nil {
		return true
	}
	return d.NeedsRehashWith(hashed, opts)
}

// VerifyConfiguration reports whether hashed matches the default driver's
// algorithm and options.
func (m *Manager) VerifyConfiguration(hashed string) bool {
	d, err := m.Driver()
	if err != nil {
		return false
	}
	return d.VerifyConfiguration(hashed)
}

package apitokens

import (
	"net/url"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/config"
)

// DefaultTable is the table tokens are stored in.
const DefaultTable = "personal_access_tokens"

// DefaultOwnerType is the tokenable_type stored for owners that do not
// implement Tokenable.
const DefaultOwnerType = "user"

// DefaultStateful are the first-party domains of the source framework's
// default configuration, before the application URL's host is added.
var DefaultStateful = []string{"localhost", "localhost:3000", "127.0.0.1", "127.0.0.1:8000", "::1"}

// Config configures a Manager: the source framework's token
// configuration file, plus the storage settings. The zero value is
// usable: tokens never expire, have no prefix, live in
// DefaultTable on the default connection, and no domain is stateful.
type Config struct {
	// Expiration is how long a token is valid after it was created
	// (expiration, in minutes in the file); zero means tokens do not
	// expire unless they have an expiry date of their own.
	Expiration time.Duration
	// Prefix is put in front of the secret of new tokens (token_prefix),
	// so secret scanners can recognize them.
	Prefix string
	// Stateful are the domains (host or host:port, "*" matches any
	// characters) whose requests may authenticate with the session
	// instead of a token: the first-party SPA mode.
	Stateful []string
	// Guards are the guards tried for stateful requests (guard; ["web"]
	// when empty).
	Guards []string
	// Table is the tokens table (DefaultTable when empty).
	Table string
	// Connection is the database connection ("" for the default).
	Connection string
	// OwnerType is the tokenable_type of owners that do not implement
	// Tokenable (DefaultOwnerType when empty).
	OwnerType string
	// SkipLastUsed turns off the last_used_at update after each
	// authenticated request.
	SkipLastUsed bool
}

func (c Config) table() string {
	if c.Table == "" {
		return DefaultTable
	}
	return c.Table
}

func (c Config) ownerType() string {
	if c.OwnerType == "" {
		return DefaultOwnerType
	}
	return c.OwnerType
}

func (c Config) guards() []string {
	if len(c.Guards) == 0 {
		return []string{"web"}
	}
	return c.Guards
}

// ConfigFromRepository reads the "apitokens" configuration section:
// expiration (minutes), token_prefix, stateful (a list or a
// comma-separated string; DefaultStateful plus the host of app.url when
// unset), guard (a name or a list), table, connection, owner_type and
// last_used_at (false turns the update off).
func ConfigFromRepository(r *config.Repository) Config {
	var c Config
	if r.Has("apitokens.expiration") {
		if mins := config.Get[int](r, "apitokens.expiration"); mins > 0 {
			c.Expiration = time.Duration(mins) * time.Minute
		}
	}
	c.Prefix = config.Get[string](r, "apitokens.token_prefix")
	c.Table = config.Get[string](r, "apitokens.table")
	c.Connection = config.Get[string](r, "apitokens.connection")
	c.OwnerType = config.Get[string](r, "apitokens.owner_type")
	if r.Has("apitokens.last_used_at") {
		c.SkipLastUsed = !config.Get[bool](r, "apitokens.last_used_at")
	}
	if v, ok := r.Lookup("apitokens.stateful"); ok && v != nil {
		c.Stateful = stringList(v)
	} else {
		c.Stateful = append([]string(nil), DefaultStateful...)
		if u, err := url.Parse(config.Get[string](r, "app.url")); err == nil && u.Host != "" {
			c.Stateful = append(c.Stateful, u.Host)
		}
	}
	if v, ok := r.Lookup("apitokens.guard"); ok && v != nil {
		c.Guards = stringList(v)
	}
	return c
}

// stringList reads a configuration value as a list of strings: a
// comma-separated string or a list.
func stringList(v any) []string {
	var out []string
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	switch v := v.(type) {
	case string:
		for p := range strings.SplitSeq(v, ",") {
			add(p)
		}
	case []string:
		for _, s := range v {
			add(s)
		}
	case []any:
		for _, s := range v {
			if s, ok := s.(string); ok {
				add(s)
			}
		}
	}
	return out
}

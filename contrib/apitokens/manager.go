package apitokens

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash/crc32"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/support/str"
)

// ErrNotInstalled is returned by the package functions before a manager
// is installed with SetDefault (Provider does it at boot).
var ErrNotInstalled = errors.New("apitokens: no token manager is installed (add apitokens.Provider to the application)")

// secretLength is the number of random characters of a token's secret.
const secretLength = 40

// Option configures a Manager.
type Option func(*Manager)

// WithReporter sets the function that receives the errors of the
// background last_used_at updates, which never fail a request. Provider
// reports them to the application's exception handler.
func WithReporter(fn func(ctx context.Context, err error)) Option {
	return func(m *Manager) { m.report = fn }
}

// Manager creates, finds and revokes personal access tokens. It is safe
// for concurrent use.
type Manager struct {
	db     auth.ConnectionResolver
	cfg    Config
	report func(ctx context.Context, err error)
}

// New returns a manager storing tokens in the database of db.
func New(db auth.ConnectionResolver, cfg Config, opts ...Option) *Manager {
	m := &Manager{db: db, cfg: cfg}
	for _, o := range opts {
		o(m)
	}
	return m
}

// Config returns the configuration.
func (m *Manager) Config() Config { return m.cfg }

// OwnerType returns the tokenable_type stored for owner's tokens.
func (m *Manager) OwnerType(owner auth.Authenticatable) string {
	return typeOf(owner, m.cfg.ownerType())
}

func (m *Manager) query() (*query.Builder, error) {
	var names []string
	if m.cfg.Connection != "" {
		names = []string{m.cfg.Connection}
	}
	conn, err := m.db.Connection(names...)
	if err != nil {
		return nil, err
	}
	return query.Table(conn, m.cfg.table()), nil
}

// HashToken returns what the table stores for a secret: its SHA-256, in
// hexadecimal.
func HashToken(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// generateSecret returns the prefix, 40 random characters and the CRC32
// checksum of those characters, as the source framework does, so secret
// scanners can tell a token from random text.
func (m *Manager) generateSecret(ctx context.Context) string {
	entropy := str.RandomFor(ctx, secretLength)
	sum := strconv.FormatUint(uint64(crc32.ChecksumIEEE([]byte(entropy))), 16)
	return m.cfg.Prefix + entropy + strings.Repeat("0", 8-len(sum)) + sum
}

// CreateToken creates a token for owner and returns it with its
// plain-text form, which the caller must hand to the client now: only
// its hash is stored. A nil abilities list is ["*"], every ability; an
// empty one is no ability.
func (m *Manager) CreateToken(ctx context.Context, owner auth.Authenticatable, name string, abilities []string, opts CreateOptions) (*NewAccessToken, error) {
	if owner == nil {
		return nil, errors.New("apitokens: a token needs an owner")
	}
	if abilities == nil {
		abilities = []string{"*"}
	}
	encoded, err := json.Marshal(abilities)
	if err != nil {
		return nil, err
	}
	q, err := m.query()
	if err != nil {
		return nil, err
	}
	secret := m.generateSecret(ctx)
	ts := now(ctx)
	t := &Token{
		TokenableType: m.OwnerType(owner),
		TokenableID:   normalizeID(owner.AuthIdentifier()),
		Name:          name,
		Hash:          HashToken(secret),
		Abilities:     append([]string(nil), abilities...),
		CreatedAt:     ts,
		UpdatedAt:     ts,
	}
	var expires any
	if !opts.ExpiresAt.IsZero() {
		e := opts.ExpiresAt.UTC().Truncate(time.Second)
		t.ExpiresAt, expires = &e, e
	}
	t.ID, err = q.InsertGetID(ctx, map[string]any{
		"tokenable_type": t.TokenableType,
		"tokenable_id":   owner.AuthIdentifier(),
		"name":           name,
		"token":          t.Hash,
		"abilities":      string(encoded),
		"expires_at":     expires,
		"created_at":     ts,
		"updated_at":     ts,
	})
	if err != nil {
		return nil, err
	}
	return &NewAccessToken{Token: t, PlainText: strconv.FormatInt(t.ID, 10) + "|" + secret}, nil
}

// TokensOf returns owner's tokens, oldest first.
func (m *Manager) TokensOf(ctx context.Context, owner auth.Authenticatable) ([]*Token, error) {
	q, err := m.query()
	if err != nil {
		return nil, err
	}
	recs, err := m.whereOwner(q, owner).OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]*Token, 0, len(recs))
	for _, rec := range recs {
		t, err := tokenFromRecord(rec)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func (m *Manager) whereOwner(q *query.Builder, owner auth.Authenticatable) *query.Builder {
	return q.Where("tokenable_type", m.OwnerType(owner)).Where("tokenable_id", owner.AuthIdentifier())
}

// FindByID returns the token with the id, or nil.
func (m *Manager) FindByID(ctx context.Context, id int64) (*Token, error) {
	q, err := m.query()
	if err != nil {
		return nil, err
	}
	return first(ctx, q.Where("id", id))
}

func first(ctx context.Context, q *query.Builder) (*Token, error) {
	rec, ok, err := q.First(ctx)
	if err != nil || !ok {
		return nil, err
	}
	return tokenFromRecord(rec)
}

// Find returns the token a plain-text token names, or nil: the source
// framework's findToken. "<id>|<secret>" is looked up by id and the
// secret's hash compared in constant time; a token without "|" is looked
// up by its hash. Find does not check expiry; see Valid.
func (m *Manager) Find(ctx context.Context, plain string) (*Token, error) {
	if plain == "" {
		return nil, nil
	}
	id, secret, ok := strings.Cut(plain, "|")
	if !ok {
		q, err := m.query()
		if err != nil {
			return nil, err
		}
		return first(ctx, q.Where("token", HashToken(plain)))
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n <= 0 || strings.TrimLeft(id, "0123456789") != "" {
		return nil, nil
	}
	t, err := m.FindByID(ctx, n)
	if err != nil || t == nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(t.Hash), []byte(HashToken(secret))) != 1 {
		return nil, nil
	}
	return t, nil
}

// Valid reports whether the token may still authenticate at the time of
// ctx's clock: it is younger than Config.Expiration (when set) and has not
// passed its own expiry date.
func (m *Manager) Valid(ctx context.Context, t *Token) bool {
	if t == nil {
		return false
	}
	at := now(ctx)
	if m.cfg.Expiration > 0 && !t.CreatedAt.After(at.Add(-m.cfg.Expiration)) {
		return false
	}
	return !t.Expired(at)
}

// Revoke deletes the token with the id; ok is false when there was none.
func (m *Manager) Revoke(ctx context.Context, id int64) (ok bool, err error) {
	q, err := m.query()
	if err != nil {
		return false, err
	}
	n, err := q.Where("id", id).Delete(ctx)
	return n > 0, err
}

// RevokeAll deletes every token of owner and returns how many there were.
func (m *Manager) RevokeAll(ctx context.Context, owner auth.Authenticatable) (int64, error) {
	q, err := m.query()
	if err != nil {
		return 0, err
	}
	return m.whereOwner(q, owner).Delete(ctx)
}

// TouchLastUsed sets the token's last_used_at to now.
func (m *Manager) TouchLastUsed(ctx context.Context, t *Token) error {
	q, err := m.query()
	if err != nil {
		return err
	}
	ts := now(ctx)
	if _, err := q.Where("id", t.ID).Update(ctx, map[string]any{"last_used_at": ts, "updated_at": ts}); err != nil {
		return err
	}
	t.LastUsedAt, t.UpdatedAt = &ts, ts
	return nil
}

// PruneExpired deletes the tokens that expired more than keep ago, by
// their own expiry date or, when Config.Expiration is set, by their age:
// the source framework's prune-expired command. It returns how many it
// deleted.
func (m *Manager) PruneExpired(ctx context.Context, keep time.Duration) (int64, error) {
	q, err := m.query()
	if err != nil {
		return 0, err
	}
	cutoff := now(ctx).Add(-keep)
	n, err := q.Where("expires_at", "<", cutoff).Delete(ctx)
	if err != nil || m.cfg.Expiration <= 0 {
		return n, err
	}
	q, err = m.query()
	if err != nil {
		return n, err
	}
	aged, err := q.Where("created_at", "<", cutoff.Add(-m.cfg.Expiration)).Delete(ctx)
	return n + aged, err
}

func (m *Manager) reportError(ctx context.Context, err error) {
	if m.report != nil {
		m.report(ctx, err)
	}
}

var def atomic.Pointer[Manager]

// SetDefault installs the manager the package functions use; Provider
// does it at boot. It returns the previous one, and SetDefault(nil)
// uninstalls it. It is a package setting, not for parallel tests.
func SetDefault(m *Manager) *Manager { return def.Swap(m) }

// Default returns the installed manager, or nil.
func Default() *Manager { return def.Load() }

func installed() (*Manager, error) {
	m := Default()
	if m == nil {
		return nil, ErrNotInstalled
	}
	return m, nil
}

// CreateToken creates a token for owner with the installed manager; see
// Manager.CreateToken.
func CreateToken(ctx context.Context, owner auth.Authenticatable, name string, abilities []string, opts CreateOptions) (*NewAccessToken, error) {
	m, err := installed()
	if err != nil {
		return nil, err
	}
	return m.CreateToken(ctx, owner, name, abilities, opts)
}

// TokensOf returns owner's tokens with the installed manager.
func TokensOf(ctx context.Context, owner auth.Authenticatable) ([]*Token, error) {
	m, err := installed()
	if err != nil {
		return nil, err
	}
	return m.TokensOf(ctx, owner)
}

// FindToken returns the token a plain-text token names, or nil, with the
// installed manager; see Manager.Find.
func FindToken(ctx context.Context, plain string) (*Token, error) {
	m, err := installed()
	if err != nil {
		return nil, err
	}
	return m.Find(ctx, plain)
}

// Revoke deletes the token with the id with the installed manager.
func Revoke(ctx context.Context, id int64) (bool, error) {
	m, err := installed()
	if err != nil {
		return false, err
	}
	return m.Revoke(ctx, id)
}

// RevokeAll deletes every token of owner with the installed manager.
func RevokeAll(ctx context.Context, owner auth.Authenticatable) (int64, error) {
	m, err := installed()
	if err != nil {
		return 0, err
	}
	return m.RevokeAll(ctx, owner)
}

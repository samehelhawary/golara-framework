package passwords_test

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/auth/passwords"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/support/chrono"

	"github.com/samehelhawary/golara-framework/internal/dbtest"
)

type plainHasher struct{}

func (plainHasher) Make(p string) (string, error) { return "hashed:" + p, nil }
func (plainHasher) Check(p, h string) bool        { return h == "hashed:"+p }
func (plainHasher) NeedsRehash(string) bool       { return false }

type user struct {
	email string
	sent  []string
}

func (u *user) AuthIdentifierName() string    { return "id" }
func (u *user) AuthIdentifier() any           { return 1 }
func (u *user) AuthPasswordName() string      { return "password" }
func (u *user) AuthPassword() string          { return "" }
func (u *user) RememberToken() string         { return "" }
func (u *user) SetRememberToken(string)       {}
func (u *user) RememberTokenName() string     { return "" }
func (u *user) EmailForPasswordReset() string { return u.email }

type notifyingUser struct{ user }

func (u *notifyingUser) SendPasswordResetNotification(_ context.Context, token string) error {
	u.sent = append(u.sent, token)
	return nil
}

type provider struct {
	users map[string]auth.Authenticatable
}

func (p provider) RetrieveByID(context.Context, any) (auth.Authenticatable, error) { return nil, nil }
func (p provider) RetrieveByToken(context.Context, any, string) (auth.Authenticatable, error) {
	return nil, nil
}
func (p provider) UpdateRememberToken(context.Context, auth.Authenticatable, string) error {
	return nil
}
func (p provider) RetrieveByCredentials(_ context.Context, c auth.Credentials) (auth.Authenticatable, error) {
	if _, ok := c["token"]; ok {
		panic("token credential passed to the provider")
	}
	e, _ := c["email"].(string)
	return p.users[e], nil
}
func (p provider) ValidateCredentials(context.Context, auth.Authenticatable, auth.Credentials) (bool, error) {
	return false, nil
}
func (p provider) RehashPasswordIfRequired(context.Context, auth.Authenticatable, auth.Credentials, bool) error {
	return nil
}

type memCache struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (c *memCache) Get(_ context.Context, k string) ([]byte, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[k]
	return v, ok, nil
}

func (c *memCache) Put(_ context.Context, k string, v []byte, _ time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[k] = v
	return nil
}

func (c *memCache) Forget(_ context.Context, k string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.m[k]
	delete(c.m, k)
	return ok, nil
}

func opts() passwords.RepositoryOptions {
	return passwords.RepositoryOptions{Hasher: plainHasher{}, HashKey: []byte("key"), Expire: time.Hour, Throttle: time.Minute}
}

// Source: tests/Auth/AuthPasswordBrokerTest.
func brokerScenario(t *testing.T, repo passwords.TokenRepository) {
	clock := chrono.NewFake(time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC))
	ctx := chrono.WithClock(context.Background(), clock)
	taylor := &notifyingUser{user{email: "taylor@example.com"}}
	plain := &user{email: "plain@example.com"}
	users := provider{users: map[string]auth.Authenticatable{"taylor@example.com": taylor, "plain@example.com": plain, "odd@example.com": auth.NewGenericUser(nil)}}
	d := events.New()
	linkSent := 0
	events.Listen(d, func(context.Context, auth.PasswordResetLinkSent) error { linkSent++; return nil })
	b := passwords.NewBroker(repo, users, d, 0)
	if b.Repository() != repo {
		t.Error("Repository")
	}

	if st, _ := b.SendResetLink(ctx, auth.Credentials{"email": "nobody@example.com"}, nil); st != passwords.InvalidUser {
		t.Errorf("unknown user = %s", st)
	}
	if _, err := b.SendResetLink(ctx, auth.Credentials{"email": "odd@example.com"}, nil); err != passwords.ErrCannotReset { //nolint:errorlint // sentinel
		t.Errorf("non-resettable user = %v", err)
	}
	st, err := b.SendResetLink(ctx, auth.Credentials{"email": "taylor@example.com"}, nil)
	if err != nil || st != passwords.ResetLinkSent || len(taylor.sent) != 1 || linkSent != 1 {
		t.Fatalf("SendResetLink = %s, %v (sent %d, events %d)", st, err, len(taylor.sent), linkSent)
	}
	token := taylor.sent[0]
	if len(token) != 64 {
		t.Errorf("token = %q", token)
	}
	if st, _ := b.SendResetLink(ctx, auth.Credentials{"email": "taylor@example.com"}, nil); st != passwords.ResetThrottled {
		t.Errorf("second link = %s", st)
	}

	// The sender hook serves users without their own notifier; a callback replaces both.
	var hooked string
	passwords.SendUsing(func(_ context.Context, u passwords.CanResetPassword, tok string) error {
		hooked = u.EmailForPasswordReset()
		return nil
	})
	t.Cleanup(func() { passwords.SendUsing(nil) })
	if st, _ := b.SendResetLink(ctx, auth.Credentials{"email": "plain@example.com"}, nil); st != passwords.ResetLinkSent || hooked != "plain@example.com" {
		t.Errorf("hook = %s %q", st, hooked)
	}
	passwords.SendUsing(nil)
	clock.Travel(2 * time.Minute)
	var cbToken string
	st, _ = b.SendResetLink(ctx, auth.Credentials{"email": "plain@example.com"}, func(_ context.Context, _ passwords.CanResetPassword, tok string) (passwords.Status, error) {
		cbToken = tok
		return "", nil
	})
	if st != passwords.ResetLinkSent || cbToken == "" {
		t.Errorf("callback = %s", st)
	}

	reset := func(creds auth.Credentials) (passwords.Status, string) {
		var got string
		st, err := b.Reset(ctx, creds, func(_ context.Context, _ passwords.CanResetPassword, pw string) error { got = pw; return nil })
		if err != nil {
			t.Fatal(err)
		}
		return st, got
	}
	if st, _ := reset(auth.Credentials{"email": "nobody@example.com", "token": token}); st != passwords.InvalidUser {
		t.Errorf("reset unknown = %s", st)
	}
	if st, _ := reset(auth.Credentials{"email": "taylor@example.com", "token": "wrong"}); st != passwords.InvalidToken {
		t.Errorf("reset bad token = %s", st)
	}
	if ok, _ := b.TokenExists(ctx, taylor, token); !ok {
		t.Error("TokenExists")
	}
	if st, pw := reset(auth.Credentials{"email": "taylor@example.com", "token": token, "password": "new"}); st != passwords.PasswordReset || pw != "new" {
		t.Errorf("reset = %s %q", st, pw)
	}
	if ok, _ := b.TokenExists(ctx, taylor, token); ok {
		t.Error("token kept after reset")
	}

	// Tokens expire.
	tok, err := b.CreateToken(ctx, taylor)
	if err != nil {
		t.Fatal(err)
	}
	clock.Travel(61 * time.Minute)
	if ok, _ := b.TokenExists(ctx, taylor, tok); ok {
		t.Error("expired token accepted")
	}
	if err := repo.DeleteExpired(ctx); err != nil {
		t.Fatal(err)
	}
	if err := b.DeleteToken(ctx, taylor); err != nil {
		t.Fatal(err)
	}
	if recent, _ := repo.RecentlyCreatedToken(ctx, taylor); recent {
		t.Error("deleted token is recent")
	}
}

func TestCacheBroker(t *testing.T) {
	c := &memCache{m: map[string][]byte{}}
	repo := passwords.NewCacheTokenRepository(c, opts())
	brokerScenario(t, repo)
	// sha256('taylor@example.com') is the key.
	if k := repo.CacheKey(&user{email: "taylor@example.com"}); len(k) != 64 {
		t.Errorf("cache key = %s", k)
	}
	c.m[repo.CacheKey(&user{email: "x"})] = []byte("garbage")
	if ok, _ := repo.Exists(context.Background(), &user{email: "x"}, "t"); ok {
		t.Error("garbage entry")
	}
	noThrottle := passwords.NewCacheTokenRepository(c, passwords.RepositoryOptions{Hasher: plainHasher{}, Expire: time.Hour})
	u := &user{email: "y"}
	_, _ = noThrottle.Create(context.Background(), u)
	if recent, _ := noThrottle.RecentlyCreatedToken(context.Background(), u); recent {
		t.Error("throttle disabled")
	}
}

func tokensDB(t *testing.T, driver string, o map[string]any) *database.Manager {
	t.Helper()
	cfg, err := database.ParseConnectionConfig(driver, o)
	if err != nil {
		t.Fatal(err)
	}
	m := database.NewManager(database.Config{Default: driver, Connections: map[string]database.ConnectionConfig{driver: cfg}})
	t.Cleanup(func() { _ = m.Close() })
	conn, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	s := schema.For(conn)
	ctx := context.Background()
	_ = s.DropIfExists(ctx, "password_reset_tokens")
	if err := s.Create(ctx, "password_reset_tokens", func(b *schema.Blueprint) {
		b.String("email").Primary()
		b.String("token")
		b.Timestamp("created_at").Nullable()
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.DropIfExists(context.Background(), "password_reset_tokens") })
	return m
}

func TestDatabaseBrokerSQLite(t *testing.T) {
	db := tokensDB(t, "sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	brokerScenario(t, passwords.NewDatabaseTokenRepository(db, "", "password_reset_tokens", opts()))
	// The stored token is hashed.
	conn, _ := db.Connection()
	repo := passwords.NewDatabaseTokenRepository(db, "", "password_reset_tokens", opts())
	tok, _ := repo.Create(context.Background(), &user{email: "z@example.com"})
	rec, _, _ := query.Table(conn, "password_reset_tokens").Where("email", "z@example.com").First(context.Background())
	if rec.Value("token") != "hashed:"+tok {
		t.Errorf("stored token = %v", rec.Value("token"))
	}
	bad := passwords.NewDatabaseTokenRepository(db, "missing", "password_reset_tokens", opts())
	if _, err := bad.Create(context.Background(), &user{email: "z"}); err == nil {
		t.Error("missing connection")
	}
}

func TestDatabaseBrokerIntegration(t *testing.T) {
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	for driver, url := range map[string]string{
		"pgsql":   dbtest.URL("pgsql", "postgres://golara:secret@127.0.0.1:5432/golara?sslmode=disable"),
		"mysql":   dbtest.URL("mysql", "mysql://root@127.0.0.1:3306/golara?parseTime=true"),
		"mariadb": dbtest.URL("mariadb", "mariadb://root@127.0.0.1:3307/golara"),
	} {
		t.Run(driver, func(t *testing.T) {
			db := tokensDB(t, driver, map[string]any{"url": url})
			brokerScenario(t, passwords.NewDatabaseTokenRepository(db, "", "password_reset_tokens", opts()))
		})
	}
}

func TestManager(t *testing.T) {
	cfg := auth.DefaultConfig()
	cfg.HashKey = "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	cfg.Providers["users"] = map[string]any{"driver": "fake"}
	cfg.Passwords["cached"] = map[string]any{"driver": "cache", "provider": "users", "expire": 30, "throttle": 10}
	cfg.Passwords["nousers"] = map[string]any{"provider": "missing"}
	a := auth.NewManager(cfg, auth.WithHasher(func() (auth.Hasher, error) { return plainHasher{}, nil }))
	a.Provider("fake", func(map[string]any) (auth.UserProvider, error) { return provider{}, nil })

	m := passwords.NewManager(a, nil)
	if _, err := m.Broker("missing"); err == nil || err.Error() != "Password resetter [missing] is not defined." {
		t.Errorf("missing broker = %v", err)
	}
	if _, err := m.Broker(); err == nil {
		t.Error("database broker without a database")
	}
	if _, err := m.Broker("cached"); err == nil {
		t.Error("cache broker without a cache")
	}
	if _, err := m.Broker("nousers"); err == nil {
		t.Error("broker without users")
	}

	c := &memCache{m: map[string][]byte{}}
	m = passwords.NewManager(a, func(string) (passwords.CacheStore, error) { return c, nil })
	b, err := m.Broker("cached")
	if err != nil {
		t.Fatal(err)
	}
	if b2, _ := m.Broker("cached"); b2 != b {
		t.Error("broker not cached")
	}
	m.SetDefaultDriver("cached")
	if m.DefaultDriver() != "cached" {
		t.Error("SetDefaultDriver")
	}
	if b3, _ := m.Broker(); b3 != b {
		t.Error("default broker")
	}

	db := tokensDB(t, "sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	a2 := auth.NewManager(cfg, auth.WithDatabase(db), auth.WithHasher(func() (auth.Hasher, error) { return plainHasher{}, nil }))
	a2.Provider("fake", func(map[string]any) (auth.UserProvider, error) { return provider{}, nil })
	if _, err := passwords.NewManager(a2, nil).Broker("users"); err != nil {
		t.Errorf("database broker = %v", err)
	}
	cfg.HashKey = "raw-key"
	if _, err := passwords.NewManager(auth.NewManager(cfg), nil).Broker("users"); err == nil {
		t.Error("broker without a hasher")
	}
}

func TestNewToken(t *testing.T) {
	a, b := passwords.NewToken([]byte("k")), passwords.NewToken([]byte("k"))
	if len(a) != 64 || a == b {
		t.Errorf("tokens %q %q", a, b)
	}
}

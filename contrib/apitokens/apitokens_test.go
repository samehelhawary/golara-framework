package apitokens_test

import (
	"context"
	stderrors "errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	stdtesting "testing"
	"time"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/contrib/apitokens"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	gtest "github.com/samehelhawary/golara-framework/testing"
)

func TestCreateFindAndRevoke(t *stdtesting.T) {
	app := newApp(t)
	ctx := app.Context()
	m := apitokens.Default()
	taylor := user(t, app, 1)

	nt, err := m.CreateToken(ctx, taylor, "iphone", []string{"posts:read"}, apitokens.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^\d+\|[A-Za-z0-9]{40}[0-9a-f]{8}$`).MatchString(nt.PlainText) {
		t.Fatalf("plain text %q", nt.PlainText)
	}
	id, secret, _ := strings.Cut(nt.PlainText, "|")
	if id != itoa(nt.Token.ID) {
		t.Errorf("id part %s, token id %d", id, nt.Token.ID)
	}
	// Only the hash of the secret is stored.
	app.AssertDatabaseHas("personal_access_tokens", map[string]any{
		"id": nt.Token.ID, "token": apitokens.HashToken(secret), "name": "iphone",
		"tokenable_type": "user", "tokenable_id": 1, "abilities": `["posts:read"]`,
	})
	app.AssertDatabaseMissing("personal_access_tokens", map[string]any{"token": secret})

	found, err := m.Find(ctx, nt.PlainText)
	if err != nil || found == nil || found.ID != nt.Token.ID || found.Name != "iphone" {
		t.Fatalf("Find: %+v %v", found, err)
	}
	if !found.BelongsTo(taylor, "user") || found.BelongsTo(user(t, app, 2), "user") || found.BelongsTo(nil, "user") {
		t.Error("BelongsTo")
	}
	// The secret alone is looked up by its hash.
	if byHash, err := m.Find(ctx, secret); err != nil || byHash == nil || byHash.ID != found.ID {
		t.Errorf("Find by secret: %+v %v", byHash, err)
	}
	for _, bad := range []string{"", "nope", id + "|wrong", "x|" + secret, "-1|" + secret, "999|" + secret, "+" + id + "|" + secret} {
		if tok, err := m.Find(ctx, bad); err != nil || tok != nil {
			t.Errorf("Find(%q) = %+v, %v", bad, tok, err)
		}
	}

	second, err := apitokens.CreateToken(ctx, taylor, "ci", nil, apitokens.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !second.Token.Can("anything") {
		t.Error("nil abilities should be every ability")
	}
	if _, err := apitokens.CreateToken(ctx, user(t, app, 2), "other", []string{}, apitokens.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	list, err := apitokens.TokensOf(ctx, taylor)
	if err != nil || len(list) != 2 || list[0].Name != "iphone" || list[1].Name != "ci" {
		t.Fatalf("TokensOf: %+v %v", list, err)
	}
	if list[1].Abilities[0] != "*" || list[0].CreatedAt.IsZero() {
		t.Errorf("stored token: %+v", list[1])
	}
	if tok, err := apitokens.FindToken(ctx, second.PlainText); err != nil || tok == nil {
		t.Errorf("FindToken: %v %v", tok, err)
	}

	if ok, err := apitokens.Revoke(ctx, nt.Token.ID); err != nil || !ok {
		t.Errorf("Revoke: %v %v", ok, err)
	}
	if ok, _ := m.Revoke(ctx, nt.Token.ID); ok {
		t.Error("revoked twice")
	}
	if tok, _ := m.Find(ctx, nt.PlainText); tok != nil {
		t.Error("revoked token found")
	}
	if n, err := apitokens.RevokeAll(ctx, taylor); err != nil || n != 1 {
		t.Errorf("RevokeAll: %d %v", n, err)
	}
	app.AssertDatabaseCount("personal_access_tokens", 1)

	if _, err := m.CreateToken(ctx, nil, "x", nil, apitokens.CreateOptions{}); err == nil {
		t.Error("a token without owner")
	}
}

func TestPrefixAndOwnerType(t *stdtesting.T) {
	app := newApp(t, gtest.Config("apitokens.token_prefix", "glr_"), gtest.Config("apitokens.owner_type", "member"))
	nt, err := apitokens.CreateToken(app.Context(), user(t, app, 1), "a", nil, apitokens.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, secret, _ := strings.Cut(nt.PlainText, "|")
	if !strings.HasPrefix(secret, "glr_") || len(secret) != 4+40+8 {
		t.Errorf("secret %q", secret)
	}
	if nt.Token.TokenableType != "member" {
		t.Errorf("type %q", nt.Token.TokenableType)
	}
	// The guard accepts the configured owner type.
	app.GetJSON("/api/user", bearer(nt.PlainText)).AssertOk()

	typed := &typedUser{auth.NewGenericUser(map[string]any{"id": int64(2)})}
	other, err := apitokens.CreateToken(app.Context(), typed, "b", nil, apitokens.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if other.Token.TokenableType != "admin" {
		t.Errorf("Tokenable type %q", other.Token.TokenableType)
	}
	// A token of another owner type does not authenticate on this guard.
	app.GetJSON("/api/user", bearer(other.PlainText)).AssertUnauthorized()
}

type typedUser struct{ *auth.GenericUser }

func (*typedUser) TokenableType() string { return "admin" }

func TestAbilities(t *stdtesting.T) {
	tests := []struct {
		name      string
		abilities []string
		ability   string
		want      bool
	}{
		{"listed", []string{"posts:read"}, "posts:read", true},
		{"missing", []string{"posts:read"}, "posts:write", false},
		{"wildcard", []string{"*"}, "posts:write", true},
		{"none", nil, "posts:read", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *stdtesting.T) {
			tok := &apitokens.Token{Abilities: tt.abilities}
			if tok.Can(tt.ability) != tt.want || tok.Cant(tt.ability) == tt.want {
				t.Errorf("Can(%q) with %v: want %v", tt.ability, tt.abilities, tt.want)
			}
		})
	}
	var nilTok *apitokens.Token
	if nilTok.Can("x") {
		t.Error("a nil token can")
	}
	var tr apitokens.TransientToken
	if !tr.Can("x") || tr.Cant("x") {
		t.Error("a transient token can do anything")
	}
}

func TestExpiry(t *stdtesting.T) {
	app := newApp(t, gtest.Config("apitokens.expiration", 60))
	app.FreezeSecond()
	ctx := app.Context()
	m := apitokens.Default()
	u := user(t, app, 1)

	global, _ := m.CreateToken(ctx, u, "global", nil, apitokens.CreateOptions{})
	own, _ := m.CreateToken(ctx, u, "own", nil, apitokens.CreateOptions{ExpiresAt: time.Now().Add(10 * time.Minute)})
	app.GetJSON("/api/user", bearer(global.PlainText)).AssertOk()
	app.GetJSON("/api/user", bearer(own.PlainText)).AssertOk()

	app.Travel(11 * time.Minute)
	app.GetJSON("/api/user", bearer(own.PlainText)).AssertUnauthorized()
	app.GetJSON("/api/user", bearer(global.PlainText)).AssertOk()
	tok, _ := m.Find(app.Context(), own.PlainText)
	if tok == nil || !tok.Expired(time.Now().Add(11*time.Minute)) || m.Valid(app.Context(), tok) {
		t.Errorf("own expiry: %+v", tok)
	}

	app.Travel(50 * time.Minute)
	app.GetJSON("/api/user", bearer(global.PlainText)).AssertUnauthorized()
	if m.Valid(app.Context(), nil) {
		t.Error("a nil token is valid")
	}
}

func TestPruneExpiredCommand(t *stdtesting.T) {
	app := newApp(t, gtest.Config("apitokens.expiration", 60))
	app.FreezeSecond()
	ctx := app.Context()
	u := user(t, app, 1)
	start := time.Now()
	_, _ = apitokens.CreateToken(ctx, u, "old-by-date", nil, apitokens.CreateOptions{ExpiresAt: start.Add(time.Hour)})
	_, _ = apitokens.CreateToken(ctx, u, "recent-by-date", nil, apitokens.CreateOptions{ExpiresAt: start.Add(30 * time.Hour)})

	app.Travel(26 * time.Hour)
	_, _ = apitokens.CreateToken(app.Context(), u, "fresh", nil, apitokens.CreateOptions{})
	// old-by-date expired 25 hours ago; recent-by-date has not expired,
	// but its age (26 hours) passed expiration (1 hour) + 24 hours.
	app.Command("tokens:prune-expired").ExpectsOutputToContain("[24 hours]").AssertSuccessful()
	app.AssertDatabaseCount("personal_access_tokens", 1).
		AssertDatabaseHas("personal_access_tokens", map[string]any{"name": "fresh"})

	app.Command("tokens:prune-expired", "--hours=x").AssertFailed()
}

func TestPruneWithoutGlobalExpiration(t *stdtesting.T) {
	app := newApp(t)
	app.FreezeSecond()
	u := user(t, app, 1)
	_, _ = apitokens.CreateToken(app.Context(), u, "a", nil, apitokens.CreateOptions{ExpiresAt: time.Now().Add(time.Hour)})
	_, _ = apitokens.CreateToken(app.Context(), u, "b", nil, apitokens.CreateOptions{})
	app.Travel(3 * time.Hour)
	n, err := apitokens.Default().PruneExpired(app.Context(), time.Hour)
	if err != nil || n != 1 {
		t.Errorf("PruneExpired: %d %v", n, err)
	}
}

func TestLastUsedAt(t *stdtesting.T) {
	app := newApp(t)
	at := app.FreezeSecond()
	nt, _ := apitokens.CreateToken(app.Context(), user(t, app, 1), "a", nil, apitokens.CreateOptions{})
	if nt.Token.LastUsedAt != nil {
		t.Error("new token was used")
	}
	app.Travel(time.Minute)
	app.GetJSON("/api/user", bearer(nt.PlainText)).AssertOk()
	tok, _ := apitokens.FindToken(app.Context(), nt.PlainText)
	if tok.LastUsedAt == nil || !tok.LastUsedAt.Equal(at.Add(time.Minute).UTC().Truncate(time.Second)) {
		t.Errorf("last_used_at %v, want %v", tok.LastUsedAt, at.Add(time.Minute))
	}
}

func TestLastUsedAtCanBeTurnedOff(t *stdtesting.T) {
	app := newApp(t, gtest.Config("apitokens.last_used_at", false))
	nt, _ := apitokens.CreateToken(app.Context(), user(t, app, 1), "a", nil, apitokens.CreateOptions{})
	app.GetJSON("/api/user", bearer(nt.PlainText)).AssertOk()
	tok, _ := apitokens.FindToken(app.Context(), nt.PlainText)
	if tok.LastUsedAt != nil {
		t.Errorf("last_used_at %v", tok.LastUsedAt)
	}
}

func TestLastUsedAtFailureDoesNotFailTheRequest(t *stdtesting.T) {
	var reported []error
	app := newAppWith(t, apitokens.Provider{Options: []apitokens.Option{apitokens.WithReporter(func(_ context.Context, err error) {
		reported = append(reported, err)
	})}})
	nt, _ := apitokens.CreateToken(app.Context(), user(t, app, 1), "a", nil, apitokens.CreateOptions{})
	conn, _ := app.DB().Connection()
	if _, err := conn.Exec(app.Context(), `create trigger no_touch before update on personal_access_tokens
		begin select raise(abort, 'read only'); end`); err != nil {
		t.Fatal(err)
	}
	app.GetJSON("/api/user", bearer(nt.PlainText)).AssertOk()
	if len(reported) != 1 || !strings.Contains(reported[0].Error(), "read only") {
		t.Errorf("reported %v", reported)
	}
}

// failingDB fails to give the "broken" connection.
type failingDB struct{ db *database.Manager }

func (f failingDB) Connection(name ...string) (*database.Connection, error) {
	if len(name) == 1 && name[0] == "broken" {
		return nil, stderrors.New("broken")
	}
	return f.db.Connection(name...)
}

func TestConfigFromRepository(t *stdtesting.T) {
	r := config.New(map[string]any{
		"app": map[string]any{"url": "https://example.com"},
	})
	c := apitokens.ConfigFromRepository(r)
	if c.Expiration != 0 || len(c.Stateful) != len(apitokens.DefaultStateful)+1 || c.Stateful[len(c.Stateful)-1] != "example.com" || c.SkipLastUsed {
		t.Errorf("defaults: %+v", c)
	}
	r = config.New(map[string]any{"apitokens": map[string]any{
		"expiration": 30, "stateful": "a.test, b.test:8080", "guard": []any{"web", "admin"},
		"last_used_at": false, "table": "tokens", "connection": "other",
	}})
	c = apitokens.ConfigFromRepository(r)
	if c.Expiration != 30*time.Minute || len(c.Stateful) != 2 || c.Stateful[1] != "b.test:8080" ||
		len(c.Guards) != 2 || !c.SkipLastUsed || c.Table != "tokens" || c.Connection != "other" {
		t.Errorf("configured: %+v", c)
	}
	r = config.New(map[string]any{"apitokens": map[string]any{"stateful": []string{"x"}, "guard": "web"}})
	if c := apitokens.ConfigFromRepository(r); len(c.Stateful) != 1 || len(c.Guards) != 1 {
		t.Errorf("lists: %+v", c)
	}
}

func TestOtherConnection(t *stdtesting.T) {
	app := newApp(t)
	m := apitokens.New(failingDB{app.DB()}, apitokens.Config{Connection: "broken"})
	ctx := app.Context()
	u := user(t, app, 1)
	if _, err := m.CreateToken(ctx, u, "a", nil, apitokens.CreateOptions{}); err == nil {
		t.Error("CreateToken on a broken connection")
	}
	if _, err := m.TokensOf(ctx, u); err == nil {
		t.Error("TokensOf")
	}
	if _, err := m.Find(ctx, "1|x"); err == nil {
		t.Error("Find")
	}
	if _, err := m.Find(ctx, "x"); err == nil {
		t.Error("Find by hash")
	}
	if _, err := m.Revoke(ctx, 1); err == nil {
		t.Error("Revoke")
	}
	if _, err := m.RevokeAll(ctx, u); err == nil {
		t.Error("RevokeAll")
	}
	if _, err := m.PruneExpired(ctx, 0); err == nil {
		t.Error("PruneExpired")
	}
	if m.Config().Connection != "broken" || m.OwnerType(u) != "user" {
		t.Error("Config")
	}
}

func TestNotInstalled(t *stdtesting.T) {
	prev := apitokens.SetDefault(nil)
	defer apitokens.SetDefault(prev)
	ctx := context.Background()
	u := auth.NewGenericUser(map[string]any{"id": 1})
	if _, err := apitokens.CreateToken(ctx, u, "a", nil, apitokens.CreateOptions{}); !stderrors.Is(err, apitokens.ErrNotInstalled) {
		t.Error(err)
	}
	if _, err := apitokens.TokensOf(ctx, u); !stderrors.Is(err, apitokens.ErrNotInstalled) {
		t.Error(err)
	}
	if _, err := apitokens.FindToken(ctx, "x"); !stderrors.Is(err, apitokens.ErrNotInstalled) {
		t.Error(err)
	}
	if _, err := apitokens.Revoke(ctx, 1); !stderrors.Is(err, apitokens.ErrNotInstalled) {
		t.Error(err)
	}
	if _, err := apitokens.RevokeAll(ctx, u); !stderrors.Is(err, apitokens.ErrNotInstalled) {
		t.Error(err)
	}
}

func TestMakeTableCommand(t *stdtesting.T) {
	app := newApp(t)
	app.Command("make:tokens-table").ExpectsOutputToContain("Migration created successfully.").AssertSuccessful()
	matches, _ := filepath.Glob(filepath.Join(app.DatabasePath("migrations"), "*_create_personal_access_tokens_table.go"))
	if len(matches) != 1 {
		t.Fatalf("migration files: %v", matches)
	}
	src, _ := os.ReadFile(matches[0])
	for _, want := range []string{`s.Create(ctx, "personal_access_tokens"`, `t.String("token", 64).Unique()`, `_create_personal_access_tokens_table"`} {
		if !strings.Contains(string(src), want) {
			t.Errorf("migration lacks %q:\n%s", want, src)
		}
	}
	app.Command("tokens:table").ExpectsOutputToContain("Migration already exists.").AssertExitCode(1)
}

func TestValuesFromOtherDrivers(t *stdtesting.T) {
	// Rows as MySQL (bytes) and PostgreSQL (time values) return them.
	app := newApp(t)
	conn, _ := app.DB().Connection()
	ctx := app.Context()
	err := query.Table(conn, "personal_access_tokens").Insert(ctx, map[string]any{
		"tokenable_type": "user", "tokenable_id": 1, "name": "raw", "token": apitokens.HashToken("raw"),
		"abilities": nil, "created_at": "2026-01-02 03:04:05", "updated_at": "2026-01-02T03:04:05Z",
		"last_used_at": "2026-01-02 03:04:05.5", "expires_at": "2099-01-02T03:04:05.123",
	})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := apitokens.FindToken(ctx, "raw")
	if err != nil || tok == nil {
		t.Fatalf("%v %v", tok, err)
	}
	if tok.CreatedAt.Year() != 2026 || tok.LastUsedAt == nil || tok.ExpiresAt == nil || tok.Abilities != nil {
		t.Errorf("%+v", tok)
	}
	if _, err := query.Table(conn, "personal_access_tokens").Where("name", "raw").Update(ctx, map[string]any{"abilities": "{bad"}); err != nil {
		t.Fatal(err)
	}
	if _, err := apitokens.FindToken(ctx, "raw"); err == nil {
		t.Error("bad abilities JSON")
	}
	if _, err := query.Table(conn, "personal_access_tokens").Where("name", "raw").Update(ctx, map[string]any{"abilities": nil, "expires_at": "not a time"}); err != nil {
		t.Fatal(err)
	}
	if _, err := apitokens.FindToken(ctx, "raw"); err == nil {
		t.Error("bad time")
	}
}

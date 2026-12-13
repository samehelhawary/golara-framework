package authprovider

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/auth/gate"
	"github.com/samehelhawary/golara-framework/auth/passwords"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// apUser uses the default columns.
type apUser struct {
	strata.Model
	ID            int64
	Email         string
	Password      string
	RememberToken *string
	Active        bool
	UpdatedAt     time.Time
}

// apMember implements auth.Authenticatable itself: it signs in by email
// and may have no password.
type apMember struct {
	strata.Model
	Email    string
	Password *string
	Token    string
}

func (m *apMember) AuthIdentifierName() string { return "email" }
func (m *apMember) AuthIdentifier() any        { return m.Email }
func (m *apMember) AuthPasswordName() string   { return "password" }
func (m *apMember) AuthPassword() string {
	if m.Password == nil {
		return ""
	}
	return *m.Password
}
func (m *apMember) RememberToken() string         { return m.Token }
func (m *apMember) SetRememberToken(token string) { m.Token = token }
func (m *apMember) RememberTokenName() string     { return "token" }

// apBare has neither a password nor a remember token column.
type apBare struct {
	strata.Model
	ID int64
}

func init() {
	strata.Register(&strata.Meta[*apUser]{
		Name: "User", Table: "ap_users", PrimaryKey: "id", KeyType: "int", Incrementing: true, Track: true,
		Timestamps: true, UpdatedAt: "updated_at",
		Columns: []string{"id", "email", "password", "remember_token", "active", "updated_at"},
		Ptr: func(m *apUser, i int) any {
			return []any{&m.ID, &m.Email, &m.Password, &m.RememberToken, &m.Active, &m.UpdatedAt}[i]
		},
		Value: func(m *apUser, i int) any {
			return []any{m.ID, m.Email, m.Password, m.RememberToken, m.Active, m.UpdatedAt}[i]
		},
		Model: func(m *apUser) *strata.Model { return &m.Model },
	})
	strata.Register(&strata.Meta[*apMember]{
		Name: "Member", Table: "ap_members", PrimaryKey: "email", KeyType: "string", Track: true,
		Columns: []string{"email", "password", "token"},
		Ptr:     func(m *apMember, i int) any { return []any{&m.Email, &m.Password, &m.Token}[i] },
		Value:   func(m *apMember, i int) any { return []any{m.Email, m.Password, m.Token}[i] },
		Model:   func(m *apMember) *strata.Model { return &m.Model },
	})
	strata.Register(&strata.Meta[*apBare]{
		Name: "Bare", Table: "ap_bare", PrimaryKey: "id", KeyType: "int", Incrementing: true,
		Columns: []string{"id"},
		Ptr:     func(m *apBare, i int) any { return &m.ID },
		Value:   func(m *apBare, i int) any { return m.ID },
		Model:   func(m *apBare) *strata.Model { return &m.Model },
	})
}

// hasher is a fake: "v2:<plain>" is current, "v1:<plain>" needs a rehash.
type hasher struct{ fail bool }

func (h hasher) Make(plain string) (string, error) {
	if h.fail {
		return "", errors.New("hash failed")
	}
	return "v2:" + plain, nil
}

func (hasher) Check(plain, hashed string) bool {
	_, rest, ok := strings.Cut(hashed, ":")
	return ok && rest == plain
}

func (hasher) NeedsRehash(hashed string) bool { return !strings.HasPrefix(hashed, "v2:") }

type queryLog struct{ sql []string }

func setup(t *testing.T) (context.Context, *queryLog, *chrono.Fake) {
	t.Helper()
	cfg, err := database.ParseConnectionConfig("sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	m := database.NewManager(database.Config{Default: "sqlite", Connections: map[string]database.ConnectionConfig{"sqlite": cfg}})
	prev := database.SetDefault(m)
	t.Cleanup(func() {
		database.SetDefault(prev)
		_ = m.Close()
	})
	conn, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	clock := chrono.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	ctx := chrono.WithClock(context.Background(), clock)
	for _, s := range []string{
		"create table ap_users (id integer primary key, email text not null, password text not null, remember_token text, active boolean not null, updated_at datetime)",
		"create table ap_members (email text primary key, password text, token text not null)",
		"insert into ap_users (id, email, password, remember_token, active, updated_at) values " +
			"(1, 'taylor@example.com', 'v1:secret', 'tok', 1, '2025-01-01 00:00:00'), (2, 'off@example.com', 'v2:x', null, 0, '2025-01-01 00:00:00')",
		"insert into ap_members (email, password, token) values ('m@example.com', null, '')",
	} {
		if err := conn.Statement(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	log := &queryLog{}
	conn.Listen(func(_ context.Context, e database.QueryExecuted) { log.sql = append(log.sql, e.SQL) })
	return ctx, log, clock
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func user(t *testing.T, a auth.Authenticatable) *apUser {
	t.Helper()
	m, ok := ModelOf[*apUser](a)
	if !ok {
		t.Fatalf("not an apUser: %T", a)
	}
	return m
}

// Source: AuthEloquentUserProviderTest::testRetrieveByIDReturnsUser and
// testRetrievingWithOnlyPasswordCredentialReturnsNull.
func TestRetrieve(t *testing.T) {
	ctx, log, _ := setup(t)
	p := New[*apUser](hasher{})
	a, err := p.RetrieveByID(ctx, 1)
	must(t, err)
	if u := user(t, a); u.Email != "taylor@example.com" || a.AuthIdentifier() != int64(1) || a.AuthIdentifierName() != "id" {
		t.Errorf("by id = %+v", u)
	}
	if a, err := p.RetrieveByID(ctx, 9); a != nil || err != nil {
		t.Errorf("missing = %v, %v", a, err)
	}

	log.sql = nil
	a, err = p.RetrieveByCredentials(ctx, auth.Credentials{"email": "taylor@example.com", "password": "secret", "password_confirmation": "x"})
	must(t, err)
	if a == nil || !strings.Contains(log.sql[0], `where "email" = ?`) || strings.Contains(log.sql[0], "password") {
		t.Errorf("by credentials: %v %q", a, log.sql)
	}
	log.sql = nil
	if a, err := p.RetrieveByCredentials(ctx, auth.Credentials{"password": "secret"}); a != nil || err != nil || len(log.sql) != 0 {
		t.Errorf("password only = %v, %v, %q", a, err, log.sql)
	}
	// Arrays become "in"; closures constrain the query.
	a, err = p.RetrieveByCredentials(ctx, auth.Credentials{
		"email":  []string{"off@example.com", "nobody@example.com"},
		"active": func(q *strata.Q[*apUser]) { q.Where("active", false) },
	})
	must(t, err)
	if user(t, a).ID != 2 {
		t.Errorf("in/closure = %+v", a)
	}
	for _, ids := range []any{[]any{int64(2)}, []int{2}, []int64{2}} {
		if a, err := p.RetrieveByCredentials(ctx, auth.Credentials{"id": ids}); err != nil || a == nil {
			t.Errorf("in %T = %v, %v", ids, a, err)
		}
	}
	// withQuery constrains every lookup.
	p.WithQuery(func(q *strata.Q[*apUser]) { q.Where("active", true) })
	if a, _ := p.RetrieveByID(ctx, 2); a != nil {
		t.Error("withQuery ignored")
	}
}

// Source: testRetrieveTokenReturnsUser, testRetrieveTokenWithBadIdentifierReturnsNull,
// testRetrieveByBadTokenReturnsNull, testRetrieveByTokenWithNullRememberTokenReturnsNull.
func TestRetrieveByToken(t *testing.T) {
	ctx, _, _ := setup(t)
	p := New[*apUser](hasher{})
	if a, err := p.RetrieveByToken(ctx, 1, "tok"); err != nil || a == nil || a.RememberToken() != "tok" {
		t.Errorf("good token = %v, %v", a, err)
	}
	for _, tc := range []struct {
		id    any
		token string
	}{{1, "bad"}, {9, "tok"}, {2, ""}, {2, "x"}} {
		if a, err := p.RetrieveByToken(ctx, tc.id, tc.token); a != nil || err != nil {
			t.Errorf("%v/%q = %v, %v", tc.id, tc.token, a, err)
		}
	}
}

// Source: testUpdateRememberTokenWithoutTouchingTimestamps (the token is
// saved without touching updated_at).
func TestUpdateRememberToken(t *testing.T) {
	ctx, log, clock := setup(t)
	p := New[*apUser](hasher{})
	a, err := p.RetrieveByID(ctx, 1)
	must(t, err)
	clock.Travel(time.Hour)
	log.sql = nil
	must(t, p.UpdateRememberToken(ctx, a, "new-token"))
	if len(log.sql) != 1 || strings.Contains(log.sql[0], "updated_at") || !strings.Contains(log.sql[0], `"remember_token" = ?`) {
		t.Errorf("update SQL = %q", log.sql)
	}
	again, err := p.RetrieveByToken(ctx, 1, "new-token")
	must(t, err)
	if u := user(t, again); u.UpdatedAt.Year() != 2025 {
		t.Errorf("timestamps touched: %v", u.UpdatedAt)
	}
	if err := p.UpdateRememberToken(ctx, Wrap(&apMember{}), "x"); err == nil {
		t.Error("foreign user accepted")
	}
}

// Source: testCredentialValidation, testCredentialValidationFailed,
// testCredentialValidationFailsGracefullyWithNullPassword.
func TestValidateCredentials(t *testing.T) {
	ctx, _, _ := setup(t)
	p := New[*apUser](hasher{})
	a, err := p.RetrieveByID(ctx, 1)
	must(t, err)
	for creds, want := range map[string]bool{"secret": true, "wrong": false} {
		if ok, err := p.ValidateCredentials(ctx, a, auth.Credentials{"password": creds}); err != nil || ok != want {
			t.Errorf("%s = %v, %v", creds, ok, err)
		}
	}
	if ok, _ := p.ValidateCredentials(ctx, a, auth.Credentials{"password": nil}); ok {
		t.Error("nil password validated")
	}
	members := New[*apMember](hasher{})
	m, err := members.RetrieveByID(ctx, "m@example.com")
	must(t, err)
	if ok, err := members.ValidateCredentials(ctx, m, auth.Credentials{"password": "x"}); ok || err != nil {
		t.Errorf("user without password = %v, %v", ok, err)
	}
	if _, err := New[*apUser](nil).ValidateCredentials(ctx, a, auth.Credentials{"password": "secret"}); err == nil {
		t.Error("no hasher")
	}
}

// Source: testRehashPasswordIfRequired, testNoRehashIfNotRequired,
// testRehashPasswordIfRequiredWithForce.
func TestRehashPasswordIfRequired(t *testing.T) {
	ctx, log, _ := setup(t)
	p := New[*apUser](hasher{})
	a, err := p.RetrieveByID(ctx, 1)
	must(t, err)
	must(t, p.RehashPasswordIfRequired(ctx, a, auth.Credentials{"password": "secret"}, false))
	if u := user(t, a); u.Password != "v2:secret" || strata.IsDirty(u) {
		t.Errorf("rehash = %+v", u)
	}
	log.sql = nil
	must(t, p.RehashPasswordIfRequired(ctx, a, auth.Credentials{"password": "secret"}, false))
	if len(log.sql) != 0 {
		t.Errorf("current hash rehashed: %q", log.sql)
	}
	must(t, p.RehashPasswordIfRequired(ctx, a, auth.Credentials{"password": "other"}, true))
	if user(t, a).Password != "v2:other" {
		t.Error("force ignored")
	}
	if err := New[*apUser](hasher{fail: true}).RehashPasswordIfRequired(ctx, a, auth.Credentials{"password": "x"}, true); err == nil {
		t.Error("hash error lost")
	}
	if err := New[*apUser](nil).RehashPasswordIfRequired(ctx, a, nil, true); err == nil {
		t.Error("no hasher")
	}
	if err := p.RehashPasswordIfRequired(ctx, Wrap(&apMember{}), nil, true); err == nil {
		t.Error("foreign user accepted")
	}
	// A model implementing Authenticatable: its own columns.
	members := New[*apMember](hasher{})
	m, err := members.RetrieveByID(ctx, "m@example.com")
	must(t, err)
	must(t, members.RehashPasswordIfRequired(ctx, m, auth.Credentials{"password": "pw"}, false))
	must(t, members.UpdateRememberToken(ctx, m, "mt"))
	again, err := members.RetrieveByToken(ctx, "m@example.com", "mt")
	must(t, err)
	if again == nil || again.AuthPassword() != "v2:pw" || again.AuthIdentifierName() != "email" {
		t.Errorf("member = %+v", again)
	}
}

// The default wrapper of a model without auth columns or registration.
func TestUserDefaults(t *testing.T) {
	b := &User[*apBare]{Model: &apBare{ID: 3}}
	if b.AuthIdentifierName() != "id" || b.AuthIdentifier() != int64(3) || b.AuthPasswordName() != "password" ||
		b.AuthPassword() != "" || b.RememberTokenName() != "" || b.RememberToken() != "" {
		t.Errorf("bare = %+v", b)
	}
	b.SetRememberToken("ignored")
	type unregistered struct{ strata.Model }
	u := &User[*unregistered]{Model: &unregistered{}}
	if u.AuthIdentifierName() != "id" || u.RememberTokenName() != "" || u.AuthPassword() != "" {
		t.Error("unregistered defaults")
	}
	tok := "t"
	w := Wrap(&apUser{Password: "p", RememberToken: &tok})
	if w.AuthPassword() != "p" || w.RememberToken() != "t" {
		t.Error("wrapped columns")
	}
	if _, ok := ModelOf[*apUser](nil); ok {
		t.Error("ModelOf(nil)")
	}
	if _, ok := ModelOf[*apUser](&User[*apUser]{}); ok {
		t.Error("ModelOf(empty wrapper)")
	}
	if m, ok := ModelOf[*apMember](Wrap(&apMember{Email: "e"})); !ok || m.Email != "e" {
		t.Error("ModelOf(member)")
	}
	p := New[*apUser](hasher{})
	if p.Hasher() == nil || p.SetHasher(nil).Hasher() != nil {
		t.Error("hasher accessors")
	}
}

// A model that does not implement auth.Authenticatable is wrapped by the
// provider; gate abilities and policies typed on the model still receive
// it (the source framework passes the user model to policies).
func TestGateReceivesWrappedModel(t *testing.T) {
	model := &apUser{ID: 7, Email: "taylor@example.com"}
	var user auth.Authenticatable = &User[*apUser]{Model: model}

	g := gate.New().ForUser(user)
	g.Define("edit", gate.Func1(func(_ context.Context, u *apUser, owner int64) gate.Response {
		return gate.When(u == model && u.ID == owner)
	}))
	if !g.Allows(context.Background(), "edit", int64(7)) {
		t.Error("the ability did not receive the user model")
	}
	if g.Allows(context.Background(), "edit", int64(8)) {
		t.Error("the ability should deny another owner")
	}
	if u, ok := gate.AsUser[*apUser](user); !ok || u != model {
		t.Errorf("AsUser = %v, %v", u, ok)
	}
	if _, ok := gate.AsUser[*apMember](user); ok {
		t.Error("a wrapped model of another type matched")
	}
	if u, ok := gate.AsUser[*User[*apUser]](user); !ok || u.Model != model {
		t.Error("the wrapper itself should still match")
	}
}

type apResetAddress struct{ apUser }

func (m *apResetAddress) EmailForPasswordReset() string { return "reset+" + m.Email }

// A wrapped model can reset its password: the reset address is its email
// column, or its own EmailForPasswordReset.
func TestWrappedModelCanResetPassword(t *testing.T) {
	var user auth.Authenticatable = &User[*apUser]{Model: &apUser{ID: 7, Email: "taylor@example.com"}}
	r, ok := user.(passwords.CanResetPassword)
	if !ok {
		t.Fatal("a wrapped model should implement passwords.CanResetPassword")
	}
	if got := r.EmailForPasswordReset(); got != "taylor@example.com" {
		t.Errorf("EmailForPasswordReset = %q", got)
	}
	own := &User[*apResetAddress]{Model: &apResetAddress{apUser{Email: "a@example.com"}}}
	if got := own.EmailForPasswordReset(); got != "reset+a@example.com" {
		t.Errorf("the model's own method should win: %q", got)
	}
}

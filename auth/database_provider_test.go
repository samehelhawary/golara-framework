package auth_test

import (
	"context"
	"os"
	"testing"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/database/schema"

	"github.com/samehelhawary/golara-framework/internal/dbtest"
)

func usersDB(t *testing.T, driver string, opts map[string]any) *database.Manager {
	t.Helper()
	cfg, err := database.ParseConnectionConfig(driver, opts)
	if err != nil {
		t.Fatal(err)
	}
	m := database.NewManager(database.Config{Default: driver, Connections: map[string]database.ConnectionConfig{driver: cfg}})
	t.Cleanup(func() { _ = m.Close() })
	conn, err := m.Connection()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := schema.For(conn)
	_ = s.DropIfExists(ctx, "auth_users")
	if err := s.Create(ctx, "auth_users", func(b *schema.Blueprint) {
		b.ID()
		b.String("email")
		b.String("password")
		b.Integer("active")
		b.RememberToken()
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.DropIfExists(context.Background(), "auth_users") })
	err = query.Table(conn, "auth_users").Insert(ctx,
		map[string]any{"email": "taylor@example.com", "password": "hashed:secret", "active": 1, "remember_token": nil},
		map[string]any{"email": "abigail@example.com", "password": "hashed:other", "active": 0, "remember_token": "tok"},
	)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Source: tests/Auth/AuthDatabaseUserProviderTest.
func databaseProvider(t *testing.T, db *database.Manager) {
	ctx := context.Background()
	p := auth.NewDatabaseUserProvider(db, "", "auth_users", plainHasher{outdated: true})
	if p.Table() != "auth_users" || p.Hasher() == nil {
		t.Error("accessors")
	}
	u, err := p.RetrieveByID(ctx, 1)
	if err != nil || u == nil || u.AuthPassword() != "hashed:secret" {
		t.Fatalf("RetrieveByID = %v, %v", u, err)
	}
	if u, _ := p.RetrieveByID(ctx, 99); u != nil {
		t.Error("missing user found")
	}
	if u, _ := p.RetrieveByToken(ctx, 2, "tok"); u == nil {
		t.Error("RetrieveByToken")
	}
	for _, tok := range []string{"bad", ""} {
		if u, _ := p.RetrieveByToken(ctx, 2, tok); u != nil {
			t.Errorf("RetrieveByToken(%q)", tok)
		}
	}
	if u, _ := p.RetrieveByToken(ctx, 1, ""); u != nil {
		t.Error("RetrieveByToken without a stored token")
	}
	if err := p.UpdateRememberToken(ctx, u, "new"); err != nil {
		t.Fatal(err)
	}
	if u, _ := p.RetrieveByToken(ctx, 1, "new"); u == nil {
		t.Error("UpdateRememberToken not stored")
	}

	if u, _ := p.RetrieveByCredentials(ctx, auth.Credentials{"password": "secret"}); u != nil {
		t.Error("looked up by password only")
	}
	found, err := p.RetrieveByCredentials(ctx, auth.Credentials{
		"email":    []string{"taylor@example.com", "x@example.com"},
		"password": "secret",
		"active":   func(q *query.Builder) { q.Where("active", 1) },
	})
	if err != nil || found == nil || found.AuthIdentifier() == nil {
		t.Fatalf("RetrieveByCredentials = %v, %v", found, err)
	}
	if u, _ := p.RetrieveByCredentials(ctx, auth.Credentials{"email": "abigail@example.com", "active": 1}); u != nil {
		t.Error("where constraint ignored")
	}
	if ok, _ := p.ValidateCredentials(ctx, found, auth.Credentials{"password": "secret"}); !ok {
		t.Error("ValidateCredentials")
	}
	if ok, _ := p.ValidateCredentials(ctx, found, auth.Credentials{}); ok {
		t.Error("ValidateCredentials without password")
	}
	if ok, _ := p.ValidateCredentials(ctx, auth.NewGenericUser(nil), auth.Credentials{"password": "x"}); ok {
		t.Error("ValidateCredentials for a user without password")
	}
	if err := p.RehashPasswordIfRequired(ctx, found, auth.Credentials{"password": "fresh"}, false); err != nil {
		t.Fatal(err)
	}
	if found.AuthPassword() != "hashed:fresh" {
		t.Error("in-memory password not updated")
	}
	if u, _ := p.RetrieveByID(ctx, 1); u.AuthPassword() != "hashed:fresh" {
		t.Error("rehash not stored")
	}
	noRehash := auth.NewDatabaseUserProvider(db, "", "auth_users", plainHasher{})
	if err := noRehash.RehashPasswordIfRequired(ctx, found, auth.Credentials{"password": "x"}, false); err != nil || found.AuthPassword() != "hashed:fresh" {
		t.Error("rehashed an up-to-date password")
	}
	bad := auth.NewDatabaseUserProvider(db, "missing", "auth_users", plainHasher{})
	if _, err := bad.RetrieveByID(ctx, 1); err == nil {
		t.Error("missing connection")
	}
}

func TestDatabaseUserProviderSQLite(t *testing.T) {
	databaseProvider(t, usersDB(t, "sqlite", map[string]any{"driver": "sqlite", "database": ":memory:"}))
}

// The integration tests run against the docker compose services with
// GOLARA_DB_INTEGRATION=1 (see the database package).
func TestDatabaseUserProviderIntegration(t *testing.T) {
	if os.Getenv("GOLARA_DB_INTEGRATION") == "" {
		t.Skip("set GOLARA_DB_INTEGRATION=1 to run against docker compose")
	}
	for driver, url := range map[string]string{
		"pgsql":   dbtest.URL("pgsql", "postgres://golara:secret@127.0.0.1:5432/golara?sslmode=disable"),
		"mysql":   dbtest.URL("mysql", "mysql://root@127.0.0.1:3306/golara"),
		"mariadb": dbtest.URL("mariadb", "mariadb://root@127.0.0.1:3307/golara"),
	} {
		t.Run(driver, func(t *testing.T) { databaseProvider(t, usersDB(t, driver, map[string]any{"url": url})) })
	}
}

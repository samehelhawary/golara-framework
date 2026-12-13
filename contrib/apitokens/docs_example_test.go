package apitokens_test

// This file compiles the snippets of site/content/security/api-tokens.md,
// which the docs site cannot compile from the root module.

import (
	"context"
	"time"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/contrib/apitokens"
	"github.com/samehelhawary/golara-framework/database/migrate"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/schedule"
	gtest "github.com/samehelhawary/golara-framework/testing"
)

func docBuilder() *foundation.Builder {
	return foundation.Configure(foundation.UseBasePath(".")).
		WithRouting(docAPI).
		WithProviders(apitokens.Provider{}).
		WithCommands(apitokens.Commands()...)
}

func docMigration() {
	migrate.Register(apitokens.MigrationName, apitokens.CreateTable, apitokens.DropTable)
}

func issueToken(c *http.Ctx) error {
	g, err := auth.GuardFor(c, "tokens")
	if err != nil {
		return err
	}
	creds := auth.Credentials{"email": c.InputString("email"), "password": c.InputString("password")}
	u, err := g.Provider().RetrieveByCredentials(c, creds)
	if err != nil {
		return err
	}
	if u == nil {
		return errors.Abort(422, "The provided credentials are incorrect.")
	}
	if ok, err := g.Provider().ValidateCredentials(c, u, creds); err != nil || !ok {
		return errors.Abort(422, "The provided credentials are incorrect.")
	}
	nt, err := apitokens.CreateToken(c, u, c.InputString("device_name"), []string{"posts:read"}, apitokens.CreateOptions{})
	if err != nil {
		return err
	}
	return c.JSON(201, map[string]any{"token": nt.PlainText})
}

func docList(ctx context.Context, user auth.Authenticatable) error {
	tokens, err := apitokens.TokensOf(ctx, user)
	if err != nil {
		return err
	}
	if _, err := apitokens.Revoke(ctx, tokens[0].ID); err != nil {
		return err
	}
	_, err = apitokens.RevokeAll(ctx, user)
	_ = tokens[0].BelongsTo(user, "user")
	_ = apitokens.CreateOptions{ExpiresAt: time.Now().Add(7 * 24 * time.Hour)}
	return err
}

func showUser(c *http.Ctx) error  { return c.NoContent(204) }
func logout(c *http.Ctx) error    { _, err := apitokens.RevokeCurrentToken(c); return err }
func listPosts(c *http.Ctx) error { return c.NoContent(204) }

func updatePost(c *http.Ctx) error {
	if !apitokens.TokenCan(c, "posts:write") {
		return errors.Abort(403)
	}
	return c.NoContent(204)
}

func docAPI(r *routing.Router) {
	r.Post("/tokens", issueToken)
	r.Middleware("auth:tokens").Group(func(r *routing.Router) {
		r.Get("/user", showUser)
		r.Delete("/tokens/current", logout)
	})
	r.Middleware("auth:tokens", "abilities:posts:read,posts:write").Put("/posts/{post}", updatePost)
	r.Middleware("auth:tokens", "ability:posts:read,posts:admin").Get("/posts", listPosts)
	r.Middleware("web", "auth:tokens").Get("/api/user", showUser)
}

func docSchedule(s *schedule.Schedule) {
	s.Command("tokens:prune-expired").Daily()
}

func docTest(app *gtest.App, user auth.Authenticatable) {
	app.WithContext(apitokens.ActingAs(user, "posts:write"))
	app.PutJSON("/posts/1", map[string]any{"title": "New"}).AssertNoContent()
	app.WithContext(apitokens.ActingAsOn("api", user, "posts:read"))
	app.PutJSON("/posts/1", map[string]any{"title": "New"}).AssertForbidden()
}

var _ = []any{docBuilder, docMigration, docList, docSchedule, docTest}

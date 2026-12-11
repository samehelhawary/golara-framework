package handlers

import (
	"context"
	"log/slog"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/filesystem"
	"github.com/samehelhawary/golara-framework/http"
)

// User is the app's user type.
type User struct{}

// Repo is a transient sibling.
type Repo struct{}

// NewRepo takes the managed services.
//
//golara:inject db=db:mysql store=cache:redis disk=disk audit=log:audit
func NewRepo(db *database.Connection, store cache.LockStore, disk *filesystem.Adapter, audit *slog.Logger) *Repo {
	return &Repo{}
}

// Posts is a controller.
type Posts struct{}

// Show takes every handler source.
//
//golara:inject slug=route:slug page=route:page n=route:n u=user:api name=config:app.name def=log tenant=context:tenant
func (Posts) Show(c *http.Ctx, ctx context.Context, slug string, page int, n uint64, u *User, repo *Repo, name string, def *slog.Logger, tenant string) error {
	return nil
}

// Index takes only the request.
//
//golara:inject
func (p *Posts) Index(c *http.Ctx) error { return nil }

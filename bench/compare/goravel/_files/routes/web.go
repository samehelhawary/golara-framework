package routes

import (
	"github.com/goravel/framework/contracts/http"
	httpmiddleware "github.com/goravel/framework/http/middleware"
	sessionmiddleware "github.com/goravel/framework/session/middleware"

	"goravel/app/facades"
	"goravel/app/models"
)

func latestPosts(ctx http.Context) ([]models.Post, error) {
	var posts []models.Post
	err := facades.Orm().WithContext(ctx).Query().OrderBy("id").Limit(20).Get(&posts)
	return posts, err
}

func Web() {
	facades.Route().Get("/hello", func(ctx http.Context) http.Response {
		return ctx.Response().String(200, "Hello, World!")
	})
	facades.Route().Get("/api/posts", func(ctx http.Context) http.Response {
		posts, err := latestPosts(ctx)
		if err != nil {
			return ctx.Response().String(500, err.Error())
		}
		return ctx.Response().Json(200, posts)
	})
	// The "web" stack: session and CSRF, as in the other apps.
	facades.Route().Middleware(sessionmiddleware.StartSession(), httpmiddleware.VerifyCsrfToken()).
		Get("/page", func(ctx http.Context) http.Response {
			posts, err := latestPosts(ctx)
			if err != nil {
				return ctx.Response().String(500, err.Error())
			}
			return ctx.Response().View().Make("posts.tmpl", map[string]any{
				"posts": posts, "csrf": ctx.Request().Session().Token(),
			})
		})
}

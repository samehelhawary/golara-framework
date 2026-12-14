package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/models"
)

func latest(r *web.Request) ([]models.Post, error) {
	return model.Query[models.Post]().OrderBy("id").Limit(20).Get(r)
}

// Bare: no middleware stack, like the other apps' hello and JSON routes.
func Bare(route *routing.Router, cfg *config.Config) {
	route.Get("/hello", func(*web.Request) *web.Response {
		return web.Text("Hello, World!")
	})
	route.Get("/api/posts", func(r *web.Request) *web.Response {
		posts, err := latest(r)
		if err != nil {
			return web.Fail(err)
		}
		return web.JSON(posts)
	})
}

// Web: encrypted cookies, session and CSRF.
func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/page", func(r *web.Request) *web.Response {
		posts, err := latest(r)
		if err != nil {
			return web.Fail(err)
		}
		return web.View("posts", posts)
	})
}

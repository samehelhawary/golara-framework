package routes

import (
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"

	"example.com/bench/app/models"
	"example.com/bench/resources/views"
)

func latestPosts(c *http.Ctx) ([]*models.Post, error) {
	return strata.Query[*models.Post](c).OrderBy(models.PostColID).Limit(20).Get(c)
}

// Web registers the routes of the "web" group: cookies, session, CSRF.
func Web(r *routing.Router) {
	r.Get("/page", func(c *http.Ctx) error {
		posts, err := latestPosts(c)
		if err != nil {
			return err
		}
		return http.RenderView(c, 200, views.Posts, views.PostsData{Posts: posts})
	})
}

// Bench registers routes without a middleware group (only the global
// middleware).
func Bench(r *routing.Router) {
	r.Get("/hello", func(c *http.Ctx) error {
		return c.String(200, "Hello, World!")
	})
	r.Get("/api/posts", func(c *http.Ctx) error {
		posts, err := latestPosts(c)
		if err != nil {
			return err
		}
		return c.JSON(200, posts)
	})
}

package gate

import (
	"strings"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// Can returns the "can" middleware, the source framework's
// Auth\Middleware\Authorize: it authorizes ability before the handler
// runs, with an argument for each of params. A param is
//
//   - the name of a route parameter: its bound model (SubstituteBindings
//     runs first), else its value, nil when the route lacks it;
//   - a quoted literal, 'draft' or "draft": the string;
//   - the name of a type with a policy, models.Post: Type for it, so the
//     policy answers without an instance (can:create,models.Post).
//
// g is the gate checks run on; nil uses the gate of the request context.
func Can(g *Gate, ability string, params ...string) http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			gt := g
			if gt == nil {
				gt = From(c)
			}
			args := make([]any, len(params))
			for i, p := range params {
				args[i] = argument(c, gt, p)
			}
			if err := gt.Authorize(c, ability, args...); err != nil {
				return err
			}
			return next(c)
		}
	}
}

// CanFactory is the "can" middleware alias: can:update,post.
func CanFactory(g *Gate) routing.MiddlewareFactory {
	return func(params []string) http.Middleware {
		if len(params) == 0 {
			panic("gate: the can middleware needs an ability (can:ability,param...)")
		}
		return Can(g, params[0], params[1:]...)
	}
}

// Using returns the middleware entry that authorizes ability with params,
// the source's Authorize::using: Using("update", "post") is
// "can:update,post".
func Using(ability string, params ...string) string {
	return routing.MiddlewareCan + ":" + strings.Join(append([]string{ability}, params...), ",")
}

func argument(c *http.Ctx, g *Gate, param string) any {
	p := strings.TrimSpace(param)
	if strings.Contains(p, ".") {
		if t, ok := g.typeByName(strings.TrimLeft(p, "*")); ok {
			return t
		}
	}
	if m, ok := routing.Model[any](c, p); ok {
		return m
	}
	if v, ok := c.LookupParam(p); ok {
		return v
	}
	if len(p) >= 2 && (p[0] == '\'' || p[0] == '"') && p[len(p)-1] == p[0] {
		return p[1 : len(p)-1]
	}
	return nil
}

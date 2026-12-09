package foundation

import (
	"encoding/json"
	"net/url"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/http/middleware"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/validation"
)

type signupForm struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func (*signupForm) Rules() validation.RuleList {
	return validation.RuleList{
		{Attribute: "name", Rules: "required|string|max:5"},
		{Attribute: "email", Rules: "required|email"},
	}
}

// TestValidationThroughKernel runs a form request through the full stack:
// web middleware, the kernel's error rendering, and the session.
func TestValidationThroughKernel(t *testing.T) {
	app, _ := webApp(t, map[string]string{"APP_KEY": testAppKey}, func(r *routing.Router) {
		r.Group(func(r *routing.Router) {
			r.Get("/form", func(c *http.Ctx) error {
				name, _ := c.Old("name").(string)
				return c.String(200, middleware.CSRFToken(c)+"|"+middleware.Errors(c).First("name")+"|"+name)
			})
			r.Post("/signup", func(c *http.Ctx) error {
				f, err := validation.Validated[signupForm](c)
				if err != nil {
					return err
				}
				return c.String(201, "hello "+f.Name)
			})
		}, routing.Middleware("web"))
	})
	cl := &client{t: t, app: app, cookies: map[string]string{}}
	token := cl.do("GET", "/form", nil).Body.String()[:40]

	// JSON: 422 with the source framework's body.
	w := cl.do("POST", "/signup", url.Values{"_token": {token}, "name": {"Taylor Otwell"}}, "Accept", "application/json")
	if w.Code != 422 {
		t.Fatalf("JSON = %d %s", w.Code, w.Body.String())
	}
	var body struct {
		Message string              `json:"message"`
		Errors  map[string][]string `json:"errors"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Message != "The name field must not be greater than 5 characters. (and 1 more error)" ||
		body.Errors["email"][0] != "The email field is required." {
		t.Errorf("JSON body = %+v", body)
	}

	// HTML: redirect back, then the errors and old input are available.
	w = cl.do("POST", "/signup", url.Values{"_token": {token}, "name": {"Taylor Otwell"}, "password": {"secret"}}, "Referer", "http://example.com/form")
	if w.Code != 302 || w.Header().Get("Location") != "http://example.com/form" {
		t.Fatalf("redirect = %d %v", w.Code, w.Header())
	}
	page := cl.do("GET", "/form", nil).Body.String()
	if want := "|The name field must not be greater than 5 characters.|Taylor Otwell"; page[40:] != want {
		t.Errorf("after redirect = %q, want %q", page[40:], want)
	}

	if w := cl.do("POST", "/signup", url.Values{"_token": {token}, "name": {"Tay"}, "email": {"t@example.com"}}); w.Code != 201 || w.Body.String() != "hello Tay" {
		t.Errorf("valid = %d %q", w.Code, w.Body.String())
	}
}

package validation

import (
	"bytes"
	"encoding/json"
	stderrors "errors"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/crypt"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/http/middleware"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/session"
)

func TestErrorSummary(t *testing.T) {
	// Source: ValidationExceptionTest
	cases := []struct {
		rules Rules
		want  string
	}{
		{Rules{"a": "required"}, "The a field is required."},
		{Rules{"a": "required", "b": "required"}, "The a field is required. (and 1 more error)"},
		{Rules{"a": "required", "b": "required", "c": "required"}, "The a field is required. (and 2 more errors)"},
	}
	for _, c := range cases {
		err := validate(t, c.rules, map[string]any{}).Err()
		var ve *Error
		if !stderrors.As(err, &ve) {
			t.Fatalf("err = %v", err)
		}
		if ve.Error() != c.want || ve.StatusCode() != 422 {
			t.Errorf("Error() = %q, want %q", ve.Error(), c.want)
		}
	}
	if validate(t, Rules{"a": "nullable"}, map[string]any{}).Err() != nil {
		t.Error("passing run has an error")
	}
	empty := &Error{}
	if empty.Error() != "The given data was invalid." || empty.StatusCode() != 422 || len(empty.Errors()) != 0 || empty.Bag().Any() {
		t.Error("empty error")
	}
	if (&Error{Result: &Result{}}).Error() != "The given data was invalid." {
		t.Error("no messages")
	}
	e := &Error{Status: 400}
	if e.StatusCode() != 400 {
		t.Error("status")
	}
}

func TestWithMessagesError(t *testing.T) {
	// Source: ValidationExceptionTest::testWithMessages
	e := WithMessagesError(map[string][]string{"email": {"Bad :attribute."}, "name": {"Taken.", "Short."}})
	if got := e.Errors(); len(got) != 2 || got["email"][0] != "Bad :attribute." || len(got["name"]) != 2 {
		t.Errorf("errors = %v", got)
	}
	if e.Error() != "Bad :attribute. (and 2 more errors)" || !e.Result.Fails() || e.StatusCode() != 422 {
		t.Errorf("Error() = %q", e.Error())
	}
}

func testRouter(t *testing.T, routes func(r *routing.Router)) *routing.Router {
	t.Helper()
	cfg := session.DefaultConfig()
	cfg.Driver = "shared"
	enc := crypt.MustNew(bytes.Repeat([]byte("k"), 32), crypt.AES256CBC)
	mgr := session.NewManager(cfg, enc)
	h := session.NewMemoryHandler(cfg.Lifetime)
	mgr.Extend("shared", func(session.Config) (session.Handler, error) { return h, nil })
	eh := errors.NewHandler(nil)
	eh.DontFlash("secret")
	r := routing.New(routing.WithErrorHandler(func(c *http.Ctx, err error) {
		http.RenderError(c, eh, err, http.RenderOptions{})
	}))
	r.Use(middleware.StartSession(mgr), middleware.ShareErrorsFromSession())
	routes(r)
	return r
}

type jar map[string]string

func (j jar) do(h stdhttp.Handler, method, target, body string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	for n, v := range j {
		req.AddCookie(&stdhttp.Cookie{Name: n, Value: v})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	for _, ck := range rec.Result().Cookies() {
		j[ck.Name] = ck.Value
	}
	return rec
}

func signupRoutes(redirectTo, bag string) func(r *routing.Router) {
	signupRules := Rules{"name": "required", "email": "required|max:3", "password": "required"}.MustCompile()
	return func(r *routing.Router) {
		r.Post("/signup", func(c *http.Ctx) error {
			res := signupRules.Validate(c.Context(), FromRequest(c), WithErrorBag(bag))
			if err := res.Err(); err != nil {
				var ve *Error
				if stderrors.As(err, &ve) {
					ve.RedirectTo = redirectTo
				}
				return err
			}
			return c.String(200, "ok")
		})
		r.Get("/form", func(c *http.Ctx) error {
			e := middleware.Errors(c)
			bagName := bag
			if bagName == "" {
				bagName = "default"
			}
			b := e.Bag(bagName)
			return c.String(200, b.First("email")+"|"+b.First("name")+"|"+
				anyString(c.Old("email"))+"|"+anyString(c.Old("password"))+anyString(c.Old("secret")))
		})
	}
}

func anyString(v any) string {
	s, _ := v.(string)
	return s
}

func TestErrorRendersJSON(t *testing.T) {
	r := testRouter(t, signupRoutes("", ""))
	res := jar{}.do(r, "POST", "/signup", "email=abcdef", "Accept", "application/json")
	if res.Code != 422 {
		t.Fatalf("status %d: %s", res.Code, res.Body)
	}
	// Rules maps compile in sorted key order.
	want := `{"message":"The email field must not be greater than 3 characters. (and 2 more errors)","errors":{"email":["The email field must not be greater than 3 characters."],"name":["The name field is required."],"password":["The password field is required."]}}`
	if got := strings.TrimSpace(res.Body.String()); got != want {
		t.Errorf("body = %s", got)
	}
	var v map[string]any
	if err := json.Unmarshal(res.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
}

func TestErrorRedirectsBackWithErrorsAndOldInput(t *testing.T) {
	r := testRouter(t, signupRoutes("", ""))
	j := jar{}
	res := j.do(r, "POST", "/signup", "email=abcdef&password=secret&secret=s", "Referer", "http://example.com/form")
	if res.Code != 302 || res.Header().Get("Location") != "http://example.com/form" {
		t.Fatalf("status %d, location %q: %s", res.Code, res.Header().Get("Location"), res.Body)
	}
	res = j.do(r, "GET", "/form", "")
	want := "The email field must not be greater than 3 characters.|The name field is required.|abcdef|"
	if res.Body.String() != want {
		t.Errorf("body = %q, want %q", res.Body, want)
	}
}

func TestErrorRedirectsToTargetAndBag(t *testing.T) {
	r := testRouter(t, signupRoutes("/form", "signup"))
	j := jar{}
	res := j.do(r, "POST", "/signup", "email=a")
	if res.Code != 302 || !strings.HasSuffix(res.Header().Get("Location"), "/form") {
		t.Fatalf("status %d, location %q", res.Code, res.Header().Get("Location"))
	}
	if res = j.do(r, "GET", "/form", ""); res.Body.String() != "|The name field is required.|a|" {
		t.Errorf("body = %q", res.Body)
	}
	// The request's _error_bag wins over the error's bag.
	r2 := testRouter(t, func(r *routing.Router) {
		signupRoutes("/form", "signup")(r)
		r.Get("/other", func(c *http.Ctx) error {
			return c.String(200, middleware.Errors(c).Bag("custom").First("name"))
		})
	})
	j2 := jar{}
	j2.do(r2, "POST", "/signup", "_error_bag=custom")
	if res := j2.do(r2, "GET", "/other", ""); res.Body.String() != "The name field is required." {
		t.Errorf("custom bag = %q", res.Body)
	}
}

func TestErrorRedirectWithoutSession(t *testing.T) {
	r := routing.New()
	r.Post("/x", func(c *http.Ctx) error {
		e := WithMessagesError(map[string][]string{"a": {"b"}})
		if err := e.Render(c); !stderrors.Is(err, routing.ErrNoSession) {
			t.Errorf("Render = %v", err)
		}
		return c.String(200, "done")
	})
	jar{}.do(r, "POST", "/x", "a=1")
}
